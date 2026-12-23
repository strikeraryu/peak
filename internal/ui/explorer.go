package ui

import (
	"fmt"
	"strings"

	"github.com/strikeraryu/peak/internal/session"
)

type expKind int

const (
	eSection expKind = iota
	eDir
	eFile
	eNote
)

type erow struct {
	kind  expKind
	sec   int
	node  *treeNode
	depth int
	text  string
}

func collapseKey(sec int, p string) string { return sectionKeys[sec] + ":" + p }

// sectionKeys name sections in saved fold keys, so adding a section never
// shifts folds saved by an older peak.
var sectionKeys = []string{"review", "watch", "reviewed", "hidden"}

// oldFoldKey turns a fold key saved before sections had names ("1:path",
// when 1 was REVIEWED) into its named form.
func oldFoldKey(k string) string {
	old := map[string]int{"0": secToReview, "1": secReviewed, "2": secHidden}
	if i := strings.IndexByte(k, ':'); i > 0 {
		if sec, ok := old[k[:i]]; ok {
			return collapseKey(sec, k[i+1:])
		}
	}
	return k
}

// buildExplorer rebuilds the explorer rows.
func (m *reviewModel) buildExplorer() {
	var keep string
	if m.expCursor >= 0 && m.expCursor < len(m.erows) {
		r := m.erows[m.expCursor]
		if r.node != nil {
			keep = collapseKey(r.sec, r.node.path)
		} else {
			keep = fmt.Sprintf("sec:%d", r.sec)
		}
	}
	var rows []erow
	for s := 0; s < numSections; s++ {
		t := m.data.trees[s]
		n := len(m.data.sections[s])
		if s == secHidden && n == 0 {
			continue
		}
		if s == secReviewed && n == 0 && len(m.data.sections[secToReview]) == 0 {
			continue
		}
		if s == secWatch && n == 0 {
			continue
		}
		rows = append(rows, erow{kind: eSection, sec: s})
		if !m.sectionVisible(s) {
			continue
		}
		if n == 0 {
			if s == secToReview {
				rows = append(rows, erow{kind: eNote, sec: s, text: "all done ✓"})
			}
			continue
		}
		var walk func(nd *treeNode, depth int)
		walk = func(nd *treeNode, depth int) {
			for _, c := range nd.children {
				if c.isDir {
					rows = append(rows, erow{kind: eDir, sec: s, node: c, depth: depth})
					if !m.collapsed[collapseKey(s, c.path)] {
						walk(c, depth+1)
					}
				} else {
					rows = append(rows, erow{kind: eFile, sec: s, node: c, depth: depth})
				}
			}
		}
		walk(t, 0)
	}
	m.erows = rows
	m.expCursor = clamp(m.expCursor, 0, len(rows)-1)
	if keep != "" {
		for i, r := range rows {
			k := fmt.Sprintf("sec:%d", r.sec)
			if r.node != nil {
				k = collapseKey(r.sec, r.node.path)
			}
			if k == keep {
				m.expCursor = i
				break
			}
		}
	}
}

// syncExplorer moves the explorer cursor to the file shown in the stream.
func (m *reviewModel) syncExplorer() {
	fi := m.cursorFile()
	if fi < 0 {
		return
	}
	for i, r := range m.erows {
		if r.kind == eFile && r.node.file == fi {
			m.expCursor = i
			return
		}
	}
	// The file is inside a collapsed folder: point at the folder.
	p := m.files[fi].Path()
	best := -1
	for i, r := range m.erows {
		if r.kind == eDir && strings.HasPrefix(p, r.node.path+"/") && r.sec == m.sectionOf(fi) {
			best = i
		}
	}
	if best >= 0 {
		m.expCursor = best
	}
}

func (m *reviewModel) renderExplorer(w, h int) []string {
	lines := make([]string, 0, h)
	// Filter line.
	hidden := len(m.data.sections[secHidden])
	var fl string
	if hidden > 0 {
		var names []string
		for r := range m.data.stats.hiddenBy {
			names = append(names, r)
		}
		sortStrings(names)
		fl = sDim.Render(fmt.Sprintf("⊘ %d hidden: %s", hidden, strings.Join(names, ", ")))
	} else {
		fl = sDim.Render("⊘ no files hidden")
	}
	lines = append(lines, fit(fl, w), sFaint.Render(strings.Repeat("─", w)))
	listH := h - len(lines)
	if listH < 1 {
		return lines[:h]
	}
	// Scroll to keep the cursor visible.
	if m.expCursor < m.expTop {
		m.expTop = m.expCursor
	}
	if m.expCursor >= m.expTop+listH {
		m.expTop = m.expCursor - listH + 1
	}
	m.expTop = clamp(m.expTop, 0, max(len(m.erows)-listH, 0))
	curFile := m.cursorFile()
	for i := m.expTop; i < len(m.erows) && len(lines) < h; i++ {
		lines = append(lines, m.renderERow(i, w, curFile))
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

func (m *reviewModel) renderERow(i, w, curFile int) string {
	r := m.erows[i]
	cur := i == m.expCursor
	focused := m.focus == paneExplorer
	prefix := " "
	if cur && focused {
		prefix = sAccent.Render("▌")
	} else if cur {
		prefix = sFaint.Render("▌")
	}
	var line string
	switch r.kind {
	case eSection:
		n := len(m.data.sections[r.sec])
		label := fmt.Sprintf("%s (%d)", sectionNames[r.sec], n)
		if !m.sectionVisible(r.sec) {
			label += " · hidden"
		}
		line = sSection.Render(label)
	case eNote:
		line = sDim.Render("  " + r.text)
	case eDir:
		nd := r.node
		arrow := "▾"
		if m.collapsed[collapseKey(r.sec, nd.path)] {
			arrow = "▸"
		}
		indent := strings.Repeat("  ", r.depth)
		prog := ""
		if r.sec != secHidden {
			prog = sDim.Render(fmt.Sprintf(" %d/%d", nd.done, nd.total))
		}
		counts := sGreen.Render(fmt.Sprintf("+%d", nd.st.add)) + " " + sRed.Render(fmt.Sprintf("−%d", nd.st.del))
		right := counts + prog
		name := indent + arrow + " " + nd.name + "/"
		nameW := w - 1 - width(right) - 1
		line = fit(sAccent.Render(trunc(name, nameW)), nameW) + " " + right
	case eFile:
		nd := r.node
		f := m.files[nd.file]
		indent := strings.Repeat("  ", r.depth)
		st := m.sess.State(f.Path())
		mark := sDim.Render("○")
		cm := ""
		switch st {
		case session.Reviewed:
			mark = sGreen.Render("✓")
		case session.Watch:
			mark = sYellow.Render("◉")
		}
		if m.sess.Updated[f.Path()] {
			cm = sYellow.Render("↻ ") + cm
		}
		if n := m.sess.CommentCount(f.Path()); n > 0 {
			cm += sAccent2.Render(fmt.Sprintf("✎%d ", n))
		}
		counts := sGreen.Render(fmt.Sprintf("+%d", f.Additions)) + " " + sRed.Render(fmt.Sprintf("−%d", f.Deletions))
		right := cm + counts
		nameStyle := sFg
		if nd.file == curFile {
			nameStyle = sBold.Underline(true)
		}
		if r.sec == secHidden {
			nameStyle = sDim
		}
		name := indent + mark + " " + statusMark(f.Status) + " "
		nameW := w - 1 - width(right) - 1
		avail := nameW - width(name)
		line = fit(name+nameStyle.Render(trunc(nd.name, max(avail, 1))), nameW) + " " + right
	}
	out := prefix + fit(line, w-1)
	if cur && focused {
		return lipglossBg(out, cCursorBg)
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// toggleDirFold folds or unfolds the folder under the cursor; on a file it
// folds the folder holding it and moves there.
func (m *reviewModel) toggleDirFold() {
	if m.expCursor < 0 || m.expCursor >= len(m.erows) {
		return
	}
	r := m.erows[m.expCursor]
	switch r.kind {
	case eDir:
		key := collapseKey(r.sec, r.node.path)
		m.collapsed[key] = !m.collapsed[key]
		m.buildExplorer()
	case eFile:
		for i := m.expCursor - 1; i >= 0; i-- {
			if p := m.erows[i]; p.kind == eDir && p.depth < r.depth {
				m.collapsed[collapseKey(p.sec, p.node.path)] = true
				m.expCursor = i
				m.buildExplorer()
				return
			}
		}
	}
}

// toggleAllFolds folds every folder, or unfolds them all if they're all
// folded already.
func (m *reviewModel) toggleAllFolds() {
	allFolded := true
	for _, r := range m.erows {
		if r.kind == eDir && !m.collapsed[collapseKey(r.sec, r.node.path)] {
			allFolded = false
			break
		}
	}
	m.foldAllDirs(!allFolded)
}

// foldAllDirs folds (or unfolds) every folder in Explore, in every section.
// The cursor stays on the same file, or on the folder now holding it.
func (m *reviewModel) foldAllDirs(fold bool) {
	sec, path := -1, ""
	if m.expCursor >= 0 && m.expCursor < len(m.erows) {
		if r := m.erows[m.expCursor]; r.node != nil {
			sec, path = r.sec, r.node.path
		}
	}
	for s := 0; s < numSections; s++ {
		var walk func(nd *treeNode)
		walk = func(nd *treeNode) {
			for _, c := range nd.children {
				if c.isDir {
					if fold {
						m.collapsed[collapseKey(s, c.path)] = true
					} else {
						delete(m.collapsed, collapseKey(s, c.path))
					}
					walk(c)
				}
			}
		}
		if t := m.data.trees[s]; t != nil {
			walk(t)
		}
	}
	m.buildExplorer()
	if path == "" {
		return
	}
	// Same row if it's still there, else the outermost folder holding it.
	for i, r := range m.erows {
		if r.node != nil && r.sec == sec && r.node.path == path {
			m.expCursor = i
			return
		}
	}
	for i, r := range m.erows {
		if r.kind == eDir && r.sec == sec && strings.HasPrefix(path, r.node.path+"/") {
			m.expCursor = i
			return
		}
	}
}
