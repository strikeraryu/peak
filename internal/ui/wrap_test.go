package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/diff"
)

func TestLongLinesWrap(t *testing.T) {
	long := "const message = \"" + strings.Repeat("abcdefghij", 30) + "\" // END"
	d := "diff --git a/w.go b/w.go\n--- a/w.go\n+++ b/w.go\n@@ -1,2 +1,3 @@\n short\n+" + long + "\n after\n"
	for _, layout := range []string{"unified", "split"} {
		t.Run(layout, func(t *testing.T) {
			m := testModel(t, 160, 50)
			files, err := diff.Parse(d)
			if err != nil {
				t.Fatal(err)
			}
			m.files = files
			m.byPath = map[string]int{"w.go": 0}
			m.sess.Files = nil
			m.sess.Layout = layout
			m.focus, m.view = paneStream, viewStream
			m.invalidate()

			var wrapped []int
			for i, r := range m.rows {
				if (r.kind == rLine || r.kind == rPair) && r.wrap > 0 {
					wrapped = append(wrapped, i)
				}
			}
			if len(wrapped) == 0 {
				t.Fatal("the long line should wrap onto more rows")
			}
			// All of the line is on screen, ending with its last characters.
			view := ansi.Strip(strings.Join(m.renderStream(m.streamW()-2, 50), "\n"))
			if !strings.Contains(view, "// END") {
				t.Fatalf("the end of the long line should be visible:\n%s", view)
			}
			for _, l := range m.renderStream(m.streamW()-2, 50) {
				if w := ansi.StringWidth(l); w > m.streamW()-2 {
					t.Fatalf("a row is wider than the panel (%d > %d): %q", w, m.streamW()-2, ansi.Strip(l))
				}
			}
			// j moves line by line, skipping the wrapped rows.
			first := wrapped[0] - 1
			m.cursor = first
			m.moveCursor(1)
			if m.rows[m.cursor].wrap != 0 || m.cursor <= wrapped[len(wrapped)-1] {
				t.Fatalf("j should skip the rest of the wrapped line: at %d", m.cursor)
			}
			m.moveCursor(-1)
			if m.cursor != first {
				t.Fatalf("k should come back to the wrapped line's first row: %d, want %d", m.cursor, first)
			}
			if !m.onCursorLine(wrapped[0]) {
				t.Fatal("the whole wrapped line should be highlighted with the cursor")
			}
			// W turns wrapping off: one row per line, cut at the edge.
			key(m, "W")
			for _, r := range m.rows {
				if r.wrap > 0 {
					t.Fatal("with wrapping off there should be no extra rows")
				}
			}
			if !m.sess.NoWrap {
				t.Fatal("W should save the choice in the session")
			}
		})
	}
}
