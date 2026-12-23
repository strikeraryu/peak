package ui

import (
	"context"
	"fmt"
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
	results  []submitResult
	batchURL string
	batchErr error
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
	cs := m.approvedComments()
	if len(cs) == 0 {
		m.flashAgentErr("no approved comments · y approves one")
		return
	}
	if m.submitting {
		return
	}
	msg := fmt.Sprintf("Post %s to %s#%d as one review?\n\nThis is visible to the PR author and can't be undone from here.", plural(len(cs), "approved comment", "approved comments"), m.sess.Repo, m.sess.Number)
	for _, c := range cs {
		if c.Error != "" {
			msg += "\n\n⚠ Some comments have warnings; GitHub may reject them."
			break
		}
	}
	m.overlay = &confirmOverlay{title: "Submit review", text: msg, onYes: func(m *reviewModel) tea.Cmd { return m.submit(cs) }}
}

func (m *reviewModel) submit(cs []*session.Comment) tea.Cmd {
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
		url, err := gh.SubmitReview(ctx, ref, commit, "", payload)
		if err == nil {
			res := make([]submitResult, len(ids))
			for i, id := range ids {
				res[i] = submitResult{id: id, url: url}
			}
			return submitMsg{results: res, batchURL: url}
		}
		// The batch failed (usually one bad line). Post one by one so the
		// good ones go through and the bad ones get a clear error.
		res := make([]submitResult, len(ids))
		for i, id := range ids {
			u, e := gh.PostComment(ctx, ref, commit, payload[i])
			res[i] = submitResult{id: id, url: u, err: e}
		}
		return submitMsg{results: res, batchErr: err}
	}
}

func (m *reviewModel) onSubmitted(msg submitMsg) {
	m.submitting = false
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
	switch {
	case bad == 0 && msg.batchErr == nil:
		m.flashAgent(fmt.Sprintf("review posted with %s", plural(ok, "comment", "comments")))
	case bad == 0:
		m.flashAgent(fmt.Sprintf("posted %s individually", plural(ok, "comment", "comments")))
	default:
		m.flashAgentErr(fmt.Sprintf("posted %d · %d rejected, see the list", ok, bad))
	}
}
