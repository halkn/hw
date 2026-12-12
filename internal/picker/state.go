// Package picker is the full-screen list the herdr popups open. Filtering,
// the cursor and the marks live in State, apart from the screen, so they can
// be tested without a terminal.
package picker

import "github.com/sahilm/fuzzy"

// State keeps the rows in the order given while the query is empty, and in the
// matcher's rank otherwise. Rows are told apart by their index, so two rows
// may read the same.
type State struct {
	rows     []string
	query    string
	matches  []int
	cursor   int
	selected map[int]bool
}

func NewState(rows []string) *State {
	s := &State{rows: rows, selected: map[int]bool{}}
	s.refilter()
	return s
}

func (s *State) SetQuery(q string) {
	if q == s.query {
		return
	}
	s.query = q
	s.refilter()
	s.cursor = 0
}

func (s *State) refilter() {
	s.matches = s.matches[:0]
	if s.query == "" {
		for i := range s.rows {
			s.matches = append(s.matches, i)
		}
	} else {
		for _, m := range fuzzy.Find(s.query, s.rows) {
			s.matches = append(s.matches, m.Index)
		}
	}
	s.cursor = min(s.cursor, max(len(s.matches)-1, 0))
}

func (s *State) Move(delta int) {
	if len(s.matches) == 0 {
		return
	}
	s.cursor = min(max(s.cursor+delta, 0), len(s.matches)-1)
}

func (s *State) Toggle() {
	if i, ok := s.Current(); ok {
		if s.selected[i] {
			delete(s.selected, i)
		} else {
			s.selected[i] = true
		}
	}
}

// Current is the index of the row under the cursor.
func (s *State) Current() (int, bool) {
	if len(s.matches) == 0 {
		return 0, false
	}
	return s.matches[s.cursor], true
}

// Chosen is the marked rows in the order given, or the one under the cursor
// when nothing is marked.
func (s *State) Chosen() []int {
	var out []int
	for i := range s.rows {
		if s.selected[i] {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		if i, ok := s.Current(); ok {
			out = append(out, i)
		}
	}
	return out
}

func (s *State) Matches() []int        { return s.matches }
func (s *State) Row(i int) string      { return s.rows[i] }
func (s *State) Query() string         { return s.query }
func (s *State) Cursor() int           { return s.cursor }
func (s *State) Total() int            { return len(s.rows) }
func (s *State) IsSelected(i int) bool { return s.selected[i] }
func (s *State) SelectedCount() int    { return len(s.selected) }
