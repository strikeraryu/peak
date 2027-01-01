package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func typeText(m *reviewModel, s string) {
	for _, r := range s {
		if r == ' ' {
			m.handleKey(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			continue
		}
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestPatternSmartcase(t *testing.T) {
	if !newPattern("flag").in("DisableAuthCheckFlag") {
		t.Fatal("lowercase query should ignore case")
	}
	if newPattern("Flag").in("the flag") {
		t.Fatal("a capital letter should make it match case")
	}
	got := newPattern("ab").ranges("\tab xab")
	if len(got) != 2 || got[0] != [2]int{4, 6} || got[1] != [2]int{8, 10} {
		t.Fatalf("ranges with a tab: %v", got)
	}
}

func TestDiffSearch(t *testing.T) {
	m := testModel(t, 160, 40)
	m.focus = paneStream
	m.cursor, m.top = 0, 0
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.search.typing {
		t.Fatal("/ should start typing a search")
	}
	if !strings.Contains(ansi.Strip(m.renderHints()), "/") {
		t.Fatal("the search line should show")
	}
	typeText(m, "flag")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	hits := m.searchHits()
	if len(hits) < 2 {
		t.Fatalf("want several matches for flag, got %d", len(hits))
	}
	first := m.cursor
	if r, ok := m.search.rows[hits[m.search.cur]]; !ok || r != first {
		t.Fatal("cursor should be on the match")
	}
	if c := m.searchCount(); !strings.HasPrefix(c, "1 of ") {
		t.Fatalf("count: %q", c)
	}
	// The match is coloured in the row.
	if row := m.renderRow(first, 150); !strings.Contains(row, "1mflag") {
		t.Fatalf("match not highlighted: %q", row)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.cursor <= first {
		t.Fatalf("n should go to the next match: %d → %d", first, m.cursor)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
	if m.cursor != first {
		t.Fatalf("N should come back: want %d got %d", first, m.cursor)
	}
	// Going back from the first match goes round to the last.
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
	if m.search.cur != len(m.searchHits())-1 {
		t.Fatalf("N from the first should wrap to the last, got %d", m.search.cur)
	}
	// esc ends the search; n is the next hunk again.
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.search.query != "" {
		t.Fatal("esc should clear the search")
	}
	m.cursor = 0
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.rows[m.cursor].kind != rHunk {
		t.Fatal("without a search, n jumps to a hunk")
	}
}

func TestDiffSearchOpensFoldedFile(t *testing.T) {
	m := testModel(t, 160, 40)
	m.focus = paneStream
	// Fold every file, then search for something inside one.
	for _, f := range m.files {
		m.sess.Folded[f.Path()] = true
	}
	m.buildRows()
	m.cursor, m.top = 0, 0
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	typeText(m, "DisableAuthCheckFlag")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.searchHits()) == 0 {
		t.Fatal("want matches")
	}
	r := m.rows[m.cursor]
	if r.kind != rLine && r.kind != rPair {
		t.Fatalf("cursor should be on the matching line, got kind %d", r.kind)
	}
	if m.folded(r.file) {
		t.Fatal("the file should have opened")
	}
}

func TestDiffSearchNoMatch(t *testing.T) {
	m := testModel(t, 160, 40)
	m.focus = paneStream
	before := m.cursor
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	typeText(m, "zzzqqq")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.search.query != "" || m.cursor != before {
		t.Fatal("no match: no search, cursor stays")
	}
}

func TestExploreFilter(t *testing.T) {
	m := testModel(t, 160, 40)
	m.focus = paneExplorer
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	typeText(m, "pkg")
	if n := m.filterCount(); n != 2 {
		t.Fatalf("pkg: want the 2 shown files, got %d", n)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	m.handleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	m.handleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	typeText(m, "cmd")
	files := 0
	for _, r := range m.erows {
		if r.kind == eFile {
			files++
			if p := m.files[r.node.file].Path(); !strings.Contains(p, "cmd") {
				t.Fatalf("filter kept %s", p)
			}
		}
	}
	if r := m.erows[m.expCursor]; r.kind != eFile {
		t.Fatal("cursor should be on the first matching file")
	}
	head := ansi.Strip(m.renderExplorer(50, 20)[0])
	if !strings.Contains(head, "/cmd") || !strings.Contains(head, "2 files") {
		t.Fatalf("filter line: %q", head)
	}
	m.search.input = "cmdutil"
	m.setFilter("cmdutil")
	if m.filterCount() != 1 {
		t.Fatalf("cmdutil: want 1 file, got %d", m.filterCount())
	}
	want := m.erows[m.expCursor].node.file
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.search.typing || m.expFilter != "cmdutil" {
		t.Fatal("enter stops typing and keeps the filter")
	}
	if m.cursorFile() != want {
		t.Fatal("enter should open the file in the Diff")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.expFilter != "" {
		t.Fatal("esc clears the filter")
	}
	all := 0
	for _, r := range m.erows {
		if r.kind == eFile {
			all++
		}
	}
	if all < files || all <= 1 {
		t.Fatal("all files should be back")
	}
}

func TestSubmitHintInDiff(t *testing.T) {
	m := testModel(t, 400, 40)
	m.focus = paneStream
	if h := ansi.Strip(m.renderHints()); !strings.Contains(h, "P submit review") {
		t.Fatalf("Diff hints should show P: %q", h)
	}
	m.setSearch("flag")
	if h := ansi.Strip(m.renderHints()); !strings.Contains(h, "P submit review") {
		t.Fatalf("search hints should show P: %q", h)
	}
}
