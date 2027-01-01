package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

type rowKey struct {
	i               int
	cur, focus, vis bool
}

type rowKind int

const (
	rSection rowKind = iota
	rFile
	rHunk
	rLine
	rPair
	rComment
	rNote
	rBlank
	rGap // ⋯ hidden lines below a hunk: e shows more
)

// srow is one rendered row of the stream. Only indexes are stored; the row
// is drawn when it scrolls into view.
type srow struct {
	kind  rowKind
	sec   int
	file  int
	hunk  int
	idx   int // line index (unified) or pair index (split)
	cid   string
	cline int
	text  string
	wrap  int // 0: a line's first row; 1, 2 …: the rest of a wrapped line
	// The line numbers on a code row (0: none on that side), and whether
	// it was built in "since watched": they let the cursor find its line
	// again after the rows change.
	oldNo, newNo int
	since        bool
}

// hunksFor returns the file's hunks with any expanded context applied.
func (m *reviewModel) hunksFor(fi int) []diff.Hunk {
	k, sd := m.since(fi)
	view := m.viewKey(fi, k)
	if e, ok := m.hunkCache[fi]; ok && e.view == view {
		return e.hunks
	}
	// The view changed (or nothing's cached): its pairs are stale too.
	for key := range m.pairCache {
		if key[0] == fi {
			delete(m.pairCache, key)
		}
	}
	f := m.files[fi]
	hunks := f.Hunks
	switch k {
	case sinceReady:
		m.hunkCache[fi] = hunkEntry{view, sd.file.Hunks} // no expanded context here
		return sd.file.Hunks
	case sinceSame, sinceLoading:
		m.hunkCache[fi] = hunkEntry{view, nil}
		return nil
	}
	exp := m.expand[f.Path()]
	if len(exp) > 0 {
		if lines, ok := m.contentFor(f); ok {
			hunks = applyExpansion(f.Hunks, exp, lines)
		}
	}
	m.hunkCache[fi] = hunkEntry{view, hunks}
	return hunks
}

// hunkEntry is a file's hunks as last shown, and the view they're for.
type hunkEntry struct {
	view  string
	hunks []diff.Hunk
}

// viewKey names what a file's hunks depend on: the full diff, or "since
// watched" from which watch point to which head (and how far it's loaded).
func (m *reviewModel) viewKey(fi int, k sinceKind) string {
	if k == sinceOff || k == sinceFailed {
		return "full"
	}
	from, to, _ := m.lens(fi)
	return fmt.Sprintf("since %s %s %d", from, to, k)
}

// grow is how many hidden lines are shown above and below a hunk.
type grow struct{ up, down int }

// applyExpansion adds context lines (marked as extra) above and below hunks.
// exp maps hunk index to how far each side is shown; the amounts never
// overlap (expandHunk only asks for what's still hidden).
func applyExpansion(hunks []diff.Hunk, exp map[int]grow, content []string) []diff.Hunk {
	out := make([]diff.Hunk, len(hunks))
	for i, h := range hunks {
		g := exp[i]
		nh := h
		nh.Lines = append([]diff.Line(nil), h.Lines...)
		if g.up > 0 {
			offset := h.NewStart - h.OldStart
			// Above: stop at what the previous hunk shows below it.
			lo := 1
			if i > 0 {
				p := hunks[i-1]
				lo = p.NewStart + p.NewCount + exp[i-1].down
			}
			var above []diff.Line
			for ln := max(h.NewStart-g.up, lo); ln < h.NewStart; ln++ {
				if ln >= 1 && ln-1 < len(content) {
					above = append(above, diff.Line{Kind: diff.Context, Text: content[ln-1], NewNo: ln, OldNo: ln - offset, Extra: true})
				}
			}
			nh.Lines = append(above, nh.Lines...)
		}
		if g.down > 0 {
			// Below: stop at what the next hunk shows above it.
			hi := len(content)
			if i+1 < len(hunks) {
				hi = hunks[i+1].NewStart - 1 - exp[i+1].up
			}
			end := min(h.NewStart+h.NewCount-1+g.down, hi)
			endOffset := (h.NewStart + h.NewCount) - (h.OldStart + h.OldCount)
			for ln := h.NewStart + h.NewCount; ln <= end; ln++ {
				if ln >= 1 && ln-1 < len(content) {
					nh.Lines = append(nh.Lines, diff.Line{Kind: diff.Context, Text: content[ln-1], NewNo: ln, OldNo: ln - endOffset, Extra: true})
				}
			}
		}
		out[i] = nh
	}
	return out
}

func (m *reviewModel) pairsFor(fi, hi int) []diff.Pair {
	key := [2]int{fi, hi}
	if p, ok := m.pairCache[key]; ok {
		return p
	}
	hunks := m.hunksFor(fi)
	p := diff.SideBySide(&hunks[hi])
	m.pairCache[key] = p
	return p
}

// split reports whether the side-by-side layout is active.
func (m *reviewModel) split() bool {
	switch m.sess.Layout {
	case "split":
		return true
	case "unified":
		return false
	}
	return m.streamW() >= 130
}

// folded reports whether a file shows only its header.
func (m *reviewModel) folded(fi int) bool {
	p := m.files[fi].Path()
	if v, ok := m.sess.Folded[p]; ok {
		return v
	}
	switch m.sectionOf(fi) {
	case secWatch:
		// Changed since watched, or in the chosen commits: open.
		return m.cfg.FoldReviewed && !m.sess.Updated[p] && !m.inRangeView()
	case secReviewed:
		return m.cfg.FoldReviewed
	case secHidden:
		return true
	}
	return false
}

func commentKey(path, side string, line int) string {
	return fmt.Sprintf("%s|%s|%d", path, side, line)
}

// buildRows rebuilds the stream rows.
func (m *reviewModel) buildRows() {
	anchor := m.takeAnchor()
	split := m.split()
	cw := m.streamW() - 2
	// Index comments by location.
	byLoc := map[string][]*session.Comment{}
	all := append(append([]*session.Comment(nil), m.sess.Comments...), m.remote...)
	for _, c := range all {
		if c.Active() && m.closed(c) == "" { // resolved and outdated ones are in Staged Comments only
			k := commentKey(c.Path, c.Side, c.Line)
			byLoc[k] = append(byLoc[k], c)
		}
	}
	var rows []srow
	for s := 0; s < numSections; s++ {
		idx := m.data.sections[s]
		if s == secToReview || len(idx) > 0 || (s == secReviewed && m.data.stats.reviewed.files > 0) {
			if s != secToReview || len(m.data.sections[secWatch]) > 0 || len(m.data.sections[secReviewed]) > 0 || len(m.data.sections[secHidden]) > 0 {
				rows = append(rows, srow{kind: rSection, sec: s, file: -1})
			}
		}
		if !m.sectionVisible(s) {
			continue
		}
		if s == secToReview && len(idx) == 0 {
			msg := "Nothing left to review in this scope."
			if m.data.stats.all.files == 0 {
				msg = "No files in this scope."
			}
			rows = append(rows, srow{kind: rNote, sec: s, file: -1, text: msg}, srow{kind: rBlank, file: -1})
		}
		for _, fi := range idx {
			f := m.files[fi]
			rows = append(rows, srow{kind: rFile, sec: s, file: fi})
			if m.folded(fi) {
				continue
			}
			placed := map[string]bool{}
			addComments := func(path, side string, line int) {
				for _, c := range byLoc[commentKey(path, side, line)] {
					if placed[c.ID] {
						continue
					}
					placed[c.ID] = true
					for k := range m.commentBoxLines(c, cw) {
						rows = append(rows, srow{kind: rComment, sec: s, file: fi, cid: c.ID, cline: k})
					}
				}
			}
			start := len(rows)
			sk, _ := m.since(fi)
			since := sk == sinceReady // left-side numbers are the watched version's
			if note := m.sinceNote(fi); note != "" {
				rows = append(rows, srow{kind: rNote, sec: s, file: fi, text: note})
			} else if k, _ := m.since(fi); k == sinceReady {
				// the since-watched hunks follow
			} else if f.Binary {
				rows = append(rows, srow{kind: rNote, sec: s, file: fi, text: "Binary file not shown."})
			} else if len(f.Hunks) == 0 {
				msg := "No content changes."
				if f.Status == diff.Renamed {
					msg = "Renamed without changes: " + f.OldPath + " → " + f.NewPath
				}
				rows = append(rows, srow{kind: rNote, sec: s, file: fi, text: msg})
			}
			hunks := m.hunksFor(fi)
			gaps := m.gaps(fi) && len(hunks) == len(f.Hunks)
			for hi := range hunks {
				if hi > 0 && gaps && m.hiddenAbove(fi, hi) > 0 {
					rows = append(rows, srow{kind: rGap, sec: s, file: fi, hunk: hi - 1})
				}
				rows = append(rows, srow{kind: rHunk, sec: s, file: fi, hunk: hi})
				if split {
					for pi, p := range m.pairsFor(fi, hi) {
						r := srow{kind: rPair, sec: s, file: fi, hunk: hi, idx: pi, since: since}
						if p.Left != nil {
							r.oldNo = p.Left.OldNo
						}
						if p.Right != nil {
							r.newNo = p.Right.NewNo
						}
						rows = append(rows, r)
						for k := 1; k < m.wrapRows(r, cw); k++ {
							r.wrap = k
							rows = append(rows, r)
						}
						if p.Left != nil && p.Left.Kind == diff.Del && !since {
							addComments(f.Path(), "LEFT", p.Left.OldNo)
						}
						if p.Right != nil {
							addComments(f.Path(), "RIGHT", p.Right.NewNo)
						}
					}
				} else {
					for li, l := range hunks[hi].Lines {
						r := srow{kind: rLine, sec: s, file: fi, hunk: hi, idx: li, since: since}
						if l.Kind != diff.Add {
							r.oldNo = l.OldNo
						}
						if l.Kind != diff.Del {
							r.newNo = l.NewNo
						}
						rows = append(rows, r)
						for k := 1; k < m.wrapRows(r, cw); k++ {
							r.wrap = k
							rows = append(rows, r)
						}
						if l.Kind == diff.Del {
							if !since { // removed lines here are the watched version, not the base's
								addComments(f.Path(), "LEFT", l.OldNo)
							}
						} else {
							addComments(f.Path(), "RIGHT", l.NewNo)
						}
					}
				}
			}
			if gaps && len(hunks) > 0 && m.hiddenBelow(fi, len(hunks)-1) != 0 {
				rows = append(rows, srow{kind: rGap, sec: s, file: fi, hunk: len(hunks) - 1})
			}
			// Comments whose line is not in the diff go right under the header.
			var unplaced []srow
			for _, c := range all {
				if c.Active() && m.closed(c) == "" && c.Path == f.Path() && !placed[c.ID] {
					for k := range m.commentBoxLines(c, cw) {
						unplaced = append(unplaced, srow{kind: rComment, sec: s, file: fi, cid: c.ID, cline: k})
					}
				}
			}
			if len(unplaced) > 0 {
				rest := append([]srow(nil), rows[start:]...)
				rows = append(append(rows[:start], unplaced...), rest...)
			}
			rows = append(rows, srow{kind: rBlank, sec: s, file: fi})
		}
	}
	m.rows = rows
	m.rowsWidth = cw
	m.rowCache = nil
	m.search.stale = true
	m.rowFiles = m.files
	// Keep the cursor on what it was on, at the same place on screen.
	m.placeAnchor(anchor)
	if !m.placed && m.rowsWidth > 0 {
		// First layout: land on the first file rather than a section header.
		for i, r := range m.rows {
			if r.kind == rFile {
				m.cursor = i
				break
			}
		}
		m.placed = true
	}
	m.cursor = clamp(m.cursor, 0, len(m.rows)-1)
	m.keepInView()
}

// keepInView scrolls only as much as needed to keep the cursor on screen
// (unlike ensureVisible, no margin of lines around it): after the rows
// change, what's on screen stays where it is.
func (m *reviewModel) keepInView() {
	h := m.streamH()
	if h <= 0 {
		return
	}
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+h {
		m.top = m.cursor - h + 1
	}
	m.top = clamp(m.top, 0, max(len(m.rows)-h, 0))
	if m.cursor == m.top && m.pinnedFile() >= 0 {
		m.top-- // the pinned header covers the top row
	}
}

func (m *reviewModel) rowOfFile(fi int) int {
	for i, r := range m.rows {
		if r.kind == rFile && r.file == fi {
			return i
		}
	}
	return -1
}

// cursorFile returns the file index under the stream cursor, or -1.
func (m *reviewModel) cursorFile() int {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return -1
	}
	return m.rows[m.cursor].file
}

func (m *reviewModel) streamH() int { return m.bodyH() - 2 }

func (m *reviewModel) ensureVisible() {
	h := m.streamH()
	if h <= 0 {
		return
	}
	off := 3
	if h < 10 {
		off = 0
	}
	if m.cursor < m.top+off {
		m.top = m.cursor - off
	}
	if m.cursor >= m.top+h-off {
		m.top = m.cursor - h + off + 1
	}
	m.top = clamp(m.top, 0, max(len(m.rows)-h, 0))
	// The pinned file header covers the top row: keep the cursor below it.
	if m.cursor == m.top && m.pinnedFile() >= 0 {
		m.top--
	}
}

// lineAt returns the diff line(s) under a row.
func (m *reviewModel) lineAt(r srow) (left, right *diff.Line) {
	hunks := m.hunksFor(r.file)
	if r.hunk >= len(hunks) {
		return nil, nil
	}
	switch r.kind {
	case rLine:
		if r.idx >= len(hunks[r.hunk].Lines) {
			return nil, nil
		}
		l := &hunks[r.hunk].Lines[r.idx]
		switch l.Kind {
		case diff.Del:
			return l, nil
		case diff.Add:
			return nil, l
		}
		return l, l
	case rPair:
		ps := m.pairsFor(r.file, r.hunk)
		if r.idx >= len(ps) {
			return nil, nil
		}
		return ps[r.idx].Left, ps[r.idx].Right
	}
	return nil, nil
}

// target returns the comment location for a row: side and line number.
func (m *reviewModel) target(r srow) (side string, line int, ok bool) {
	left, right := m.lineAt(r)
	if right != nil && !right.Extra {
		return "RIGHT", right.NewNo, true
	}
	if left != nil && !left.Extra && left.Kind == diff.Del {
		return "LEFT", left.OldNo, true
	}
	if left != nil && !left.Extra {
		return "RIGHT", left.NewNo, true
	}
	return "", 0, false
}

// --- rendering ---

// numW is the width of a file's line numbers, for the hunks shown.
func (m *reviewModel) numW(fi int) int {
	w := numW(m.files[fi].Hunks)
	if hs := m.hunksFor(fi); len(hs) > 0 {
		w = max(w, numW(hs))
	}
	return w
}

func numW(hunks []diff.Hunk) int {
	maxN := 0
	for _, h := range hunks {
		if v := h.OldStart + h.OldCount + 50; v > maxN {
			maxN = v
		}
		if v := h.NewStart + h.NewCount + 50; v > maxN {
			maxN = v
		}
	}
	w := len(fmt.Sprint(maxN))
	if w < 3 {
		w = 3
	}
	return w
}

func lnum(n, w int) string {
	if n <= 0 {
		return strings.Repeat(" ", w)
	}
	s := fmt.Sprint(n)
	if len(s) > w {
		return s[len(s)-w:]
	}
	return strings.Repeat(" ", w-len(s)) + s
}

func (m *reviewModel) inVisual(i int) bool {
	if m.visual < 0 {
		return false
	}
	a, b := m.visual, m.cursor
	if a > b {
		a, b = b, a
	}
	return i >= a && i <= b
}

// renderStream returns the visible stream lines (inner width w, height h).
func (m *reviewModel) renderStream(w, h int) []string {
	if m.rowsWidth != w {
		m.buildRows()
	}
	out := make([]string, 0, h)
	if m.rowCache == nil || m.rowCacheW != w {
		m.rowCache = map[rowKey]string{}
		m.rowCacheW = w
	}
	for i := m.top; i < len(m.rows) && len(out) < h; i++ {
		// Rows only change when they are rebuilt or the cursor/selection
		// moves over them, so cache the rendered string.
		k := rowKey{i: i, cur: m.onCursorLine(i), focus: m.focus == paneStream, vis: m.inVisual(i)}
		line, ok := m.rowCache[k]
		if !ok {
			line = m.renderRow(i, w)
			if len(m.rowCache) > 4000 {
				m.rowCache = map[rowKey]string{}
			}
			m.rowCache[k] = line
		}
		out = append(out, line)
	}
	for len(out) < h {
		out = append(out, "")
	}
	// Scrolled into the middle of a file: keep its header pinned on top,
	// so you always know which file you're in.
	if fi := m.pinnedFile(); fi >= 0 && len(out) > 0 {
		out[0] = " " + m.renderFileHeader(fi, w-1, false)
	}
	return out
}

// pinnedFile is the file whose header is pinned at the top of the Diff:
// the file the top row belongs to, when its own header has scrolled off.
// -1 when the top row is a header (or between files).
func (m *reviewModel) pinnedFile() int {
	if m.top <= 0 || m.top >= len(m.rows) {
		return -1
	}
	r := m.rows[m.top]
	if r.kind == rFile || r.kind == rSection || r.kind == rBlank || r.file < 0 {
		return -1
	}
	return r.file
}

func (m *reviewModel) renderRow(i, w int) string {
	r := m.rows[i]
	curAny := m.onCursorLine(i)
	cur := curAny && m.focus == paneStream
	marker := " "
	if m.inVisual(i) {
		marker = sAccent2.Render("┃")
	} else if cur {
		marker = sAccent.Render("▌")
	} else if curAny {
		marker = sFaint.Render("▌")
	}
	switch r.kind {
	case rSection:
		return marker + m.renderSection(r.sec, w-1)
	case rFile:
		return marker + m.renderFileHeader(r.file, w-1, cur)
	case rHunk:
		h := m.hunksFor(r.file)[r.hunk]
		t := fmt.Sprintf("@@ -%d,%d +%d,%d @@ %s", h.OldStart, h.OldCount, h.NewStart, h.NewCount, h.Header)
		st := sCyan.Faint(true)
		if cur {
			st = st.Background(cCursorBg)
		}
		return marker + st.Render(fit(t, w-1))
	case rLine:
		return marker + m.renderUnified(r, w-1, curAny)
	case rPair:
		return marker + m.renderPair(r, w-1, curAny)
	case rComment:
		c := m.comment(r.cid)
		if c == nil {
			return ""
		}
		lines := m.commentBoxLines(c, w)
		if r.cline < len(lines) {
			return marker + lines[r.cline]
		}
		return ""
	case rNote:
		return marker + sDim.Italic(true).Render(fit("  "+r.text, w-1))
	case rGap:
		st := sCyan.Faint(true)
		if cur {
			st = st.Background(cCursorBg)
		}
		return marker + st.Render(fit("  "+m.gapText(r), w-1))
	}
	return ""
}

func (m *reviewModel) renderSection(sec int, w int) string {
	var st stat
	switch sec {
	case secToReview:
		st = m.data.stats.toReview
	case secWatch:
		st = m.data.stats.watch
	case secReviewed:
		st = m.data.stats.reviewed
	case secHidden:
		st = stat{files: len(m.data.sections[secHidden])}
		for _, fi := range m.data.sections[secHidden] {
			a, d := m.fileNums(m.files[fi])
			st.add += a
			st.del += d
		}
	}
	label := fmt.Sprintf(" %s (%d) ", sectionNames[sec], st.files)
	line := sSection.Render("━━"+label) + sGreen.Render("+"+num(st.add)) + " " + sRed.Render("−"+num(st.del)) + " "
	if !m.sectionVisible(sec) {
		switch sec {
		case secReviewed:
			line += sDim.Render("hidden · enter to show ")
		case secHidden:
			line += sDim.Render("hidden · " + m.keys.key(aFilters) + " to manage ")
		}
	}
	rest := w - width(line)
	if rest > 0 {
		line += sSection.Faint(true).Render(strings.Repeat("━", rest))
	}
	return fit(line, w)
}

func statusMark(s diff.Status) string {
	switch s {
	case diff.Added:
		return sGreen.Render("A")
	case diff.Deleted:
		return sRed.Render("D")
	case diff.Renamed:
		return sCyan.Render("R")
	}
	return sYellow.Render("M")
}

func (m *reviewModel) renderFileHeader(fi, w int, cur bool) string {
	f := m.files[fi]
	bg := cHeaderBg
	if cur {
		bg = cCursorBg
	}
	base := lipgloss.NewStyle().Background(bg)
	fold := "▾"
	if m.folded(fi) {
		fold = "▸"
	}
	name := f.Path()
	if f.Status == diff.Renamed {
		name = f.OldPath + " → " + f.NewPath
	}
	state := m.sess.State(f.Path())
	compact := w < 90
	label := func(full, short string) string {
		if compact {
			return short
		}
		return full
	}
	var tags []string
	switch state {
	case session.Reviewed:
		tags = append(tags, sGreen.Background(bg).Render(label("✓ reviewed", "✓")))
	case session.Watch:
		tags = append(tags, sYellow.Background(bg).Render(label("◉ watch", "◉")))
	default:
		tags = append(tags, sDim.Background(bg).Render(label("○ unreviewed", "○")))
	}
	if m.sess.Updated[f.Path()] {
		tags = append(tags, sYellow.Background(bg).Render(label("↻ updated", "↻")))
	}
	if t := m.watchTag(fi, compact); t != "" {
		tags = append(tags, sDim.Background(bg).Render(t))
	}
	if n, st := m.commentMark(f.Path()); n > 0 {
		tags = append(tags, st.Background(bg).Render(fmt.Sprintf("✎ %d", n)))
	}
	if r, ok := m.data.hidden[fi]; ok {
		tags = append(tags, sDim.Background(bg).Render(label("filtered: "+r, "⊘")))
	}
	right := strings.Join(tags, base.Render("  ")) + base.Render(" ")
	adds, dels := f.Additions, f.Deletions
	switch k, sd := m.since(fi); k {
	case sinceReady: // what changed since watched
		adds, dels = sd.file.Additions, sd.file.Deletions
	case sinceSame, sinceLoading:
		adds, dels = 0, 0
	}
	counts := sGreen.Background(bg).Render(fmt.Sprintf("+%d", adds)) + base.Render(" ") + sRed.Background(bg).Render(fmt.Sprintf("−%d", dels))
	left := base.Render(" "+fold+" ") + lipgloss.NewStyle().Background(bg).Render(statusMark(f.Status)) + base.Render(" ")
	avail := w - width(left) - width(counts) - width(right) - 3
	nameS := sBold.Background(bg).Render(truncLeft(name, max(avail, 8)))
	line := left + nameS + base.Render("  ") + counts
	gap := w - width(line) - width(right)
	if gap < 1 {
		return fit(line, w)
	}
	return line + base.Render(strings.Repeat(" ", gap)) + right
}

func lineBg(kind diff.LineKind, cur bool) lipgloss.Color {
	switch kind {
	case diff.Add:
		if cur {
			return cAddBgHi
		}
		return cAddBg
	case diff.Del:
		if cur {
			return cDelBgHi
		}
		return cDelBg
	}
	if cur {
		return cCursorBg
	}
	return ""
}

func (m *reviewModel) renderUnified(r srow, w int, cur bool) string {
	f := m.files[r.file]
	hunks := m.hunksFor(r.file)
	l := hunks[r.hunk].Lines[r.idx]
	nw := m.numW(r.file)
	bg := lineBg(l.Kind, cur)
	gs := sFaint
	if bg != "" {
		gs = gs.Background(bg)
	}
	sign := " "
	signSt := sDim
	switch l.Kind {
	case diff.Add:
		sign, signSt = "+", sGreen
	case diff.Del:
		sign, signSt = "-", sRed
	}
	if bg != "" {
		signSt = signSt.Background(bg)
	}
	gutter := gs.Render(lnum(l.OldNo, nw)+" "+lnum(l.NewNo, nw)+" ") + signSt.Render(sign+" ")
	if r.wrap > 0 { // the rest of a wrapped line: no numbers, same colours
		gutter = gs.Render(strings.Repeat(" ", width(gutter)))
	}
	return gutter + m.codePart(f.Path(), l, w-width(gutter), bg, cur, r.wrap)
}

func (m *reviewModel) renderPair(r srow, w int, cur bool) string {
	f := m.files[r.file]
	ps := m.pairsFor(r.file, r.hunk)
	p := ps[r.idx]
	nw := m.numW(r.file)
	half := (w - 1) / 2
	rightW := w - 1 - half
	side := func(l *diff.Line, isLeft bool, hw int) string {
		if l == nil && r.wrap > 0 {
			st := lipgloss.NewStyle()
			if cur {
				st = st.Background(cCursorBg)
			}
			return st.Render(strings.Repeat(" ", hw))
		}
		if l == nil {
			st := lipgloss.NewStyle().Foreground(cFaint)
			if cur {
				st = st.Background(cCursorBg)
			}
			return st.Render(fit(strings.Repeat(" ", nw+1)+"╱", hw))
		}
		kind := l.Kind
		if kind == diff.Context {
			kind = diff.Context
		}
		bg := lineBg(kind, cur)
		gs := sFaint
		if bg != "" {
			gs = gs.Background(bg)
		}
		n := l.NewNo
		if isLeft {
			n = l.OldNo
		}
		sign := " "
		signSt := sDim
		if l.Kind == diff.Add {
			sign, signSt = "+", sGreen
		} else if l.Kind == diff.Del {
			sign, signSt = "-", sRed
		}
		if bg != "" {
			signSt = signSt.Background(bg)
		}
		g := gs.Render(lnum(n, nw)) + signSt.Render(sign)
		if r.wrap > 0 {
			g = gs.Render(strings.Repeat(" ", width(g)))
		}
		cw := hw - width(g)
		if r.wrap >= m.lineRows(l, cw) {
			// This side's line is shorter: an empty row in its colours.
			st := lipgloss.NewStyle()
			if bg != "" {
				st = st.Background(bg)
			}
			return g + st.Render(strings.Repeat(" ", max(cw, 0)))
		}
		return g + m.codePart(f.Path(), *l, cw, bg, cur, r.wrap)
	}
	return side(p.Left, true, half) + sFaint.Render("│") + side(p.Right, false, rightW)
}

// codePart draws row k of a diff line's code in width cw: the whole line
// cut at the edge, or, when wrapping, the k-th piece of it.
func (m *reviewModel) codePart(path string, l diff.Line, cw int, bg lipgloss.Color, cur bool, k int) string {
	if cw <= 0 {
		return ""
	}
	full := func(w int) string {
		if l.Extra {
			st := sDim
			if cur {
				st = st.Background(cCursorBg)
			}
			return st.Render(fit(expandTabs(l.Text), w))
		}
		return m.hl.render(path, l.Text, w, bg, false)
	}
	if m.search.query != "" {
		if rs := newPattern(m.search.query).ranges(l.Text); len(rs) > 0 {
			c := m.curHit()
			isCur := c != nil && c.Kind == l.Kind && c.OldNo == l.OldNo && c.NewNo == l.NewNo && c.Text == l.Text
			full = func(w int) string { return m.hl.renderMarked(path, l, w, bg, rs, isCur) }
		}
	}
	lw := runewidth.StringWidth(expandTabs(l.Text))
	if !m.cfg.WrapLines || lw <= cw {
		return full(cw)
	}
	piece := ansi.Cut(full(lw), k*cw, (k+1)*cw)
	if pw := ansi.StringWidth(piece); pw < cw {
		st := lipgloss.NewStyle()
		if l.Extra && cur {
			st = st.Background(cCursorBg)
		} else if bg != "" {
			st = st.Background(bg)
		}
		piece += st.Render(strings.Repeat(" ", cw-pw))
	}
	return piece
}

// lineRows is how many rows a line's code takes at width cw.
func (m *reviewModel) lineRows(l *diff.Line, cw int) int {
	if l == nil || !m.cfg.WrapLines || cw <= 0 {
		return 1
	}
	lw := runewidth.StringWidth(expandTabs(l.Text))
	return max((lw+cw-1)/cw, 1)
}

// wrapRows is how many rows a diff row needs in a stream of width w.
func (m *reviewModel) wrapRows(r srow, w int) int {
	if !m.cfg.WrapLines {
		return 1
	}
	nw := m.numW(r.file)
	left, right := m.lineAt(r)
	if r.kind == rLine {
		l := left
		if l == nil {
			l = right
		}
		return m.lineRows(l, w-1-(2*nw+4))
	}
	half := (w - 2) / 2
	rightW := w - 2 - half
	return max(m.lineRows(left, half-(nw+1)), m.lineRows(right, rightW-(nw+1)))
}

// onCursorLine reports whether row i belongs to the line under the cursor
// (a wrapped line is several rows).
func (m *reviewModel) onCursorLine(i int) bool {
	head := func(j int) int {
		for j > 0 && j < len(m.rows) && m.rows[j].wrap > 0 {
			j--
		}
		return j
	}
	if i == m.cursor {
		return true
	}
	if i < 0 || i >= len(m.rows) || m.cursor >= len(m.rows) {
		return false
	}
	return (m.rows[i].wrap > 0 || m.rows[m.cursor].wrap > 0) && head(i) == head(m.cursor)
}

// commentBoxLines renders an inline comment box. The result is cached per
// comment and width.
func (m *reviewModel) commentBoxLines(c *session.Comment, w int) []string {
	t := m.threadOf[c.ID]
	key := fmt.Sprintf("%s|%d|%d|%s|%s|%s|%t", c.ID, w, len(c.Body), c.Status, c.Proposed, c.Error, c.Rewriting)
	if t != nil {
		key += fmt.Sprintf("|%t|%t|%d", t.Resolved, t.Outdated, len(t.Comments))
	}
	if l, ok := m.boxCache[key]; ok {
		return l
	}
	indent := 4
	bw := w - indent - 1
	if bw < 20 {
		bw = 20
	}
	pad := strings.Repeat(" ", indent)
	who := c.Status
	if c.Status == cRemote {
		who = c.Source
	}
	// A resolved thread folds to one line; Enter opens it in Staged Comments.
	if t != nil && t.Resolved {
		head := sGreen.Render("─ ✓ resolved") + sDim.Render(" · "+who+fmt.Sprintf(" · L%d", c.Line))
		if s := threadSummary(t); s != "" {
			head += sDim.Render(" · " + s)
		}
		head += sFaint.Render(" · " + plainPreview(c.Body))
		lines := []string{pad + trunc(head, bw)}
		m.boxCache[key] = lines
		return lines
	}
	bc := commentStatusStyle(c.Status)
	head := fmt.Sprintf("─ ✎ %s", c.Status)
	if c.Status == cRemote {
		head = "─ " + c.Source + " · on GitHub"
	}
	if c.Severity != "" {
		head += " · " + c.Severity
	}
	if c.Status != cRemote {
		head += " · " + c.Source
	}
	if c.StartLine > 0 {
		head += fmt.Sprintf(" · L%d–%d", c.StartLine, c.Line)
	} else {
		head += fmt.Sprintf(" · L%d", c.Line)
	}
	if c.Side == "LEFT" {
		head += " (old)"
	}
	if c.Rewriting {
		head += " · rewriting…"
	}
	if c.Proposed != "" {
		head += " · rewrite ready"
	}
	if t != nil {
		if s := threadSummary(t); s != "" {
			head += " · " + s
		}
	}
	lines := []string{pad + bc.Render("╭"+trunc(head+" ", bw-1)+strings.Repeat("─", max(bw-1-width(head)-1, 0)))}
	// Rendered as markdown, like on GitHub (glamour adds a 2-space margin).
	body := m.md.render(c.Body, bw-1)
	const maxBody = 10
	if len(body) > maxBody {
		body = append(body[:maxBody], sDim.Render("  … ("+m.keys.key(aComments)+" to read it all)"))
	}
	for _, l := range body {
		lines = append(lines, pad+bc.Render("│")+trunc(l, bw-1))
	}
	if c.Error != "" {
		lines = append(lines, pad+bc.Render("│ ")+sErr.Render(trunc("⚠ "+c.Error, bw-3)))
	}
	// A rewrite waiting for you, under the current text: y takes it, n drops it.
	if c.Proposed != "" {
		lines = append(lines, pad+bc.Render("│"), pad+bc.Render("│ ")+sAccent2.Bold(true).Render(trunc("↻ PROPOSED REWRITE", bw-3))+
			sDim.Render(" · ")+sKey.Render(m.keys.key(aApprove))+sDim.Render(" accept · ")+sKey.Render(m.keys.key(aReject))+sDim.Render(" reject"))
		prop := m.md.render(c.Proposed, bw-1)
		if len(prop) > maxBody {
			prop = append(prop[:maxBody], sDim.Render("  … ("+m.keys.key(aComments)+" to read it all)"))
		}
		for _, l := range prop {
			lines = append(lines, pad+bc.Render("│")+trunc(l, bw-1))
		}
	}
	if t != nil {
		if r := latestReply(t); r != "" {
			lines = append(lines, pad+bc.Render("│ ")+sDim.Render(trunc(r, bw-3)))
		}
	}
	lines = append(lines, pad+bc.Render("╰"+strings.Repeat("─", max(bw-1, 0))))
	if len(m.boxCache) > 5000 {
		m.boxCache = map[string][]string{}
	}
	m.boxCache[key] = lines
	return lines
}
