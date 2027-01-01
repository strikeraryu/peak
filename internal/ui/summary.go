package ui

import (
	"fmt"
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/session"
)

// The Summary tab (3) is the PR level of the Summary made in the
// background: what the PR does, then the review order as one list (each
// part of the flow, its files, how many comments are suggested on each),
// and the minor findings in a line. Only the step you're on is open;
// enter opens a file in the Diff.

type sumKind int

const (
	sumStep sumKind = iota
	sumFile
	sumSkim
	sumMinor
	sumMinorItem
)

// sumRow is a row you can move to on the Summary tab.
type sumRow struct {
	kind    sumKind
	step    int    // sumStep, and the step a file is in (-1: skim)
	path    string // sumFile, sumMinorItem
	line    int
	side    string
	finding *session.Finding // sumMinorItem
}

func (r sumRow) key() string {
	switch r.kind {
	case sumStep:
		return fmt.Sprintf("step%d", r.step)
	case sumSkim:
		return "skim"
	case sumMinor:
		return "minor"
	}
	return ""
}

// sumOpenStep is the step open by default: the first with files to review.
func (m *reviewModel) sumOpenStep(pr *session.AssistPR) int {
	for i, st := range pr.Order {
		for _, p := range st.Files {
			if m.sess.State(p) != session.Reviewed {
				return i
			}
		}
	}
	return -1
}

func (m *reviewModel) sumIsOpen(r sumRow, pr *session.AssistPR) bool {
	if v, ok := m.sumOpen[r.key()]; ok {
		return v
	}
	return r.kind == sumStep && r.step == m.sumOpenStep(pr)
}

// sumComments counts the suggestions on a file that are still in play.
func (m *reviewModel) sumComments(p string) int {
	n := 0
	for _, c := range m.sess.Comments {
		if c.Source == "summary" && c.Path == p && (c.Status == session.CSuggested || c.Status == session.CApproved) {
			n++
		}
	}
	return n
}

// summaryLines builds the page and its rows (with the line each starts on).
func (m *reviewModel) summaryLines(w int) ([]string, []sumRow, []int) {
	s := m.sess
	var lines []string
	var rows []sumRow
	var at []int
	add := func(l ...string) { lines = append(lines, l...) }
	row := func(r sumRow, text string) {
		cur := len(rows) == m.summarySel && m.focus == paneStream
		prefix := "  "
		if cur {
			prefix = sAccent.Render("▌ ")
		}
		line := prefix + text
		if cur {
			line = lipglossBg(fit(line, w), cCursorBg)
		}
		rows, at = append(rows, r), append(at, len(lines))
		add(line)
	}
	// spread puts right at the end of the line, the same column on every
	// row: the 2-column margin, left, the gap, right, 2 spare.
	spread := func(left, right string) string {
		return left + strings.Repeat(" ", max(w-4-width(left)-width(right), 2)) + right
	}
	para := func(text string, style func(...string) string, indent int) {
		for _, l := range wrapText(text, max(w-indent-2, 20)) {
			add(strings.Repeat(" ", indent) + style(l))
		}
	}
	add("", "  "+sBold.Render(s.Title))
	add("  " + sDim.Render(fmt.Sprintf("%s#%d by %s · %s ← %s · %d files +%s −%s", s.Repo, s.Number, s.Author, s.BaseRef, s.HeadRef, len(m.files), num(totalAdd(m)), num(totalDel(m)))))
	add("")

	var pr *session.AssistPR
	if m.as != nil {
		pr = m.as.data.PR
	}
	switch {
	case pr == nil && !m.assistOn():
		add("  " + sDim.Render("Assist is off for this review."))
		if first := s.FirstReview(); first != nil && first.Status == session.TDone {
			add("", "  "+sSection.Render("OPENING REVIEW")+sDim.Render("  from an older peak"))
			add(m.md.render(first.Answer, w-2)...)
		}
		return lines, rows, at
	case pr == nil && !assistAgent(s.Agent):
		add("  " + sDim.Render("Assist needs "+s.Agent+" installed: peak runs it to read the PR."))
		return lines, rows, at
	case pr == nil && m.as.data.Error != "" && m.as.running == 0:
		add("  "+sErr.Render("Assist couldn't read the PR: "+m.as.data.Error), "  "+sDim.Render(m.keys.key(aRefresh)+" tries again"))
		return lines, rows, at
	case pr == nil:
		add("  "+sAccent.Render("Reading the PR…"), "  "+sDim.Render("The diff is ready meanwhile: press "+m.keys.key(aStream)+"."))
		return lines, rows, at
	}

	para(pr.Brief, sFg.Render, 2)
	if pr.Matches != "" {
		add("")
		para("Matches the description? "+pr.Matches, sDim.Render, 2)
	}
	add("")

	// The review order, with the files of the open step.
	total, reviewed, comments := 0, 0, 0
	for _, st := range pr.Order {
		for _, p := range st.Files {
			total++
			if s.State(p) == session.Reviewed {
				reviewed++
			}
			comments += m.sumComments(p)
		}
	}
	head := "REVIEW ORDER"
	right := fmt.Sprintf("%d of %d reviewed", reviewed, total)
	if comments > 0 {
		right += " · " + plural(comments, "comment", "comments")
	}
	add("  " + spread(sSection.Render(head), sDim.Render(right)))
	// A file sits under its step's title: its name, then its folder, dim,
	// then why to skim it (skim files only); comments at the right.
	fileRow := func(step int, p, why string, last bool) {
		guide := "├ "
		if last {
			guide = "└ "
		}
		style := sFg
		if s.State(p) == session.Reviewed {
			guide, style = sGreen.Render("✓ "), sDim
		} else {
			guide = sFaint.Render(guide)
		}
		count := ""
		if n := m.sumComments(p); n > 0 {
			count = sAccent2.Render(plural(n, "comment", "comments"))
		}
		room := max(w-4-width(count)-2, 20)
		left := "     " + guide + style.Render(truncLeft(path.Base(p), room-7))
		if dir := path.Dir(p); dir != "." {
			left += "  " + sDim.Render(truncLeft(dir+"/", max(room-width(left)-2, 4)))
		}
		if why != "" && room-width(left) > 12 {
			left += sDim.Render("  · " + trunc(why, room-width(left)-4))
		}
		text := spread(left, count)
		if gap := w - 4 - width(left) - width(count); count != "" && gap >= 5 {
			// a dotted line leads the eye from the file to its comments
			text = left + " " + sFaint.Render(strings.Repeat("·", gap-2)) + " " + count
		}
		row(sumRow{kind: sumFile, step: step, path: p}, text)
	}

	for i, st := range pr.Order {
		if len(st.Files) == 0 {
			continue
		}
		done, n := 0, 0
		for _, p := range st.Files {
			if s.State(p) == session.Reviewed {
				done++
			}
			n += m.sumComments(p)
		}
		r := sumRow{kind: sumStep, step: i}
		open := m.sumIsOpen(r, pr)
		mark := sDim.Render("▸ ")
		if open {
			mark = sAccent.Render("▾ ")
		}
		if done == len(st.Files) {
			mark = sGreen.Render("✓ ")
		}
		title := sAccent.Render(fmt.Sprintf("%d", i+1)) + "  " + sBold.Render(st.Title)
		info := fmt.Sprintf("%d/%d", done, len(st.Files))
		if n > 0 {
			info += " · " + plural(n, "comment", "comments")
		}
		info = sDim.Render(info)
		left := mark + title
		row(r, spread(left, info))
		if open {
			if st.About != "" {
				para(st.About, sDim.Italic(true).Render, 7) // under the title
			}
			for j, p := range st.Files {
				fileRow(i, p, "", j == len(st.Files)-1)
			}
			add("") // a gap before the next step
		}
	}
	if len(pr.Skim) > 0 {
		// The files that need only a quick look (generated, renames,
		// lock files…), last and folded.
		r := sumRow{kind: sumSkim, step: -1}
		open := m.sumIsOpen(r, pr)
		mark := sDim.Render("▸ ")
		if open {
			mark = sAccent.Render("▾ ")
		}
		info := sDim.Render(plural(len(pr.Skim), "file", "files"))
		left := mark + "   " + sBold.Render("Quick look") + sDim.Italic(true).Render("  low risk, a glance is enough")
		row(r, spread(left, info))
		if open {
			for j, x := range pr.Skim {
				fileRow(-1, x.Path, x.Why, j == len(pr.Skim)-1)
			}
		}
	}

	// The minor findings, in a line; enter lists them.
	var minors []sumRow
	for _, f := range m.files {
		if af := m.as.data.Files[f.Path()]; af != nil && af.ReviewFor == f.Hash() {
			for _, x := range af.Findings {
				if x.Severity == "minor" && x.Status == "" {
					minors = append(minors, sumRow{kind: sumMinorItem, path: f.Path(), line: x.Line, side: x.Side, finding: x})
				}
			}
		}
	}
	if len(minors) > 0 {
		add("", "  "+spread(sSection.Render("MINOR FINDINGS"), sDim.Render(fmt.Sprintf("%d open", len(minors)))))
		r := sumRow{kind: sumMinor}
		if t := m.as.data.MinorSummary; t != "" {
			para(t, sFg.Render, 2)
		}
		toggle := sAccent.Render("▸ ") + sDim.Render("show all "+fmt.Sprint(len(minors)))
		if m.sumIsOpen(r, pr) {
			toggle = sAccent.Render("▾ ") + sDim.Render("hide")
		}
		row(r, toggle)
		if m.sumIsOpen(r, pr) {
			for _, mr := range minors {
				loc := mr.path
				if mr.line > 0 {
					loc += fmt.Sprintf(":%d", mr.line)
				}
				tl := wrapText(mr.finding.Text, max(w-10, 20))
				row(mr, "    "+sAccent.Render(loc))
				for _, l := range tl {
					add("        " + sDim.Render(l))
				}
			}
		}
	}

	add("")
	return lines, rows, at
}

func totalAdd(m *reviewModel) int {
	n := 0
	for _, f := range m.files {
		n += f.Additions
	}
	return n
}

func totalDel(m *reviewModel) int {
	n := 0
	for _, f := range m.files {
		n += f.Deletions
	}
	return n
}

func (m *reviewModel) renderSummary(w, h int) []string {
	lines, rows, _ := m.summaryLines(w)
	if len(rows) > 0 {
		m.summarySel = clamp(m.summarySel, 0, len(rows)-1)
	}
	m.summaryTop = clamp(m.summaryTop, 0, max(len(lines)-h, 0))
	end := min(m.summaryTop+h, len(lines))
	return padLines(append([]string(nil), lines[m.summaryTop:end]...), h)
}

// sumSel is the row under the cursor.
func (m *reviewModel) sumSel() (sumRow, bool) {
	_, rows, _ := m.summaryLines(max(m.streamW()-2, 20))
	if len(rows) == 0 {
		return sumRow{}, false
	}
	return rows[clamp(m.summarySel, 0, len(rows)-1)], true
}

func (m *reviewModel) summaryKey(k string) (tea.Cmd, bool) {
	km := m.keys
	w := m.streamW() - 2
	lines, rows, at := m.summaryLines(w)
	h := m.streamH()
	maxTop := max(len(lines)-h, 0)
	// follow scrolls only when the cursor's row would leave the screen.
	follow := func() {
		m.summaryTop = clamp(m.summaryTop, 0, maxTop)
		if len(at) == 0 {
			return
		}
		i := clamp(m.summarySel, 0, len(at)-1)
		start, end := at[i], at[i]
		if i+1 < len(at) {
			end = max(at[i+1]-1, start)
		}
		end = min(end, start+h-1) // a row taller than the screen: its top
		if start < m.summaryTop {
			m.summaryTop = start
		}
		if end >= m.summaryTop+h {
			m.summaryTop = end - h + 1
		}
		m.summaryTop = clamp(m.summaryTop, 0, maxTop)
	}
	toggle := func(r sumRow) {
		var pr *session.AssistPR
		if m.as != nil {
			pr = m.as.data.PR
		}
		if m.sumOpen == nil {
			m.sumOpen = map[string]bool{}
		}
		m.sumOpen[r.key()] = !m.sumIsOpen(r, pr)
	}
	switch {
	case km.is(k, aDown):
		m.summarySel = clamp(m.summarySel+1, 0, max(len(rows)-1, 0))
		follow()
	case km.is(k, aUp):
		m.summarySel = clamp(m.summarySel-1, 0, max(len(rows)-1, 0))
		follow()
	case km.is(k, aScrollDown), km.is(k, aPageDown):
		m.summaryTop = clamp(m.summaryTop+h/2, 0, maxTop)
	case km.is(k, aScrollUp), km.is(k, aPageUp):
		m.summaryTop = clamp(m.summaryTop-h/2, 0, maxTop)
	case km.is(k, aTop):
		m.summarySel, m.summaryTop = 0, 0
	case km.is(k, aBottom):
		m.summarySel = max(len(rows)-1, 0)
		m.summaryTop = maxTop
	case km.is(k, aSelect), km.is(k, aFold):
		r, ok := m.sumSel()
		if !ok {
			return nil, true
		}
		switch r.kind {
		case sumStep, sumSkim, sumMinor: // open or close it; enter on a file opens the file
			toggle(r)
		case sumFile:
			if km.is(k, aSelect) {
				m.gotoFile(m.fileIndex(r.path), true)
			}
		case sumMinorItem:
			if km.is(k, aSelect) {
				if r.line > 0 {
					m.gotoLine(r.path, r.side, r.line)
				} else {
					m.gotoFile(m.fileIndex(r.path), true)
				}
			}
		}
	case km.is(k, aComment):
		r, ok := m.sumSel()
		if ok && r.kind == sumMinorItem {
			m.sumToComment(r)
		}
	default:
		return nil, false
	}
	return nil, true
}

// sumToComment turns a minor finding into a suggested comment.
func (m *reviewModel) sumToComment(r sumRow) {
	fi := m.fileIndex(r.path)
	if fi < 0 {
		return
	}
	text, sev := r.finding.Text, "minor"
	side, line := r.side, r.line
	if line == 0 || !m.files[fi].HasLine(side, line) {
		side, line = firstChanged(m.files[fi])
	}
	if line == 0 {
		m.flashErr("this file has no line to comment on")
		return
	}
	now := time.Now()
	c := &session.Comment{
		ID: m.sess.NewID("c"), Path: r.path, Line: line, Side: side, Body: text, Original: text,
		Severity: sev, Status: session.CSuggested, Source: "summary", CreatedAt: now, UpdatedAt: now,
	}
	m.sess.Comments = append(m.sess.Comments, c)
	if r.finding != nil {
		r.finding.Status, r.finding.CommentID = "commented", c.ID
		m.saveAssist()
	}
	m.boxCache = map[string][]string{}
	m.buildRows()
	m.buildExplorer()
	m.save()
	m.flash(fmt.Sprintf("suggested comment added on %s:%d · %s to go through them", r.path, line, m.keys.key(aComments)))
}
