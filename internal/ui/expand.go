package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/diff"
)

// Showing more code around hunks, as on GitHub: a ⋯ row below a hunk shows
// the next lines down; a hunk's @@ row shows the lines just above it. Each
// press shows 20 lines, or the whole gap when that's 20 or fewer.

const expandStep = 20

// gaps reports whether a file gets ⋯ rows: a changed file in the full diff
// (a new or deleted file is shown whole, and "since watched" doesn't
// expand).
func (m *reviewModel) gaps(fi int) bool {
	f := m.files[fi]
	if f.Binary || len(f.Hunks) == 0 || f.Status == diff.Added || f.Status == diff.Deleted {
		return false
	}
	k, _ := m.since(fi)
	return k == sinceOff || k == sinceFailed
}

// hiddenAbove is how many lines are still hidden just above hunk hi (down
// to the previous hunk, or the top of the file).
func (m *reviewModel) hiddenAbove(fi, hi int) int {
	f := m.files[fi]
	exp := m.expand[f.Path()]
	h := f.Hunks[hi]
	from := 1
	if hi > 0 {
		p := f.Hunks[hi-1]
		from = p.NewStart + p.NewCount + exp[hi-1].down
	}
	return max(h.NewStart-exp[hi].up-from, 0)
}

// hiddenBelow is how many lines are still hidden just below hunk hi; -1
// below the last hunk until the file's content has loaded.
func (m *reviewModel) hiddenBelow(fi, hi int) int {
	f := m.files[fi]
	if hi+1 < len(f.Hunks) {
		return m.hiddenAbove(fi, hi+1)
	}
	lines, ok := m.contentFor(f)
	if !ok {
		return -1
	}
	h := f.Hunks[hi]
	return max(len(lines)-(h.NewStart+h.NewCount-1)-m.expand[f.Path()][hi].down, 0)
}

// gapText is a ⋯ row's text.
func (m *reviewModel) gapText(r srow) string {
	n := m.hiddenBelow(r.file, r.hunk)
	last := r.hunk == len(m.files[r.file].Hunks)-1
	switch {
	case n < 0:
		return "⋯ rest of the file"
	case last:
		return fmt.Sprintf("⋯ %s to the end of the file", plural(n, "more line", "more lines"))
	}
	return fmt.Sprintf("⋯ %s hidden", plural(n, "line", "lines"))
}

// expandHint is the e hint for the row under the cursor ("" when e does
// nothing there).
func (m *reviewModel) expandHint() string {
	if m.cursor >= len(m.rows) {
		return ""
	}
	r := m.rows[m.cursor]
	if r.file < 0 || !m.gaps(r.file) {
		return ""
	}
	k := m.keys.key(aExpand)
	switch r.kind {
	case rGap:
		n := m.hiddenBelow(r.file, r.hunk)
		if n < 0 || n > expandStep {
			return m.keys.hints(k, fmt.Sprintf("show %d more ↓", expandStep))
		}
		return m.keys.hints(k, fmt.Sprintf("show %d ↓", n))
	case rHunk:
		n := m.hiddenAbove(r.file, r.hunk)
		if n == 0 {
			return ""
		}
		return m.keys.hints(k, fmt.Sprintf("show %d above ↑", min(n, expandStep)))
	}
	return ""
}

// expandHunk is e: on a ⋯ row, show more below the hunk above it; on a
// hunk's @@ row, show more above that hunk.
func (m *reviewModel) expandHunk() tea.Cmd {
	if m.cursor >= len(m.rows) {
		return nil
	}
	r := m.rows[m.cursor]
	if r.file < 0 || (r.kind != rGap && r.kind != rHunk) || !m.gaps(r.file) {
		m.flash(m.keys.key(aExpand) + " on a ⋯ row shows more code below it · on a hunk's @@ row, more above it")
		return nil
	}
	f := m.files[r.file]
	if m.expand[f.Path()] == nil {
		m.expand[f.Path()] = map[int]grow{}
	}
	g := m.expand[f.Path()][r.hunk]
	if r.kind == rGap {
		n := m.hiddenBelow(r.file, r.hunk)
		if n == 0 {
			return nil
		}
		if n < 0 { // the end of the file isn't known yet: applyExpansion stops there
			n = expandStep
		}
		g.down += min(n, expandStep)
	} else {
		n := m.hiddenAbove(r.file, r.hunk)
		if n == 0 {
			m.flash("nothing hidden above this hunk")
			return nil
		}
		g.up += min(n, expandStep)
	}
	m.expand[f.Path()][r.hunk] = g
	delete(m.hunkCache, r.file)
	for k := range m.pairCache {
		if k[0] == r.file {
			delete(m.pairCache, k)
		}
	}
	if _, ok := m.contentFor(f); !ok {
		m.flash("loading file…")
		return m.loadContent(f)
	}
	m.rebuildKeepingTop()
	return nil
}

// rebuildKeepingTop rebuilds the rows with the screen where it is: lines
// shown below appear under what you were reading, and the cursor follows
// its ⋯ row down, as on GitHub.
func (m *reviewModel) rebuildKeepingTop() {
	top := m.top
	m.buildRows()
	m.top = top
	m.keepInView()
}
