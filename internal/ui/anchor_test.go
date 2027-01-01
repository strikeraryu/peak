package ui

import (
	"fmt"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// at is what the cursor is on and where on screen: no jump means both stay.
type at struct{ newNo, off int }

func cursorAt(m *reviewModel) at {
	return at{m.rows[m.cursor].newNo, m.cursor - m.top}
}

func onNewLine(t *testing.T, m *reviewModel, n int) {
	t.Helper()
	m.resize(200, 20) // a short Diff, so the rows scroll
	m.buildRows()
	if len(m.rows) <= m.streamH()+6 {
		t.Fatalf("test needs more rows than the screen: %d rows, %d high", len(m.rows), m.streamH())
	}
	for i, r := range m.rows {
		if r.wrap == 0 && (r.kind == rLine || r.kind == rPair) && r.newNo == n {
			m.cursor = i
			m.top = max(i-4, 0)
			m.ensureVisible()
			return
		}
	}
	t.Fatalf("no row for new line %d", n)
}

func TestNoJumpOnViewSwitch(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	lines := func(changed func(i int) bool, tag string) string {
		var b string
		for i := 1; i <= 80; i++ {
			if changed(i) {
				b += fmt.Sprintf("line%d %s\n", i, tag)
			} else {
				b += fmt.Sprintf("line%d\n", i)
			}
		}
		return b
	}
	none := func(int) bool { return false }
	early := func(i int) bool { return i <= 12 }           // changed before watching
	late := func(i int) bool { return i <= 12 || i >= 60 } // and more after
	base := commitFile(t, repo, lines(none, ""))
	h1 := commitFile(t, repo, lines(early, "A"))
	h2 := commitFile(t, repo, func() string {
		var b string
		for i := 1; i <= 80; i++ {
			switch {
			case i >= 60:
				b += fmt.Sprintf("line%d Z\n", i)
			case late(i):
				b += fmt.Sprintf("line%d A\n", i)
			default:
				b += fmt.Sprintf("line%d\n", i)
			}
		}
		return b
	}())
	m := testModel(t, 200, 50)
	files, _ := diff.Parse(git(t, repo, "diff", base, h1) + "\n")
	m.files, m.byPath = files, map[string]int{"a.go": 0}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.RepoPath, m.sess.HeadSHA, m.sess.BaseSHA = repo, h1, base
	m.sess.Layout = "unified"
	m.focus, m.view = paneStream, viewStream
	m.invalidate()
	m.buildRows()
	m.cursor = m.rowOfFile(0)
	key(m, "w")
	m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: h2, BaseRefOid: base}, diff: git(t, repo, "diff", base, h2) + "\n"})
	m.buildRows()
	run(m, m.sinceCmds())

	// t with the header on screen (6 rows down) and the cursor in the
	// file: the header stays on its row, the cursor goes onto it, only the
	// lines under it change. t again: the very same screen.
	onNewLine(t, m, 70)
	hdr := m.rowOfFile(0)
	m.top = max(hdr-6, 0)
	want := hdr - m.top
	if want < 2 {
		t.Fatalf("test needs the header lower on screen: row %d", hdr)
	}
	m.cursor = hdr + 3
	key(m, "t")
	if m.cursor != m.rowOfFile(0) || m.cursor-m.top != want {
		t.Fatalf("t: header should stay %d rows down with the cursor on it, got off %d", want, m.cursor-m.top)
	}
	key(m, "t")
	if m.cursor != m.rowOfFile(0) || m.cursor-m.top != want {
		t.Fatalf("t again: same screen, got off %d", m.cursor-m.top)
	}
	// Deep in the file (the header pinned on top): it stays at the top.
	onNewLine(t, m, 75)
	if m.pinnedFile() != 0 {
		m.top = m.cursor - 2
	}
	key(m, "t")
	if m.cursor != m.rowOfFile(0) || m.cursor-m.top != 0 {
		t.Fatalf("pinned: header at the top, got off %d", m.cursor-m.top)
	}
}

func TestNoJumpOnLayoutAndResize(t *testing.T) {
	m := tallModel(t)
	onNewLine(t, m, 60)
	want := cursorAt(m)
	key(m, "d") // side by side
	if got := cursorAt(m); got != want || !m.split() {
		t.Fatalf("layout switch moved the cursor: %+v → %+v", want, got)
	}
	key(m, "d")
	m.resize(150, 20)
	m.buildRows()
	if got := cursorAt(m); got.newNo != 60 {
		t.Fatalf("resize lost the line: %+v", got)
	}
}

func TestNoJumpOnExpand(t *testing.T) {
	m := expandModel(t)
	// Up, on the second hunk's @@ row: the @@ row stays where it is.
	m.cursor = rowsOf(m, rHunk)[1]
	m.top = max(m.cursor-5, 0)
	row, off := m.rows[m.cursor], m.cursor-m.top
	key(m, "e")
	if r := m.rows[m.cursor]; r.kind != rHunk || r.hunk != row.hunk || m.cursor-m.top != off {
		t.Fatalf("e on @@: cursor should stay on it, same place (off %d → %d)", off, m.cursor-m.top)
	}
	// Down, on the ⋯ row: the screen stays, the cursor follows the ⋯ row.
	m.cursor = rowsOf(m, rGap)[0]
	m.top = max(m.cursor-5, 0)
	top := m.top
	key(m, "e")
	if m.top != top {
		t.Fatalf("e on ⋯: the screen shouldn't scroll (top %d → %d)", top, m.top)
	}
	if k := m.rows[m.cursor].kind; k != rGap && k != rHunk {
		t.Fatalf("cursor should be on the ⋯ row (or the next hunk once joined), got %d", k)
	}
}

func TestNoJumpOnNewComment(t *testing.T) {
	m := tallModel(t)
	onNewLine(t, m, 60)
	want := cursorAt(m)
	m.sess.Comments = append(m.sess.Comments, &session.Comment{ID: "z", Path: "x.go", Line: 30, Side: "RIGHT", Body: "above", Status: session.CEdited})
	m.afterCommentsChanged()
	if got := cursorAt(m); got != want {
		t.Fatalf("a comment added above moved the cursor: %+v → %+v", want, got)
	}
}

// twoFiles has x.go then y.go, each with enough lines to scroll.
func twoFiles(t *testing.T) *reviewModel {
	t.Helper()
	var d string
	for _, name := range []string{"x.go", "y.go", "z.go"} {
		d += "diff --git a/" + name + " b/" + name + "\n--- a/" + name + "\n+++ b/" + name + "\n@@ -1,0 +1,12 @@\n"
		for i := 1; i <= 12; i++ {
			d += fmt.Sprintf("+%s %d\n", name, i)
		}
	}
	files, err := diff.Parse(d)
	if err != nil {
		t.Fatal(err)
	}
	m := testModel(t, 200, 20)
	m.files, m.byPath = files, map[string]int{"x.go": 0, "y.go": 1, "z.go": 2}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.Layout = "unified"
	m.focus, m.view = paneStream, viewStream
	m.cfg.FoldReviewed = true
	m.invalidate()
	return m
}

func TestNoJumpOnMarkReviewed(t *testing.T) {
	m := twoFiles(t)
	// y.go's header 4 rows down the screen; r on it: z.go (next) takes
	// that place, nothing else scrolls.
	y := m.rowOfFile(1)
	m.cursor, m.top = y, y-4
	key(m, "r")
	if m.cursorFile() != 2 || m.rows[m.cursor].kind != rFile || m.cursor-m.top != 4 {
		t.Fatalf("next file should take its place: file %d, off %d", m.cursorFile(), m.cursor-m.top)
	}
}

func TestNoJumpOnFold(t *testing.T) {
	m := twoFiles(t)
	// Header visible 2 rows down, cursor inside: fold keeps the header there.
	y := m.rowOfFile(1)
	m.cursor, m.top = y+5, y-2
	key(m, " ")
	if m.cursor != m.rowOfFile(1) || m.cursor-m.top != 2 {
		t.Fatalf("fold: header should stay 2 rows down, got %d", m.cursor-m.top)
	}
	key(m, " ") // unfold: on the header, stays
	if m.cursor-m.top != 2 {
		t.Fatalf("unfold moved: %d", m.cursor-m.top)
	}
	// Deep in the file (header pinned on top): fold puts it at the top.
	m.cursor, m.top = y+10, y+6
	key(m, " ")
	if m.cursor != m.rowOfFile(1) || m.cursor-m.top > 3 {
		t.Fatalf("fold from deep inside: header near the top, got %d", m.cursor-m.top)
	}
}

func TestNoJumpWhenFileGoes(t *testing.T) {
	m := twoFiles(t)
	y := m.rowOfFile(1)
	m.cursor, m.top = y+3, y-4
	// y.go gets filtered out: z.go takes its header's place.
	m.cfg.Repos = nil
	m.sess.Filters.Globs = []string{"y.go"}
	m.invalidate()
	if m.cursorFile() != 2 || m.cursor-m.top != 4 {
		t.Fatalf("file gone: next file in its place, got file %d off %d", m.cursorFile(), m.cursor-m.top)
	}
}

func TestNoJumpOnDismissComment(t *testing.T) {
	m := twoFiles(t)
	m.sess.Comments = []*session.Comment{{ID: "c", Path: "y.go", Line: 6, Side: "RIGHT", Body: "hm", Status: session.CEdited}}
	m.afterCommentsChanged()
	for i, r := range m.rows {
		if r.kind == rComment {
			m.cursor, m.top = i, i-5
			break
		}
	}
	key(m, "d")
	if r := m.rows[m.cursor]; r.newNo != 6 || r.file != 1 || m.cursor-m.top > 5 {
		t.Fatalf("dismissed: cursor should be on its line (6), got %+v off %d", r, m.cursor-m.top)
	}
}

// tallModel is expandModel with a lot shown, so it scrolls.
func tallModel(t *testing.T) *reviewModel {
	m := expandModel(t)
	for i := 0; i < 2; i++ {
		m.cursor = rowsOf(m, rGap)[0]
		key(m, "e")
	}
	return m
}

func TestNoJumpOnSectionToggle(t *testing.T) {
	m := twoFiles(t)
	m.cursor = m.rowOfFile(0)
	key(m, "r") // x.go reviewed: a REVIEWED section
	sec := -1
	for i, r := range m.rows {
		if r.kind == rSection && r.sec == secReviewed {
			sec = i
		}
	}
	if sec < 0 {
		t.Fatal("want a REVIEWED section")
	}
	m.cursor, m.top = sec, max(sec-5, 0)
	off := m.cursor - m.top
	key(m, "enter") // hide it
	// It stays put, unless the Diff got shorter than the screen from there
	// (nothing left below to fill it): then it shows the end, no blank space.
	atEnd := m.top == max(len(m.rows)-m.streamH(), 0)
	if m.rows[m.cursor].kind != rSection || (m.cursor-m.top != off && !atEnd) {
		t.Fatalf("hiding: the section header should stay put (%d → %d)", off, m.cursor-m.top)
	}
	m.top = m.cursor - off
	m.keepInView()
	off = m.cursor - m.top
	key(m, "enter") // show it
	if m.rows[m.cursor].kind != rSection || m.cursor-m.top != off {
		t.Fatalf("showing: the section header should stay put (%d → %d)", off, m.cursor-m.top)
	}
}
