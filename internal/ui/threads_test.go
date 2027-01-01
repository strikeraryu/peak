package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// Threads read back from GitHub: a posted comment that was resolved folds
// to one line with its reply count; another reviewer's comment shows,
// read-only, and its whole thread is in Staged Comments.
func TestReviewThreadsReadBack(t *testing.T) {
	m := testModel(t, 160, 40)
	f := m.files[0]
	p := f.Path()
	line := 0
	for _, l := range f.Hunks[0].Lines {
		if l.NewNo > 0 {
			line = l.NewNo
			break
		}
	}
	now := time.Now()
	mine := &session.Comment{ID: "thread-test", Path: p, Line: line, Side: "RIGHT", Body: "please rename this",
		Status: session.CPosted, Source: "manual", CreatedAt: now, UpdatedAt: now}
	m.sess.Comments = append(m.sess.Comments, mine)
	before := len(m.sess.Comments)
	m.applyThreads([]gh.Thread{
		{ID: "T1", Resolved: true, Path: p, Line: line, Side: "RIGHT", Comments: []gh.ThreadComment{
			{Author: "me", Body: "please rename this"}, {Author: "dev", Body: "renamed", CreatedAt: now}}},
		{ID: "T2", Path: p, Line: line, Side: "RIGHT", Comments: []gh.ThreadComment{
			{Author: "bob", Body: "why not a map?", CreatedAt: now}, {Author: "dev", Body: "it's ordered", CreatedAt: now}}},
		{ID: "T3", Outdated: true, Path: p, Line: line, Side: "RIGHT", Comments: []gh.ThreadComment{
			{Author: "ann", Body: "this moved", CreatedAt: now}}},
	})

	box := m.commentBoxLines(mine, 120)
	box[0] = ansi.Strip(box[0])
	if len(box) != 1 || !strings.Contains(box[0], "✓ resolved") || !strings.Contains(box[0], "1 reply") {
		t.Fatalf("a resolved comment should fold to one line: %q", box)
	}
	if len(m.remote) != 2 || m.remote[0].Source != "@bob" {
		t.Fatalf("bob's thread should show as another reviewer's: %+v", m.remote)
	}
	bob := m.remote[0]
	found := false
	for _, r := range m.rows {
		if r.kind == rComment && r.cid == bob.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("bob's comment should be in the Diff")
	}
	// Resolved and outdated threads stay out of the Diff.
	for _, r := range m.rows {
		if r.kind == rComment && (r.cid == mine.ID || r.cid == m.remote[1].ID) {
			t.Fatalf("a resolved or outdated comment is in the Diff: %s", r.cid)
		}
	}
	if g := m.groupOf(mine); g != gResolved {
		t.Fatalf("my resolved comment is in %q", g)
	}
	if g := m.groupOf(m.remote[1]); g != gOutdated {
		t.Fatalf("ann's outdated comment is in %q", g)
	}
	text := ansi.Strip(strings.Join(m.commentBoxLines(bob, 120), "\n"))
	if !strings.Contains(text, "@bob") || !strings.Contains(text, "@dev: it's ordered") {
		t.Fatalf("bob's box should name him and show the latest reply:\n%s", text)
	}

	// Read-only: approving, dismissing or editing it changes nothing.
	m.approveComment(bob)
	m.dismissComment(bob)
	if bob.Status != cRemote {
		t.Fatalf("another reviewer's comment changed: %s", bob.Status)
	}

	// Staged Comments: open GitHub comments, then outdated, then resolved.
	cs := m.orderedComments()
	pos := map[string]int{}
	for i, c := range cs {
		pos[c.ID] = i
	}
	if !(pos[bob.ID] < pos[m.remote[1].ID] && pos[m.remote[1].ID] < pos[mine.ID]) {
		t.Fatal("sections out of order: want on GitHub, outdated, resolved")
	}
	detail := ansi.Strip(strings.Join(m.commentDetail(bob, 100), "\n"))
	if !strings.Contains(detail, "THREAD ON GITHUB") || !strings.Contains(detail, "it's ordered") || !strings.Contains(detail, "read-only") {
		t.Fatalf("the detail should show the whole thread:\n%s", detail)
	}
	if len(m.sess.Comments) != before {
		t.Fatal("threads from GitHub must not be added to the session")
	}

	// Only posted and GitHub comments on the file: blue, not purple.
	// Only bob's open thread counts; it's on GitHub, so blue.
	if n, st := m.commentMark(p); n != 1 || st.GetForeground() != sAccent.GetForeground() {
		t.Fatalf("posted-only file: %d comments, want 1 in blue", n)
	}
	delete(m.threadOf, mine.ID) // no longer a posted thread
	mine.Status = session.CApproved
	if _, st := m.commentMark(p); st.GetForeground() != sAccent.GetForeground() {
		t.Fatal("approved counts as handled: blue")
	}
	mine.Status = session.CSuggested
	if _, st := m.commentMark(p); st.GetForeground() != sAccent2.GetForeground() {
		t.Fatal("a file with a pending suggestion should be purple")
	}
}
