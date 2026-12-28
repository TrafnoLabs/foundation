package sheet

// Used is the block from the first cell of s to its last that holds
// anything, in s's rows and columns as they stand; ok is false for an empty
// sheet. More are cells that count too, by row and column.
func (s *Sheet) Used(more map[string]map[string]string) (b Block, ok bool) {
	rows, cols := s.Live()
	b = Block{Sheet: s, Col1: -1, Row1: -1}
	for y, row := range rows {
		if len(s.Cells[row]) == 0 && len(more[row]) == 0 {
			continue
		}
		for x, col := range cols {
			if _, has := s.Cells[row][col]; !has {
				if _, has = more[row][col]; !has {
					continue
				}
			}
			b.Col1, b.Row1 = max(b.Col1, x), y
		}
	}
	return b, b.Row1 >= 0
}

// Run is a formula and the cells that hold it, each as if filled from the
// first.
type Run struct {
	Block
	Formula string // as typed in the first
}

// Runs are the formulas within b, those copied down or across told once.
func (n Names) Runs(b Block) []Run {
	s := b.Sheet
	rows, cols := s.Live()
	alike := map[[2]int]string{}
	for y := b.Row0; y <= b.Row1; y++ {
		for x := b.Col0; x <= b.Col1; x++ {
			if c := s.Cells[rows[y]][cols[x]]; c.Formula != "" {
				alike[[2]int{x, y}] = n.Alike(c.Formula, s.ID, x, y)
			}
		}
	}
	var out []Run
	for y := b.Row0; y <= b.Row1; y++ {
		for x := b.Col0; x <= b.Col1; x++ {
			like, ok := alike[[2]int{x, y}]
			if !ok {
				continue
			}
			down, across := y, x
			for alike[[2]int{x, down + 1}] == like {
				down++
			}
			for alike[[2]int{across + 1, y}] == like {
				across++
			}
			r := Run{Block: Block{Sheet: s, Col0: x, Row0: y, Col1: x, Row1: down}, Formula: n.Formula(s.Cells[rows[y]][cols[x]].Formula, s.ID)}
			if across-x > down-y {
				r.Col1, r.Row1 = across, y
			}
			for i := r.Row0; i <= r.Row1; i++ {
				for k := r.Col0; k <= r.Col1; k++ {
					delete(alike, [2]int{k, i})
				}
			}
			out = append(out, r)
		}
	}
	return out
}
