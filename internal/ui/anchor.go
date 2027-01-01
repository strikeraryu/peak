package ui

// After the Diff's rows are rebuilt (a view switch, expanding, a fold, a
// new layout, a refresh…) the cursor stays on what it was on — the same
// line, comment, hunk or header — at the same place on screen, so nothing
// jumps.

type cursorAnchor struct {
	ok           bool
	path         string
	kind         rowKind
	sec, hunk    int
	oldNo, newNo int
	near         int // for a removed line: the next new-side line number
	since        bool
	cid          string
	cline        int
	off          int // rows from the top of the screen
	hdrOff       int // the file header's rows from the top (0 if above)
	// The files after and before it, nearest first: if it goes (a filter,
	// a refresh), the cursor goes to the nearest one still there.
	after, before []string
}

func (m *reviewModel) takeAnchor() cursorAnchor {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return cursorAnchor{}
	}
	i := m.cursor
	for i > 0 && m.rows[i].wrap > 0 {
		i--
	}
	r := m.rows[i]
	a := cursorAnchor{ok: true, kind: r.kind, sec: r.sec, hunk: r.hunk, oldNo: r.oldNo, newNo: r.newNo,
		since: r.since, cid: r.cid, cline: r.cline, off: m.cursor - m.top}
	if r.file >= 0 && r.file < len(m.rowFiles) {
		a.path = m.rowFiles[r.file].Path()
	}
	if r.kind == rComment {
		// If the comment goes (dismissed, deleted), stay on its line.
		for j := i - 1; j >= 0 && m.rows[j].file == r.file; j-- {
			if k := m.rows[j].kind; (k == rLine || k == rPair) && m.rows[j].wrap == 0 {
				a.oldNo, a.newNo = m.rows[j].oldNo, m.rows[j].newNo
				break
			}
		}
	}
	if a.newNo == 0 {
		for j := i + 1; j < len(m.rows) && m.rows[j].file == r.file; j++ {
			if m.rows[j].newNo > 0 {
				a.near = m.rows[j].newNo
				break
			}
		}
	}
	for j, rr := range m.rows {
		if rr.kind != rFile || rr.file < 0 || rr.file >= len(m.rowFiles) {
			continue
		}
		p := m.rowFiles[rr.file].Path()
		switch {
		case rr.file == r.file:
			a.hdrOff = max(j-m.top, 0)
		case j < i:
			a.before = append([]string{p}, a.before...)
		default:
			a.after = append(a.after, p)
		}
	}
	return a
}

// placeAnchor puts the cursor back on the anchor's row; false if there's
// nothing to go back to.
func (m *reviewModel) placeAnchor(a cursorAnchor) bool {
	if !a.ok || len(m.rows) == 0 {
		return false
	}
	find := func(ok func(r srow) bool) int {
		for i, r := range m.rows {
			if r.wrap == 0 && ok(r) {
				return i
			}
		}
		return -1
	}
	fi := -1
	if a.path != "" {
		fi = m.fileIndex(a.path)
		if fi >= 0 && m.rowOfFile(fi) < 0 {
			fi = -1 // still in the PR but not in the Diff (filtered, out of scope)
		}
	}
	code := func(r srow) bool { return r.file == fi && (r.kind == rLine || r.kind == rPair) }
	best := -1
	switch {
	case a.kind == rSection:
		best = find(func(r srow) bool { return r.kind == rSection && r.sec == a.sec })
	case fi < 0 && a.path != "":
		// The file is gone: the nearest file still here takes its place.
		for _, p := range append(append([]string{}, a.after...), a.before...) {
			if j := m.fileIndex(p); j >= 0 {
				if r := m.rowOfFile(j); r >= 0 {
					m.cursor, m.top = r, r-a.hdrOff
					return true
				}
			}
		}
		return false
	case fi < 0:
		return false
	case a.kind == rComment:
		best = find(func(r srow) bool { return r.kind == rComment && r.cid == a.cid && r.cline == a.cline })
		if best < 0 {
			best = find(func(r srow) bool { return r.kind == rComment && r.cid == a.cid })
		}
		if best < 0 && a.newNo > 0 { // the comment's gone: its line
			best = find(func(r srow) bool { return code(r) && r.newNo == a.newNo })
		}
		if best < 0 && a.oldNo > 0 {
			best = find(func(r srow) bool { return code(r) && r.newNo == 0 && r.oldNo == a.oldNo })
		}
	case a.kind == rLine || a.kind == rPair:
		if a.newNo > 0 { // the new side is the same in every view
			best = find(func(r srow) bool { return code(r) && r.newNo == a.newNo })
		}
		if best < 0 && a.newNo == 0 && a.oldNo > 0 {
			// The same removed line, if the view is the same (old-side
			// numbers mean something else in "since watched").
			best = find(func(r srow) bool { return code(r) && r.since == a.since && r.newNo == 0 && r.oldNo == a.oldNo })
		}
		if best < 0 && a.near > 0 {
			best = find(func(r srow) bool { return code(r) && r.newNo >= a.near })
		}
	case a.kind == rHunk:
		best = find(func(r srow) bool { return r.file == fi && r.kind == rHunk && r.hunk == a.hunk })
	case a.kind == rGap:
		best = find(func(r srow) bool { return r.file == fi && r.kind == rGap && r.hunk == a.hunk })
		if best < 0 { // the gap is all shown: the next hunk
			best = find(func(r srow) bool { return r.file == fi && r.kind == rHunk && r.hunk == a.hunk+1 })
		}
	case a.kind == rNote:
		best = find(func(r srow) bool { return r.file == fi && r.kind == rNote })
	}
	if best < 0 && fi >= 0 {
		best = m.rowOfFile(fi)
	}
	if best < 0 {
		return false
	}
	m.cursor = best
	m.top = best - a.off
	return true
}
