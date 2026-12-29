// Package parts writes what the workbench itself keeps for people into the
// copy they take with them (forge 88k-11): records with their files,
// documents, Volumes, chats and Chronicles. All of it is read as the person.
package parts

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/takeout"
)

// Deps are read when a copy is made, since the server is made after what it
// contributes.
type Deps struct {
	Records       func() data.Deps
	Docs          func() docs.Deps
	Conversations func() conversationservice.Service
	Chronicle     func() chronicleservice.Service
	Root          func() string // the knowledge base's
}

// Contribute registers the parts.
func Contribute(reg *extensions.Registry, d Deps) {
	part := func(order int, id, title, about string, whole bool, write func(j *takeout.Job) error) {
		takeout.Parts.Register(reg, takeout.Part{Descriptor: extensions.Descriptor{ID: id, Order: order, Source: "identity"}, Title: title, About: about, Whole: whole, Write: write})
	}
	part(10, "records", "Records and their files", "**Records**: what the applications keep, a folder for each. Every kind of record is there twice: as a `.csv` file any spreadsheet opens, and as a `.json` file with everything in it, one record on each line. **Files** holds the files those records have.", false, d.records)
	part(20, "documents", "Documents", "**Documents**: each document as a `.md` text file, beside it the original (`.doc.json`) with all of its layout.", false, d.documents)
	part(30, "volumes", "Libraries", "**Libraries**: the files of each Library as they are; documents and sheets also as text.", true, d.volumes)
	part(40, "chats", "Your chats", "**Chats**: your own chats with the assistant, one file each.", false, d.chats)
	part(50, "chronicles", "Chronicles", "**Chronicles**: what the assistant remembers for you, one file for each entry.", false, d.chronicles)
}

// held is a file a record holds.
type held struct {
	by    data.HeldBy
	file  string
	title string
	app   string
}

func (d Deps) records(j *takeout.Job) error {
	deps := d.Records()
	if deps.Projections == nil {
		return nil
	}
	types, err := data.PublishedTypes(j.Context(), deps, j.Principal.TenantID)
	if err != nil {
		return err
	}
	types = slices.Clone(types)
	slices.SortFunc(types, func(a, b records.EntityType) int { return strings.Compare(a.ID, b.ID) })
	people := &people{deps: deps, tenant: j.Principal.TenantID, names: map[string]string{}}
	for _, e := range types {
		files, err := d.typeOf(j, deps, e, people)
		if err != nil {
			return fmt.Errorf("%s: %w", e.ID, err)
		}
		if err := d.files(j, deps, files); err != nil {
			return fmt.Errorf("%s: %w", e.ID, err)
		}
	}
	return nil
}

// folderOf is where an entity type's records go.
func folderOf(e records.EntityType) string {
	if app, ok := strings.CutPrefix(e.Owner, "app:"); ok {
		return app
	}
	return "Shared"
}

// typeOf writes one type's records, and gives the files they hold. Two files
// are written while the records are read once, so both wait on disk: neither
// is ever in memory, and a type without records leaves no file.
func (d Deps) typeOf(j *takeout.Job, deps data.Deps, e records.EntityType, who *people) ([]held, error) {
	lines, err := spool()
	if err != nil {
		return nil, err
	}
	defer lines.drop()
	table, err := spool()
	if err != nil {
		return nil, err
	}
	defer table.drop()
	var fields []records.Field
	head := []string{"Id"}
	for _, f := range e.Fields {
		if !f.Hidden {
			fields = append(fields, f)
			head = append(head, recordsnodes.CSVCell(f.Name))
		}
	}
	head = append(head, "Made by", "Made at", "Changed at")
	_, _ = table.WriteString("\ufeff") // so that Excel reads it as UTF-8
	rows := csv.NewWriter(table)
	if err := rows.Write(head); err != nil {
		return nil, err
	}
	var files []held
	n := 0
	err = data.Walk(j.ServiceArgs, deps, e.ID, func(_ records.EntityType, r data.Record) error {
		id, title := text(r["_id"]), titleOf(e, r)
		mine := number(r["_createdBy"]) == strconv.FormatUint(j.Principal.UserID, 10)
		for _, f := range fields {
			for _, ref := range records.FilesOf(f, r[f.ID]) {
				if j.Mine && !mine {
					// a file they gave to somebody else's record is theirs
					by, ok, err := deps.Files.Uploader(j.Context(), j.Principal.TenantID, ref.ID)
					if err != nil {
						return err
					}
					if !ok || by != j.Principal.UserID {
						continue
					}
				}
				files = append(files, held{by: data.HeldBy{Entity: e.ID, Record: id, Field: f.ID}, file: ref.ID, title: title, app: folderOf(e) + "/" + takeout.Safe(e.Name)})
			}
		}
		if j.Mine && !mine {
			return nil
		}
		n++
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := lines.Write(append(raw, '\n')); err != nil {
			return err
		}
		row := []string{id}
		for _, f := range fields {
			row = append(row, cell(f, r[f.ID], who))
		}
		return rows.Write(append(row, recordsnodes.CSVCell(who.name(number(r["_createdBy"]))), text(r["_createdAt"]), text(r["_updatedAt"])))
	})
	if err != nil {
		return nil, err
	}
	rows.Flush()
	if err := rows.Error(); err != nil {
		return nil, err
	}
	if n == 0 {
		return files, nil
	}
	j.Items += n
	name := "Records/" + folderOf(e) + "/" + takeout.Safe(e.Name)
	if err := table.into(j, name+".csv"); err != nil {
		return nil, err
	}
	return files, lines.into(j, name+".json")
}

func (d Deps) files(j *takeout.Job, deps data.Deps, files []held) error {
	for _, h := range files {
		ref, r, problem, err := data.OpenHeld(j.ServiceArgs, deps, h.by, h.file)
		if err != nil {
			return err
		}
		if problem != "" {
			j.Warn("A file of “%s”: %s", h.title, problem)
			continue
		}
		dir := "Files/" + h.app + "/" + takeout.Safe(h.title)
		if err := copyInto(j, dir+"/"+takeout.Safe(ref.Name), time.Time{}, r); err != nil {
			return err
		}
	}
	return nil
}

// cell is a field's value as a spreadsheet shows it.
func cell(f records.Field, raw json.RawMessage, who *people) string {
	if records.IsNull(raw) {
		return ""
	}
	if f.Type == "richText" {
		return recordsnodes.CSVCell(records.PlainText(raw))
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber() // an id is longer than a float holds
	var v any
	if dec.Decode(&v) != nil {
		return ""
	}
	name := func(s string) string { return s }
	switch {
	case len(f.Options) > 0:
		name = func(s string) string {
			for _, o := range f.Options {
				if o.ID == s {
					return o.Name
				}
			}
			return s
		}
	case f.Relation != nil && f.Relation.Entity == records.UserEntity:
		name = who.name
	}
	return recordsnodes.CSVCell(said(v, name))
}

// said puts names in place of ids, in a list too, and numbers as written.
func said(v any, name func(string) string) any {
	switch x := v.(type) {
	case string:
		return name(x)
	case json.Number:
		return name(x.String())
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = said(x[i], name)
		}
		return out
	}
	return v
}

// people are the names of who made what, each asked for once.
type people struct {
	deps   data.Deps
	tenant uint64
	names  map[string]string
}

func (p *people) name(id string) string {
	if n, ok := p.names[id]; ok {
		return n
	}
	out := id
	if n, err := strconv.ParseUint(id, 10, 64); err == nil && p.deps.Users != nil {
		if u, ok := p.deps.Users(p.tenant, []uint64{n})[n]; ok {
			if out = u.DisplayName; out == "" {
				out = u.Username
			}
		}
	}
	if len(p.names) < 10000 {
		p.names[id] = out
	}
	return out
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// number is a user's id, which records keep as a number.
func number(raw json.RawMessage) string { return strings.Trim(string(raw), `"`) }

func titleOf(e records.EntityType, r data.Record) string {
	if s := strings.TrimSpace(text(r[e.TitleField])); s != "" {
		return s
	}
	return text(r["_id"])
}

func (d Deps) documents(j *takeout.Job) error {
	dd := d.Docs()
	if dd.Root == "" || dd.Records.Projections == nil {
		return nil
	}
	if _, problems := data.Entity(j.ServiceArgs, dd.Records.Projections, docs.EntityPage); problems != nil {
		return nil // no Docs here
	}
	type page struct {
		id, title, parent, volume string
		at                        time.Time
		mine                      bool
	}
	pages := map[string]page{}
	err := data.Walk(j.ServiceArgs, dd.Records, docs.EntityPage, func(e records.EntityType, r data.Record) error {
		if !records.IsNull(r["trashedAt"]) {
			return nil
		}
		at, _ := time.Parse(time.RFC3339, text(r["_updatedAt"]))
		id := text(r["_id"])
		title := strings.TrimSpace(text(r["title"]))
		if title == "" {
			title = "Untitled"
		}
		pages[id] = page{id: id, title: title, parent: text(r["parent"]), volume: text(r["volume"]), at: at, mine: number(r["_createdBy"]) == strconv.FormatUint(j.Principal.UserID, 10)}
		return nil
	})
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(pages))
	for id, p := range pages {
		if p.mine || !j.Mine {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		p := pages[id]
		out, err := dd.Export(j.ServiceArgs, id, docs.FormatMarkdown, false)
		if err != nil {
			j.Warn("The document “%s”: %s", p.title, err)
			continue
		}
		// Under the pages it lies under, as far as they are the person's to see
		dir, seen := "", map[string]bool{id: true}
		for up, ok := pages[p.parent]; ok && !seen[up.id] && len(seen) < 8; up, ok = pages[up.parent] {
			seen[up.id] = true
			dir = takeout.Safe(up.title) + "/" + dir
		}
		name := "Documents/" + dir + takeout.Safe(p.title)
		if err := copyInto(j, name+".md", p.at, io.NopCloser(strings.NewReader(string(out.Bytes)))); err != nil {
			return err
		}
		vol, err := docs.VolumeDir(dd.Root, j.Principal, p.volume)
		if err != nil {
			continue
		}
		if f, err := os.Open(filepath.Join(vol, docs.PagesFolder, id+".doc.json")); err == nil {
			if err := copyInto(j, name+".doc.json", p.at, f); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d Deps) volumes(j *takeout.Job) error {
	base := d.Root()
	if base == "" {
		return nil
	}
	root := kbservice.RootFor(base, j.Principal)
	for _, v := range kblive.Readable(j.Context(), j.Principal, root) {
		id, err := strconv.ParseUint(v.ID, 10, 64)
		if err != nil {
			continue
		}
		dir, ok := volumeservice.DirOf(root, id)
		if !ok {
			continue
		}
		if volumeservice.ReadOnly(root, dir) {
			j.Warn("The Library “%s”, which is a copy of what is kept elsewhere", v.Name)
			continue
		}
		err = filepath.WalkDir(dir, func(file string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if file != dir && strings.HasPrefix(e.Name(), ".") { // markers, what the index keeps, half written files
				if e.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if e.IsDir() {
				if e.Name() == docs.PagesFolder && filepath.Dir(file) == dir {
					return filepath.SkipDir // Documents has them
				}
				return nil
			}
			if !e.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(dir, file)
			if err != nil {
				return err
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			f, err := os.Open(file)
			if errors.Is(err, fs.ErrNotExist) {
				return nil // deleted meanwhile
			}
			if err != nil {
				return err
			}
			name := "Volumes/" + takeout.Safe(v.Name) + "/" + filepath.ToSlash(rel)
			if err := copyInto(j, name, info.ModTime(), f); err != nil {
				return err
			}
			base, kind, known := kbservice.SplitFile(e.Name())
			if !known || kind != "document" && kind != "sheet" {
				return nil
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return nil
			}
			md, err := volumeservice.TextOf(kind, raw)
			if err != nil || md == "" {
				return nil
			}
			return copyInto(j, filepath.ToSlash(filepath.Join(filepath.Dir(name), base+".md")), info.ModTime(), io.NopCloser(strings.NewReader(md)))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (d Deps) chats(j *takeout.Job) error {
	s := d.Conversations()
	if s == nil {
		return nil
	}
	before := uint64(0)
	for {
		page := s.List(conversationservice.ListArgs{ServiceArgs: j.ServiceArgs, AllWorkspaces: true, Before: before, Limit: 50})
		if page.Common.Code >= 300 {
			return errors.New(page.Common.Message)
		}
		for _, c := range page.Conversations {
			before = c.ID
			got := s.Rounds(conversationservice.RoundsArgs{ServiceArgs: j.ServiceArgs, ConversationID: c.ID})
			if got.Common.Code == 404 {
				continue // deleted meanwhile
			}
			if got.Common.Code >= 300 {
				return errors.New(got.Common.Message)
			}
			if len(got.Rounds) == 0 {
				continue
			}
			title := strings.TrimSpace(c.Title)
			if title == "" {
				title = "Chat"
			}
			var b strings.Builder
			fmt.Fprintf(&b, "# %s\n", title)
			for _, r := range got.Rounds {
				r = r.Kept() // Google allows its answers to be kept as the chat alone
				fmt.Fprintf(&b, "\n## You, %s\n\n%s\n", r.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"), r.Text)
				if r.Reply != "" {
					fmt.Fprintf(&b, "\n## Axiom\n\n%s\n", r.Reply)
				}
			}
			name := c.CreatedAt.UTC().Format("2006-01-02") + " " + title
			if err := copyInto(j, "Chats/"+takeout.Safe(name)+".md", c.UpdatedAt, io.NopCloser(strings.NewReader(b.String()))); err != nil {
				return err
			}
		}
		if !page.More || len(page.Conversations) == 0 {
			return nil
		}
	}
}

func (d Deps) chronicles(j *takeout.Job) error {
	s := d.Chronicle()
	if s == nil {
		return nil
	}
	got := s.List(chronicleservice.ListArgs{ServiceArgs: j.ServiceArgs})
	if got.Common.Code == 403 {
		return nil
	}
	if got.Common.Code >= 300 {
		return errors.New(got.Common.Message)
	}
	for _, e := range got.Entries {
		if e.TenantID != j.Principal.TenantID || j.Mine && e.OwnerID != j.Principal.UserID {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n", e.Title)
		for _, p := range []string{e.ShortSummary, e.FullSummary, e.Facts, e.FullContext} {
			if p = strings.TrimSpace(p); p != "" {
				fmt.Fprintf(&b, "\n%s\n", p)
			}
		}
		if e.Status == chronicle.StatusProposed {
			b.WriteString("\n_Proposed, not accepted yet._\n")
		}
		if err := copyInto(j, "Chronicles/"+takeout.Safe(e.Type)+"/"+takeout.Safe(e.Title)+".md", e.UpdatedAt, io.NopCloser(strings.NewReader(b.String()))); err != nil {
			return err
		}
	}
	return nil
}

// copyInto writes one file and counts it.
func copyInto(j *takeout.Job, name string, at time.Time, r io.ReadCloser) error {
	defer r.Close()
	w, err := j.Create(name, at)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	j.Items++
	return nil
}

// spooled is a file on disk that is written before its turn in the zip.
type spooled struct {
	*bufio.Writer
	f *os.File
}

func spool() (*spooled, error) {
	f, err := os.CreateTemp("", "axiom-takeout-*")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name()) // gone with the process, however it ends
	return &spooled{Writer: bufio.NewWriterSize(f, 64<<10), f: f}, nil
}

func (s *spooled) drop() { _ = s.f.Close() }

func (s *spooled) into(j *takeout.Job, name string) error {
	if err := s.Flush(); err != nil {
		return err
	}
	if _, err := s.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w, err := j.Create(name, time.Now().UTC())
	if err != nil {
		return err
	}
	_, err = io.Copy(w, s.f)
	return err
}
