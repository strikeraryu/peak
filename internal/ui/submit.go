package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// --- submitting comments ---

type submitResult struct {
	id  string
	url string
	err error
}

type submitMsg struct {
	results   []submitResult
	batchURL  string
	batchErr  error
	event     string
	notPosted bool // the whole review was refused; nothing went up
}

func (m *reviewModel) approvedComments() []*session.Comment {
	var out []*session.Comment
	for _, c := range m.sess.Comments {
		if c.Status == session.CApproved {
			out = append(out, c)
		}
	}
	return out
}

func (m *reviewModel) confirmSubmit() {
	if m.submitting {
		return
	}
	cs := m.approvedComments()
	o := &submitOverlay{comments: cs}
	if len(cs) == 0 {
		// Nothing to say: the only review that makes sense is an approval.
		o.text = fmt.Sprintf("Approve %s#%d with no comments?", m.sess.Repo, m.sess.Number)
	} else {
		o.text = fmt.Sprintf("Post %s to %s#%d as one review.", plural(len(cs), "approved comment", "approved comments"), m.sess.Repo, m.sess.Number)
		for _, c := range cs {
			if c.Error != "" {
				o.text += "\n\n⚠ Some comments have warnings; GitHub may reject them."
				break
			}
		}
	}
	o.text += "\n\nThis is visible to the PR author and can't be undone from here."
	m.overlay = o
}

// submitOverlay asks how to post the review: comment, approve or request
// changes. With no comments, only approve.
type submitOverlay struct {
	comments []*session.Comment
	text     string
}

func (o *submitOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	k := msg.String()
	switch {
	case k == "a" || k == "A":
		return true, m.submit(o.comments, gh.EventApprove)
	case (k == "c" || k == "C") && len(o.comments) > 0:
		return true, m.submit(o.comments, gh.EventComment)
	case (k == "r" || k == "R") && len(o.comments) > 0:
		return true, m.submit(o.comments, gh.EventRequestChanges)
	case k == "esc" || k == "q" || k == "n":
		return true, nil
	}
	return false, nil
}

func (o *submitOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 70)
	var body []string
	for _, p := range strings.Split(o.text, "\n") {
		body = append(body, wrapText(p, bw-6)...)
	}
	hint := sKey.Render("a") + sDim.Render(" approve  ")
	if len(o.comments) > 0 {
		hint = sKey.Render("c") + sDim.Render(" comment  ") + hint + sKey.Render("r") + sDim.Render(" request changes  ")
	}
	hint += sKey.Render("esc") + sDim.Render(" cancel")
	return modal("Submit review", body, bw, hint)
}

func (m *reviewModel) submit(cs []*session.Comment, event string) tea.Cmd {
	m.submitting = true
	var payload []gh.ReviewComment
	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
		rc := gh.ReviewComment{Path: c.Path, Body: c.Body, Line: c.Line, Side: c.Side}
		if c.StartLine > 0 && c.StartLine < c.Line {
			rc.StartLine, rc.StartSide = c.StartLine, c.Side
		}
		payload = append(payload, rc)
		c.Status = session.CPosting
		c.Error = ""
	}
	m.save()
	m.flashAgent("posting review…")
	ref, commit := m.ref, m.sess.HeadSHA
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		url, err := gh.SubmitReview(ctx, ref, commit, event, "", payload)
		if err == nil {
			res := make([]submitResult, len(ids))
			for i, id := range ids {
				res[i] = submitResult{id: id, url: url}
			}
			return submitMsg{results: res, batchURL: url, event: event}
		}
		if event != gh.EventComment || len(ids) == 0 {
			// Approving or requesting changes failed (e.g. your own PR, or a
			// bad line): post nothing, so the review isn't half done.
			res := make([]submitResult, len(ids))
			for i, id := range ids {
				res[i] = submitResult{id: id, err: err}
			}
			return submitMsg{results: res, batchErr: err, event: event, notPosted: true}
		}
		// The batch failed (usually one bad line). Post one by one so the
		// good ones go through and the bad ones get a clear error.
		res := make([]submitResult, len(ids))
		for i, id := range ids {
			u, e := gh.PostComment(ctx, ref, commit, payload[i])
			res[i] = submitResult{id: id, url: u, err: e}
		}
		return submitMsg{results: res, batchErr: err, event: event}
	}
}

func (m *reviewModel) onSubmitted(msg submitMsg) {
	m.submitting = false
	if msg.notPosted {
		for _, r := range msg.results {
			if c := m.sess.Comment(r.id); c != nil {
				c.Status = session.CApproved // back in the list, to try again
			}
		}
		m.boxCache = map[string][]string{}
		m.buildRows()
		m.buildExplorer()
		m.save()
		m.flashAgentErr("review not posted · GitHub said: " + firstLine(msg.batchErr.Error()))
		return
	}
	ok, bad := 0, 0
	for _, r := range msg.results {
		c := m.sess.Comment(r.id)
		if c == nil {
			continue
		}
		if r.err != nil {
			c.Status = session.CApproved
			c.Error = "GitHub rejected this comment: " + firstLine(r.err.Error()) + " · press " + m.keys.key(aRelocate) + " to move it"
			bad++
			continue
		}
		c.Status = session.CPosted
		c.URL = r.url
		c.Error = ""
		ok++
	}
	m.boxCache = map[string][]string{}
	m.buildRows()
	m.buildExplorer()
	m.save()
	what := map[string]string{gh.EventApprove: "approved", gh.EventRequestChanges: "changes requested"}[msg.event]
	switch {
	case bad == 0 && msg.batchErr == nil && what != "" && ok == 0:
		m.flashAgent("PR " + what)
	case bad == 0 && msg.batchErr == nil && what != "":
		m.flashAgent(fmt.Sprintf("PR %s with %s", what, plural(ok, "comment", "comments")))
	case bad == 0 && msg.batchErr == nil:
		m.flashAgent(fmt.Sprintf("review posted with %s", plural(ok, "comment", "comments")))
	case bad == 0:
		m.flashAgent(fmt.Sprintf("posted %s individually", plural(ok, "comment", "comments")))
	default:
		m.flashAgentErr(fmt.Sprintf("posted %d · %d rejected, see the list", ok, bad))
	}
}
