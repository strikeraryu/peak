package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// expandModel has one 100-line file with changes at lines 30 and 60, and
// its content loaded.
func expandModel(t *testing.T) *reviewModel {
	t.Helper()
	d := "diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n" +
		"@@ -30,1 +30,1 @@\n-old30\n+new30\n" +
		"@@ -60,1 +60,1 @@\n-old60\n+new60\n"
	files, err := diff.Parse(d)
	if err != nil {
		t.Fatal(err)
	}
	m := testModel(t, 200, 60)
	m.files, m.byPath = files, map[string]int{"x.go": 0}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.HeadSHA = "h"
	content := make([]string, 100)
	for i := range content {
		content[i] = fmt.Sprintf("line%d", i+1)
	}
	content[29], content[59] = "new30", "new60"
	m.content[contentKey("h", "x.go")] = content
	m.focus, m.view = paneStream, viewStream
	m.sess.Layout = "unified"
	m.invalidate()
	m.buildRows()
	return m
}

func rowsOf(m *reviewModel, k rowKind) []int {
	var out []int
	for i, r := range m.rows {
		if r.kind == k && r.file == 0 {
			out = append(out, i)
		}
	}
	return out
}

func shownLines(m *reviewModel) []int {
	var out []int
	for _, h := range m.hunksFor(0) {
		for _, l := range h.Lines {
			if l.NewNo > 0 { // removed lines have no new-side number
				out = append(out, l.NewNo)
			}
		}
	}
	return out
}

func TestExpandLikeGitHub(t *testing.T) {
	m := expandModel(t)
	gaps := rowsOf(m, rGap)
	if len(gaps) != 2 {
		t.Fatalf("want a ⋯ row between the hunks and one at the end, got %d", len(gaps))
	}
	if got := ansi.Strip(m.renderRow(gaps[0], 150)); !strings.Contains(got, "⋯ 29 lines hidden") {
		t.Fatalf("between: %q", got)
	}
	if got := ansi.Strip(m.renderRow(gaps[1], 150)); !strings.Contains(got, "40 more lines to the end") {
		t.Fatalf("end: %q", got)
	}

	// e on the ⋯ row between: 20 lines down from the first hunk.
	m.cursor = gaps[0]
	if h := ansi.Strip(m.renderHints()); !strings.Contains(h, "e show 20 more ↓") {
		t.Fatalf("hint: %q", h)
	}
	key(m, "e")
	got := shownLines(m)
	if got[0] != 30 || got[1] != 31 || got[20] != 50 {
		t.Fatalf("down: want 31..50 after line 30, got %v", got)
	}
	if strings.Contains(fmt.Sprint(got), " 29 ") {
		t.Fatal("down shouldn't show anything above")
	}

	// e on the second hunk's @@ row: the 9 lines left above it, so the
	// hunks join and the ⋯ row between goes.
	m.cursor = rowsOf(m, rHunk)[1]
	if h := ansi.Strip(m.renderHints()); !strings.Contains(h, "e show 9 above ↑") {
		t.Fatalf("hint on @@: %q", h)
	}
	key(m, "e")
	got = shownLines(m)
	if len(rowsOf(m, rGap)) != 1 {
		t.Fatal("the gap is all shown: only the end ⋯ row is left")
	}
	want := 0
	for _, n := range got {
		if n == 59 {
			want++
		}
	}
	if want != 1 {
		t.Fatalf("line 59 should show exactly once: %v", got)
	}

	// e on the first hunk's @@ row: 20 above, then the last 9.
	m.cursor = rowsOf(m, rHunk)[0]
	key(m, "e")
	if got := shownLines(m); got[0] != 10 {
		t.Fatalf("up: want from line 10, got %v", got[:3])
	}
	m.cursor = rowsOf(m, rHunk)[0]
	key(m, "e")
	if got := shownLines(m); got[0] != 1 {
		t.Fatalf("up again: want from line 1, got %v", got[:3])
	}
	m.cursor = rowsOf(m, rHunk)[0]
	key(m, "e")
	if !strings.Contains(m.toast, "nothing hidden above") {
		t.Fatalf("top of the file: %q", m.toast)
	}

	// The end: 20, then the last 20, then no ⋯ row.
	for i := 0; i < 2; i++ {
		m.cursor = rowsOf(m, rGap)[0]
		key(m, "e")
	}
	if len(rowsOf(m, rGap)) != 0 {
		t.Fatal("everything shown: no ⋯ rows")
	}
	if got := shownLines(m); got[len(got)-1] != 100 {
		t.Fatalf("down to the end: %v", got[len(got)-3:])
	}

	// e on a code line does nothing and says where to press it.
	m.cursor = rowsOf(m, rLine)[3]
	before := len(shownLines(m))
	key(m, "e")
	if len(shownLines(m)) != before || !strings.Contains(m.toast, "on a ⋯ row") {
		t.Fatalf("e on a code line: %q", m.toast)
	}
}

func TestExpandEndBeforeContentLoads(t *testing.T) {
	m := expandModel(t)
	m.content = map[string][]string{}
	m.invalidate()
	m.buildRows()
	gaps := rowsOf(m, rGap)
	if got := ansi.Strip(m.renderRow(gaps[len(gaps)-1], 150)); !strings.Contains(got, "rest of the file") {
		t.Fatalf("end row without content: %q", got)
	}
}
