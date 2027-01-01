package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// Review threads are read back from GitHub (read-only) when the session
// opens and on refresh: your posted comments get their resolved state and
// replies, and other reviewers' comments show too. They're kept in memory,
// never saved and never posted.

// cRemote is the status of a comment someone else wrote on GitHub.
const cRemote = "github"

var fetchThreads = gh.ReviewThreads

type threadsMsg struct {
	threads []gh.Thread
	err     error
}

func (m *reviewModel) loadThreads() tea.Cmd {
	if m.gone != "" {
		return nil
	}
	ref := m.ref
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ts, err := fetchThreads(ctx, ref)
		return threadsMsg{threads: ts, err: err}
	}
}

// applyThreads matches threads to posted comments; the rest become
// read-only comments from other reviewers.
func (m *reviewModel) applyThreads(ts []gh.Thread) {
	m.threadOf = map[string]*gh.Thread{}
	m.remote = nil
	used := map[string]bool{}
	for i := range ts {
		t := &ts[i]
		if c := m.matchPosted(t, used); c != nil {
			used[c.ID] = true
			m.threadOf[c.ID] = t
			continue
		}
		first := t.Comments[0]
		rc := &session.Comment{
			ID: "gh:" + t.ID, Path: t.Path, Line: t.Line, Side: t.Side, Body: first.Body,
			Status: cRemote, Source: "@" + first.Author, URL: first.URL, CreatedAt: first.CreatedAt,
		}
		if t.StartLine > 0 && t.StartLine < t.Line {
			rc.StartLine = t.StartLine
		}
		m.remote = append(m.remote, rc)
		m.threadOf[rc.ID] = t
	}
	m.boxCache = map[string][]string{}
	m.buildRows()
}

// matchPosted finds the posted comment a thread starts with: by its URL,
// else by file and text (a review's comments come back without URLs).
func (m *reviewModel) matchPosted(t *gh.Thread, used map[string]bool) *session.Comment {
	first := t.Comments[0]
	for _, c := range m.sess.Comments {
		if c.Status == session.CPosted && !used[c.ID] && c.URL != "" && c.URL == first.URL {
			return c
		}
	}
	for _, c := range m.sess.Comments {
		if c.Status == session.CPosted && !used[c.ID] && c.Path == t.Path && strings.TrimSpace(c.Body) == strings.TrimSpace(first.Body) {
			return c
		}
	}
	return nil
}

// commentMark is a file's comment count and its colour: purple while a
// suggestion still waits on you (suggested, edited), blue once they're all
// approved, posted or on GitHub.
func (m *reviewModel) commentMark(path string) (int, lipgloss.Style) {
	n, pending := 0, false
	for _, c := range m.sess.Comments {
		if c.Path == path && c.Active() && m.closed(c) == "" {
			n++
			pending = pending || c.Status == session.CSuggested || c.Status == session.CEdited
		}
	}
	for _, c := range m.remote {
		if c.Path == path && m.closed(c) == "" {
			n++
		}
	}
	if pending {
		return n, sAccent2
	}
	return n, sAccent
}

// Staged Comments sections for threads that are done on GitHub.
const (
	gOutdated = "outdated"
	gResolved = "resolved"
)

// closed is "resolved" or "outdated" when a comment's GitHub thread is
// done with: resolved, or on code that has changed since. Those stay out
// of the Diff and its counts, and get their own sections in Staged Comments.
func (m *reviewModel) closed(c *session.Comment) string {
	t := m.threadOf[c.ID]
	switch {
	case t == nil || !c.Active():
		return ""
	case t.Resolved:
		return gResolved
	case t.Outdated:
		return gOutdated
	}
	return ""
}

// groupOf is the Staged Comments section a comment is in.
func (m *reviewModel) groupOf(c *session.Comment) string {
	if g := m.closed(c); g != "" {
		return g
	}
	return c.Status
}

// comment finds a comment by id: the session's own, then other reviewers'.
func (m *reviewModel) comment(id string) *session.Comment {
	if c := m.sess.Comment(id); c != nil {
		return c
	}
	for _, c := range m.remote {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// isRemote says no to changing another reviewer's comment.
func (m *reviewModel) isRemote(c *session.Comment) bool {
	if c.Status != cRemote {
		return false
	}
	m.flashAgentErr(c.Source + "'s comment on GitHub · read-only")
	return true
}

// threadSummary is a thread's state for the comment box header.
func threadSummary(t *gh.Thread) string {
	var parts []string
	if t.Outdated {
		parts = append(parts, "outdated")
	}
	if n := len(t.Comments) - 1; n > 0 {
		parts = append(parts, plural(n, "reply", "replies"))
	}
	return strings.Join(parts, " · ")
}

// latestReply is the last reply, for the box under the comment.
func latestReply(t *gh.Thread) string {
	if len(t.Comments) < 2 {
		return ""
	}
	r := t.Comments[len(t.Comments)-1]
	return fmt.Sprintf("↳ @%s: %s", r.Author, plainPreview(r.Body))
}

// threadDetail is the whole thread, for Staged Comments.
func (m *reviewModel) threadDetail(t *gh.Thread, w int) []string {
	state := sYellow.Render("open")
	if t.Resolved {
		state = sGreen.Render("✓ resolved")
	}
	lines := []string{"", sDim.Bold(true).Render(" THREAD ON GITHUB") + sDim.Render(" · ") + state}
	for i, c := range t.Comments {
		if i == 0 {
			continue // the comment itself, shown above
		}
		lines = append(lines, "", " "+sAccent.Render("@"+c.Author)+sDim.Render(" · "+ago(c.CreatedAt)))
		lines = append(lines, m.md.render(c.Body, w)...)
	}
	if len(t.Comments) == 1 {
		lines = append(lines, sDim.Render(" no replies yet"))
	}
	return lines
}
