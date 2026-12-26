// Package lancetable gives each embedding model a LanceDB table of its own
// (forge 099-073). Vectors of two models can't be compared, and most
// models make vectors of one size only, so a table is named by its use, its
// vectors' dimensions and the model that made them, such as
// chunks_1536_text-embedding-ada-002. Switching the model opens another
// table; the old one is dropped once everything is embedded again.
package lancetable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/apache/arrow/go/v17/arrow"
	"github.com/apache/arrow/go/v17/arrow/array"
	"github.com/apache/arrow/go/v17/arrow/memory"
	"github.com/lancedb/lancedb-go/pkg/contracts"
	"github.com/lancedb/lancedb-go/pkg/lancedb"
)

// Model is the embedding model whose vectors a table holds.
type Model struct {
	Name       string
	Dimensions int
}

// Table is the name of base's table (chunks, entries, records) for the model.
func (m Model) Table(base string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, m.Name)
	if name == "" {
		name = "unnamed"
	}
	return fmt.Sprintf("%s_%d_%s", base, m.Dimensions, name)
}

// Vector columns every table has: whether the row could be embedded, and
// its vector, zero when it could not.
const (
	embeddedColumn = "embedded"
	vectorColumn   = "vector"
)

// seedPage is how many rows are copied at a time.
const seedPage = 500

// Open opens base's table for the model in the database at dir, creating
// it when there is none.
//
// A table from before models had their own (named base alone) is copied with
// its vectors when its rows have the same shape, so an upgrade embeds
// nothing again; it stays as it is, for a server that goes back to the
// release that made it. Any other new table starts with the rows of the
// one it follows, without their vectors: keyword search goes on answering
// while they are embedded again.
func Open(ctx context.Context, conn contracts.IConnection, dir, base string, model Model, schema *arrow.Schema) (contracts.ITable, error) {
	names, err := conn.TableNames(ctx)
	if err != nil {
		return nil, err
	}
	name := model.Table(base)
	var others []string
	for _, n := range names {
		switch {
		case n == name:
			t, err := open(ctx, conn, name, schema)
			if t != nil || err != nil {
				return t, err
			}
			// Another version's columns: made again
			if err := conn.DropTable(ctx, name); err != nil {
				return nil, fmt.Errorf("drop %s: %w", name, err)
			}
		case isOf(n, base):
			others = append(others, n)
		}
	}
	if len(others) == 1 && others[0] == base {
		if t, err := adopt(ctx, conn, dir, base, name, schema); t != nil || err != nil {
			return t, err
		}
	}
	if len(others) > 1 {
		// The one from before models had their own is the oldest
		others = slices.DeleteFunc(others, func(n string) bool { return n == base })
	}
	made, err := lancedb.NewSchema(schema)
	if err != nil {
		return nil, err
	}
	t, err := conn.CreateTable(ctx, name, made)
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", name, err)
	}
	if err := seed(ctx, conn, t, others, schema); err != nil {
		// Without its rows the table would look whole: made again next time
		t.Close()
		return nil, errors.Join(fmt.Errorf("copy into %s: %w", name, err), conn.DropTable(ctx, name))
	}
	return t, nil
}

// adopt copies base's table, with its vectors and indexes, to name; nil when
// its rows have another shape.
func adopt(ctx context.Context, conn contracts.IConnection, dir, base, name string, schema *arrow.Schema) (contracts.ITable, error) {
	t, err := open(ctx, conn, base, schema)
	if t == nil {
		return nil, err
	}
	if err := t.Close(); err != nil {
		return nil, err
	}
	// LanceDB keeps a table as the directory <name>.lance, whose files name
	// each other relative to it. It takes its name once it is whole
	to := filepath.Join(dir, name+".lance")
	if err := os.RemoveAll(to + ".part"); err != nil {
		return nil, err
	}
	if err := os.CopyFS(to+".part", os.DirFS(filepath.Join(dir, base+".lance"))); err != nil {
		return nil, fmt.Errorf("copy %s: %w", base, err)
	}
	if err := os.Rename(to+".part", to); err != nil {
		return nil, fmt.Errorf("copy %s: %w", base, err)
	}
	return conn.OpenTable(ctx, name)
}

// isOf tells whether a table is one of base's.
func isOf(name, base string) bool {
	return name == base || strings.HasPrefix(name, base+"_")
}

// open opens a table of this shape; nil when it has another.
func open(ctx context.Context, conn contracts.IConnection, name string, schema *arrow.Schema) (contracts.ITable, error) {
	t, err := conn.OpenTable(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	if has, err := t.Schema(ctx); err != nil || !has.Equal(schema) {
		t.Close()
		return nil, err
	}
	return t, nil
}

// DropOthers drops base's tables of every other model, but not the one from
// before models had their own, which an older release reads.
func DropOthers(ctx context.Context, conn contracts.IConnection, base string, model Model) error {
	names, err := conn.TableNames(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, n := range names {
		if isOf(n, base) && n != base && n != model.Table(base) {
			errs = append(errs, conn.DropTable(ctx, n))
		}
	}
	return errors.Join(errs...)
}

// seed copies the rows of the fullest of the other tables into t as not
// embedded. A table whose columns differ in more than the vector's size is
// left out: its rows come back as they are indexed.
func seed(ctx context.Context, conn contracts.IConnection, t contracts.ITable, others []string, schema *arrow.Schema) error {
	var from contracts.ITable
	var rows int64
	for _, n := range others {
		o, err := conn.OpenTable(ctx, n)
		if err != nil {
			return fmt.Errorf("open %s: %w", n, err)
		}
		has, err := o.Schema(ctx)
		if err != nil || !sameButVector(has, schema) {
			o.Close()
			continue
		}
		count, err := o.Count(ctx)
		if err != nil {
			o.Close()
			return err
		}
		if count <= rows {
			o.Close()
			continue
		}
		if from != nil {
			from.Close()
		}
		from, rows = o, count
	}
	if from == nil {
		return nil
	}
	defer from.Close()
	var columns []string
	for _, f := range schema.Fields() {
		if f.Name != vectorColumn && f.Name != embeddedColumn {
			columns = append(columns, f.Name)
		}
	}
	for offset := 0; int64(offset) < rows; offset += seedPage {
		limit, at := seedPage, offset
		page, err := from.Select(ctx, contracts.QueryConfig{Columns: columns, Limit: &limit, Offset: &at})
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		record, err := unembedded(schema, page)
		if err != nil {
			return err
		}
		err = t.AddRecords(ctx, []arrow.Record{record}, nil)
		record.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

func sameButVector(a, b *arrow.Schema) bool {
	if a.NumFields() != b.NumFields() {
		return false
	}
	for i, f := range a.Fields() {
		if g := b.Field(i); f.Name != g.Name || (f.Name != vectorColumn && !arrow.TypeEqual(f.Type, g.Type)) {
			return false
		}
	}
	return true
}

// unembedded makes rows, as Select gives them, a record without vectors.
func unembedded(schema *arrow.Schema, rows []map[string]any) (arrow.Record, error) {
	b := array.NewRecordBuilder(memory.NewGoAllocator(), schema)
	defer b.Release()
	for _, row := range rows {
		for i, f := range schema.Fields() {
			switch column := b.Field(i).(type) {
			case *array.StringBuilder:
				s, _ := row[f.Name].(string)
				column.Append(s)
			case *array.Int32Builder:
				n, _ := row[f.Name].(float64)
				column.Append(int32(n))
			case *array.BooleanBuilder:
				v, _ := row[f.Name].(bool)
				column.Append(v && f.Name != embeddedColumn)
			case *array.FixedSizeListBuilder:
				column.Append(true)
				size := int(f.Type.(*arrow.FixedSizeListType).Len())
				column.ValueBuilder().(*array.Float32Builder).AppendValues(make([]float32, size), nil)
			default:
				return nil, fmt.Errorf("column %s has a type that is not copied", f.Name)
			}
		}
	}
	return b.NewRecord(), nil
}
