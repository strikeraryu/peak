package ui

import (
	"fmt"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/strikeraryu/peak/internal/diff"
)

// "/" search. In the Diff it finds lines (n / N go through the matches);
// in Explore it filters the file list as you type.

type searchState struct {
	typing bool
	pane   pane   // the panel being typed into
	input  string // what's typed so far
	query  string // the Diff's active search ("" when none)
	cur    int    // index of the match last jumped to, -1 none
	hits   []searchHit
	rows   map[searchHit]int // hit → its row, for files that aren't folded
	stale  bool
}

// searchHit is one matching diff line: a file, a hunk and a line in it.
type searchHit struct{ file, hunk, line int }

var (
	cMatch    = lipgloss.Color("#e0af68")
	cMatchCur = lipgloss.Color("#ff9e64")
	cMatchFg  = lipgloss.Color("#1a1b26")
)

// pattern is a search query ready to match: smartcase, as in vim (case is
// ignored unless the query has a capital letter).
type pattern struct {
	q    []rune
	fold bool
}

func newPattern(q string) pattern {
	p := pattern{q: []rune(q), fold: true}
	for _, r := range p.q {
		if unicode.IsUpper(r) {
			p.fold = false
			return p
		}
	}
	return p
}

func (p pattern) runes(s string) []rune {
	rs := []rune(s)
	if p.fold {
		for i, r := range rs {
			rs[i] = unicode.ToLower(r)
		}
	}
	return rs
}

func (p pattern) index(rs []rune, from int) int {
	n := len(p.q)
	if n == 0 {
		return -1
	}
outer:
	for i := from; i+n <= len(rs); i++ {
		for j := 0; j < n; j++ {
			if rs[i+j] != p.q[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}

func (p pattern) in(s string) bool { return p.index(p.runes(s), 0) >= 0 }

// ranges returns the display columns [from, to) of every match in text
// (tabs expanded, as the Diff draws them).
func (p pattern) ranges(text string) [][2]int {
	rs := p.runes(expandTabs(text))
	var out [][2]int
	col := make([]int, len(rs)+1)
	for i, r := range rs {
		col[i+1] = col[i] + runewidth.RuneWidth(r)
	}
	for i := p.index(rs, 0); i >= 0; i = p.index(rs, i+len(p.q)) {
		out = append(out, [2]int{col[i], col[i+len(p.q)]})
	}
	return out
}

// --- the Diff ---

// searchHits lists the matching lines of the files in the Diff, in order.
func (m *reviewModel) searchHits() []searchHit {
	s := &m.search
	if s.query == "" {
		return nil
	}
	if !s.stale && s.hits != nil {
		return s.hits
	}
	p := newPattern(s.query)
	s.hits = []searchHit{}
	for sec := 0; sec < numSections; sec++ {
		if !m.sectionVisible(sec) {
			continue
		}
		for _, fi := range m.data.sections[sec] {
			for hi, h := range m.hunksFor(fi) {
				for li, l := range h.Lines {
					if p.in(l.Text) {
						s.hits = append(s.hits, searchHit{fi, hi, li})
					}
				}
			}
		}
	}
	// Where each hit is in the Diff (files that aren't folded).
	s.rows = map[searchHit]int{}
	type lineKey struct {
		file, hunk int
		kind       diff.LineKind
		old, new   int
	}
	byLine := map[lineKey]int{}
	indexed := map[[2]int]bool{}
	for i, r := range m.rows {
		if r.wrap > 0 {
			continue
		}
		switch r.kind {
		case rLine:
			s.rows[searchHit{r.file, r.hunk, r.idx}] = i
		case rPair:
			k := func(l *diff.Line) lineKey { return lineKey{r.file, r.hunk, l.Kind, l.OldNo, l.NewNo} }
			if !indexed[[2]int{r.file, r.hunk}] {
				indexed[[2]int{r.file, r.hunk}] = true
				lines := m.hunksFor(r.file)[r.hunk].Lines
				for li := range lines {
					byLine[k(&lines[li])] = li
				}
			}
			left, right := m.lineAt(r)
			for _, l := range []*diff.Line{left, right} {
				if l == nil {
					continue
				}
				if li, ok := byLine[k(l)]; ok {
					h := searchHit{r.file, r.hunk, li}
					if _, seen := s.rows[h]; !seen {
						s.rows[h] = i
					}
				}
			}
		}
	}
	s.stale = false
	return s.hits
}

// hitPos is where a hit is: its row, or (folded file) its file's header
// row with sub > 0, so it counts as after the header.
func (m *reviewModel) hitPos(i int) (row, sub int) {
	h := m.search.hits[i]
	if r, ok := m.search.rows[h]; ok {
		return r, 0
	}
	return m.rowOfFile(h.file), 1 + i
}

// jumpMatch moves to the next (d > 0) or previous match from the cursor,
// going round at the ends.
func (m *reviewModel) jumpMatch(d int) {
	hits := m.searchHits()
	if len(hits) == 0 {
		m.flashErr("no match for /" + m.search.query)
		return
	}
	pick, wrapped := -1, false
	if d > 0 {
		for i := range hits {
			if r, sub := m.hitPos(i); r > m.cursor || (r == m.cursor && sub > 0) {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick, wrapped = 0, true
		}
	} else {
		for i := len(hits) - 1; i >= 0; i-- {
			if r, _ := m.hitPos(i); r >= 0 && r < m.cursor {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick, wrapped = len(hits)-1, true
		}
	}
	// Several hits on one row (side by side): count it as the first.
	if r, sub := m.hitPos(pick); sub == 0 {
		for pick > 0 {
			if pr, ps := m.hitPos(pick - 1); ps == 0 && pr == r {
				pick--
				continue
			}
			break
		}
	}
	h := hits[pick]
	if m.folded(h.file) {
		m.sess.Folded[m.files[h.file].Path()] = false
		m.buildRows()
		m.searchHits()
	}
	row, ok := m.search.rows[h]
	if !ok {
		return
	}
	m.cursor = row
	if row < m.top || row >= m.top+m.streamH() {
		m.top = row - m.streamH()/2
	}
	m.ensureVisible()
	m.syncExplorer()
	m.search.cur = pick
	m.rowCache = nil
	if wrapped {
		if d > 0 {
			m.flash("search went round to the top")
		} else {
			m.flash("search went round to the bottom")
		}
	}
}

// setSearch starts (q != "") or clears the Diff's search.
func (m *reviewModel) setSearch(q string) {
	m.search.query, m.search.cur, m.search.hits, m.search.stale = q, -1, nil, true
	m.rowCache = nil
}

// searchCount is "3 of 17" when the cursor is on a match, else "17 matches".
func (m *reviewModel) searchCount() string {
	hits := m.searchHits()
	if c := m.search.cur; c >= 0 && c < len(hits) {
		if r, ok := m.search.rows[hits[c]]; ok && r == m.cursor {
			return fmt.Sprintf("%d of %d", c+1, len(hits))
		}
	}
	if len(hits) == 1 {
		return "1 match"
	}
	return fmt.Sprintf("%d matches", len(hits))
}

// curHit is the line of the match the cursor is on, for its brighter colour.
func (m *reviewModel) curHit() *diff.Line {
	hits := m.searchHits()
	c := m.search.cur
	if c < 0 || c >= len(hits) {
		return nil
	}
	h := hits[c]
	return &m.hunksFor(h.file)[h.hunk].Lines[h.line]
}

// renderMarked draws a code line like highlighter.render, with the search
// matches in ranges coloured.
func (h *highlighter) renderMarked(file string, l diff.Line, w int, bg lipgloss.Color, ranges [][2]int, cur bool) string {
	text := expandTabs(l.Text)
	var toks []token
	if l.Extra {
		toks = []token{{text: text, fg: cDim}}
	} else {
		toks = h.tokens(file, text)
	}
	mbg := cMatch
	if cur {
		mbg = cMatchCur
	}
	var b strings.Builder
	used, ri, last := 0, 0, ""
	for _, t := range toks {
		for _, r := range t.text {
			rw := runewidth.RuneWidth(r)
			if used+rw > w {
				goto done
			}
			for ri < len(ranges) && used >= ranges[ri][1] {
				ri++
			}
			st := sgr(t.fg, bg, t.bold)
			if ri < len(ranges) && used >= ranges[ri][0] {
				st = sgr(cMatchFg, mbg, true)
			}
			if st != last {
				b.WriteString(st)
				last = st
			}
			b.WriteRune(r)
			used += rw
		}
	}
done:
	if used < w {
		b.WriteString(sgr("", bg, false))
		b.WriteString(strings.Repeat(" ", w-used))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

// --- typing ---

func (m *reviewModel) startSearch(p pane) {
	m.search.typing, m.search.pane, m.search.input = true, p, ""
	if p == paneExplorer {
		m.search.input = m.expFilter
	}
}

func (m *reviewModel) searchKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.search
	if m.focus != s.pane {
		s.typing = false
		return nil
	}
	changed := false
	switch msg.Type {
	case tea.KeyRunes:
		s.input += string(msg.Runes)
		changed = true
	case tea.KeySpace:
		s.input += " "
		changed = true
	case tea.KeyBackspace:
		if s.input == "" {
			s.typing = false
			return nil
		}
		r := []rune(s.input)
		s.input = string(r[:len(r)-1])
		changed = true
	case tea.KeyCtrlU:
		s.input, changed = "", true
	case tea.KeyEsc:
		s.typing = false
		if s.pane == paneExplorer {
			m.setFilter("")
		}
		return nil
	case tea.KeyEnter:
		s.typing = false
		if s.pane == paneExplorer {
			if m.expFilter == "" {
				return nil
			}
			if m.expCursor < len(m.erows) && m.erows[m.expCursor].kind == eFile {
				return m.explorerSelect()
			}
			return nil
		}
		q := s.input
		if q == "" {
			q = s.query // like vim: an empty search repeats the last one
		}
		if q == "" {
			return nil
		}
		m.setSearch(q)
		m.jumpMatch(1)
		if len(m.searchHits()) == 0 {
			m.setSearch("")
		}
		return nil
	case tea.KeyUp, tea.KeyCtrlP:
		if s.pane == paneExplorer {
			m.moveFilterCursor(-1)
		}
	case tea.KeyDown, tea.KeyCtrlN:
		if s.pane == paneExplorer {
			m.moveFilterCursor(1)
		}
	}
	if changed && s.pane == paneExplorer {
		m.setFilter(s.input)
	}
	return nil
}

// --- Explore ---

// setFilter filters Explore to files whose path contains f.
func (m *reviewModel) setFilter(f string) {
	if f == m.expFilter {
		return
	}
	m.expFilter = f
	m.buildExplorer()
	if f == "" {
		m.syncExplorer()
		return
	}
	m.expCursor = 0
	m.moveFilterCursor(1)
}

// moveFilterCursor moves to the next / previous file row.
func (m *reviewModel) moveFilterCursor(d int) {
	for i := m.expCursor + d; i >= 0 && i < len(m.erows); i += d {
		if m.erows[i].kind == eFile {
			m.expCursor = i
			return
		}
	}
}

// filterKeeps reports whether a tree node shows under the Explore filter.
func (m *reviewModel) filterKeeps(p pattern, nd *treeNode) bool {
	if !nd.isDir {
		return p.in(m.files[nd.file].Path())
	}
	for _, c := range nd.children {
		if m.filterKeeps(p, c) {
			return true
		}
	}
	return false
}

// filterCount is how many files the Explore filter shows.
func (m *reviewModel) filterCount() int {
	n := 0
	for _, r := range m.erows {
		if r.kind == eFile {
			n++
		}
	}
	return n
}
