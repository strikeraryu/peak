package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"

	"peak/internal/session"
)

// mdRenderer renders markdown with glamour and caches results.
type mdRenderer struct {
	mu        sync.Mutex
	renderers map[int]*glamour.TermRenderer
	cache     map[string][]string
}

func newMDRenderer() *mdRenderer {
	return &mdRenderer{renderers: map[int]*glamour.TermRenderer{}, cache: map[string][]string{}}
}

func (r *mdRenderer) render(text string, w int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := fmt.Sprintf("%d|%s", w, text)
	if l, ok := r.cache[key]; ok {
		return l
	}
	tr, ok := r.renderers[w]
	if !ok {
		var err error
		tr, err = glamour.NewTermRenderer(glamour.WithStandardStyle("dark"), glamour.WithWordWrap(max(w-4, 10)))
		if err != nil {
			return wrapText(text, w)
		}
		r.renderers[w] = tr
	}
	out, err := tr.Render(text)
	if err != nil {
		return wrapText(text, w)
	}
	lines := strings.Split(strings.Trim(out, "\n"), "\n")
	if len(r.cache) > 300 {
		r.cache = map[string][]string{}
	}
	r.cache[key] = lines
	return lines
}

// commentOrder lists comments grouped by status for the comments tab.
var commentGroups = []string{session.CSuggested, session.CEdited, session.CApproved, session.CPosting, session.CPosted, session.CDismissed}

func (m *reviewModel) orderedComments() []*session.Comment {
	var out []*session.Comment
	for _, st := range commentGroups {
		for _, c := range m.sess.Comments {
			if c.Status == st {
				out = append(out, c)
			}
		}
	}
	return out
}

func (m *reviewModel) selectedComment() *session.Comment {
	cs := m.orderedComments()
	if len(cs) == 0 {
		return nil
	}
	m.commentSel = clamp(m.commentSel, 0, len(cs)-1)
	return cs[m.commentSel]
}

func (m *reviewModel) selectComment(id string) {
	for i, c := range m.orderedComments() {
		if c.ID == id {
			m.commentSel = i
			m.detailScroll = 0
		}
	}
}

func (m *reviewModel) renderComments(w, h int) []string {
	cs := m.orderedComments()
	if len(cs) == 0 {
		msg := []string{"", sDim.Render(" No comments yet.")}
		if t := m.sess.FirstReview(); t != nil && t.Status == session.TDone {
			msg = append(msg, "", " "+sKey.Render(m.keys.key(aToComment))+sDim.Render(" turn the opening review's findings into comments"))
		}
		msg = append(msg, "",
			" "+sKey.Render(m.keys.key(aComment))+sDim.Render(" write one at the diff cursor"),
			" "+sKey.Render(m.keys.key(aToComment))+sDim.Render(" turn an agent answer into one"))
		return padLines(msg, h)
	}
	m.commentSel = clamp(m.commentSel, 0, len(cs)-1)
	listH := min(len(cs)+countGroups(cs), max(h*2/5, 4))
	type item struct {
		header string
		idx    int
	}
	var items []item
	last := ""
	for i, c := range cs {
		if c.Status != last {
			n := 0
			for _, x := range cs {
				if x.Status == c.Status {
					n++
				}
			}
			label := strings.ToUpper(c.Status)
			if c.Status == session.CApproved {
				label += " · queued for review"
			}
			items = append(items, item{header: fmt.Sprintf("%s (%d)", label, n), idx: -1})
			last = c.Status
		}
		items = append(items, item{idx: i})
	}
	selRow := 0
	for k, it := range items {
		if it.idx == m.commentSel {
			selRow = k
		}
	}
	start := 0
	if selRow >= listH {
		start = selRow - listH + 1
	}
	var lines []string
	for k := start; k < len(items) && len(lines) < listH; k++ {
		it := items[k]
		if it.idx < 0 {
			lines = append(lines, commentStatusStyle(strings.ToLower(strings.SplitN(it.header, " ", 2)[0])).Bold(true).Render(" "+it.header))
			continue
		}
		c := cs[it.idx]
		prefix := "  "
		if it.idx == m.commentSel {
			prefix = sAccent.Render(" ▌")
		}
		flag := ""
		if c.Error != "" {
			flag = sErr.Render("⚠ ")
		}
		if c.Proposed != "" {
			flag += sAccent2.Render("↻ ")
		}
		if c.Rewriting {
			flag += sAccent.Render("… ")
		}
		loc := fmt.Sprintf("%s:%d", truncLeft(c.Path, max(w/2-4, 8)), c.Line)
		row := prefix + flag + severityStyle(c.Severity).Render(sevShort(c.Severity)) + " " + sAccent.Render(loc) + " " + sDim.Render(plainPreview(c.Body))
		if it.idx == m.commentSel && m.focus == paneAgent {
			row = lipglossBg(fit(row, w), cCursorBg)
		}
		lines = append(lines, fit(row, w))
	}
	lines = append(lines, sFaint.Render(strings.Repeat("─", w)))
	c := cs[m.commentSel]
	detail := m.commentDetail(c, w)
	dh := h - len(lines)
	m.detailScroll = clamp(m.detailScroll, 0, max(len(detail)-dh, 0))
	end := min(m.detailScroll+dh, len(detail))
	lines = append(lines, detail[m.detailScroll:end]...)
	return padLines(lines, h)
}

func countGroups(cs []*session.Comment) int {
	seen := map[string]bool{}
	for _, c := range cs {
		seen[c.Status] = true
	}
	return len(seen)
}

func sevShort(s string) string {
	switch s {
	case "blocker":
		return "BLK"
	case "major":
		return "MAJ"
	case "minor":
		return "min"
	case "nit":
		return "nit"
	case "question":
		return " ? "
	}
	return " · "
}

func (m *reviewModel) commentDetail(c *session.Comment, w int) []string {
	var lines []string
	loc := fmt.Sprintf("%s:%d", c.Path, c.Line)
	if c.StartLine > 0 {
		loc = fmt.Sprintf("%s:%d-%d", c.Path, c.StartLine, c.Line)
	}
	if c.Side == "LEFT" {
		loc += " (old side)"
	}
	lines = append(lines, sAccent.Render(" "+trunc(loc, w-2)))
	meta := c.Status + " · " + c.Source
	if c.Severity != "" {
		meta += " · " + c.Severity
	}
	lines = append(lines, sDim.Render(" "+meta))
	if c.Error != "" {
		for _, l := range wrapText("⚠ "+c.Error, w-2) {
			lines = append(lines, sErr.Render(" "+l))
		}
	}
	if c.URL != "" {
		lines = append(lines, sDim.Render(" "+trunc(c.URL, w-2)))
	}
	lines = append(lines, "")
	lines = append(lines, m.md.render(c.Body, w)...)
	if c.Rewriting {
		lines = append(lines, "", sAccent.Render(" agent is rewriting… (progress in the chat)"))
	}
	if c.Proposed != "" {
		lines = append(lines, "", sAccent2.Bold(true).Render(" ↻ PROPOSED REWRITE · y accept · n reject"))
		lines = append(lines, m.md.render(c.Proposed, w)...)
	}
	return lines
}

// --- keys ---

func (m *reviewModel) commentsKey(k string) (tea.Cmd, bool) {
	km := m.keys
	switch m.tab {
	case tabComments:
		c := m.selectedComment()
		n := len(m.orderedComments())
		switch {
		// Moving: return before the "keep the same comment selected" step
		// below, which is for actions that regroup the list.
		case km.is(k, aDown):
			m.commentSel = clamp(m.commentSel+1, 0, n-1)
			m.detailScroll = 0
			return nil, true
		case km.is(k, aUp):
			m.commentSel = clamp(m.commentSel-1, 0, n-1)
			m.detailScroll = 0
			return nil, true
		case km.is(k, aTop):
			m.commentSel, m.detailScroll = 0, 0
			return nil, true
		case km.is(k, aBottom):
			m.commentSel, m.detailScroll = max(n-1, 0), 0
			return nil, true
		case km.is(k, aScrollDown):
			m.detailScroll += 3
			return nil, true
		case km.is(k, aScrollUp):
			m.detailScroll = max(m.detailScroll-3, 0)
			return nil, true
		case c == nil:
			return nil, false
		case km.is(k, aSelect):
			m.gotoLine(c.Path, c.Side, c.Line)
		case k == "y" || km.is(k, aApprove):
			m.approveComment(c)
		case k == "n" || km.is(k, aReject):
			if c.Proposed != "" {
				c.Proposed = ""
				m.afterCommentsChanged()
				m.flash("rewrite rejected")
			}
		case k == "e" || km.is(k, aEdit):
			if c.Status == session.CPosted {
				m.flashErr("already posted · edit it on GitHub")
				break
			}
			id := c.ID
			m.overlay = newEditOverlay(fmt.Sprintf("Edit comment · %s:%d", c.Path, c.Line), c.Body, func(m *reviewModel, body string) {
				if cc := m.sess.Comment(id); cc != nil && strings.TrimSpace(body) != "" {
					cc.Body = strings.TrimSpace(body)
					if cc.Status == session.CSuggested || cc.Status == session.CApproved {
						cc.Status = session.CEdited
					}
					cc.UpdatedAt = time.Now()
					m.afterCommentsChanged()
				}
			})
		case k == "R" || km.is(k, aRewrite):
			if c.Status == session.CPosted {
				m.flashErr("already posted")
				break
			}
			id := c.ID
			m.overlay = newInputOverlay("Rewrite comment", "How should the agent change it?", rewritePresets, func(m *reviewModel, s string) {
				if cc := m.sess.Comment(id); cc != nil {
					m.rewriteComment(cc, s)
					m.flash("agent is rewriting the comment…")
				}
			})
		case k == "d" || km.is(k, aDismiss):
			if c.Status == session.CPosted || c.Status == session.CPosting {
				m.flashErr("already posted")
				break
			}
			c.Status = session.CDismissed
			m.afterCommentsChanged()
			m.flash("dismissed · u to restore")
		case k == "u" || km.is(k, aRestore):
			if c.Status == session.CDismissed {
				c.Status = session.CSuggested
				if c.Body != c.Original {
					c.Status = session.CEdited
				}
				m.afterCommentsChanged()
				m.flash("restored")
			}
		case k == "L" || km.is(k, aRelocate):
			m.relocateComment(c)
		case k == "Y":
			m.copy(c.Body, "comment")
		default:
			return nil, false
		}
		// Keep the selection on the same comment after regrouping.
		if c != nil {
			m.selectCommentKeep(c.ID)
		}
		return nil, true

	}
	return nil, false
}

var rewritePresets = []string{"make it softer", "make it shorter", "ask a question instead", "be more specific and suggest a fix"}

func (m *reviewModel) selectCommentKeep(id string) {
	for i, c := range m.orderedComments() {
		if c.ID == id {
			m.commentSel = i
			return
		}
	}
}

func (m *reviewModel) approveComment(c *session.Comment) {
	switch {
	case c.Proposed != "":
		c.Body, c.Proposed = c.Proposed, ""
		c.Status = session.CEdited
		c.UpdatedAt = time.Now()
		m.afterCommentsChanged()
		m.flash("rewrite accepted · y again to approve")
	case c.Status == session.CPosted || c.Status == session.CPosting:
		m.flash("already posted")
	case c.Status == session.CApproved:
		c.Status = session.CEdited
		if c.Body == c.Original {
			c.Status = session.CSuggested
		}
		m.afterCommentsChanged()
		m.flash("unapproved")
	case c.Status == session.CDismissed:
		m.flashErr("restore it first (u)")
	default:
		c.Status = session.CApproved
		m.afterCommentsChanged()
		m.flash(fmt.Sprintf("approved · queued for the review · %s to submit", m.keys.key(aSubmit)))
	}
}

func (m *reviewModel) relocateComment(c *session.Comment) {
	if c.Status == session.CPosted {
		m.flashErr("already posted")
		return
	}
	if m.cursor >= len(m.rows) {
		return
	}
	r := m.rows[m.cursor]
	side, line, ok := m.target(r)
	if !ok || r.file < 0 {
		m.flashErr("put the diff cursor on a changed or context line first, then press L here")
		return
	}
	c.Path = m.files[r.file].Path()
	c.Side, c.Line, c.StartLine = side, line, 0
	c.Error = ""
	m.afterCommentsChanged()
	m.flash(fmt.Sprintf("moved to %s:%d", c.Path, c.Line))
}
