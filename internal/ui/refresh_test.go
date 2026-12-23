package ui

import (
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

const oldDiff = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,3 +1,4 @@
 line1
+added
 line2
 line3
diff --git a/gone.go b/gone.go
--- a/gone.go
+++ b/gone.go
@@ -1,1 +1,2 @@
 x
+y
`

const newDiff = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,3 +1,5 @@
 line1
+new top
+added
 line2
 line3
diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -0,0 +1,1 @@
+hello
`

func TestRefreshKeepsCommentsAndTellsAgent(t *testing.T) {
	m := testModel(t, 200, 50)
	files, err := diff.Parse(oldDiff)
	if err != nil {
		t.Fatal(err)
	}
	m.files = files
	m.byPath = map[string]int{}
	for i, f := range files {
		m.byPath[f.Path()] = i
	}
	m.sess.Files = map[string]*session.FileState{}
	m.sess.SetState("a.go", session.Reviewed, files[0].Hash())
	m.sess.Comments = []*session.Comment{
		{ID: "c1", Path: "a.go", Line: 2, Side: "RIGHT", Body: "on added", Status: session.CSuggested},
		{ID: "c2", Path: "gone.go", Line: 2, Side: "RIGHT", Body: "on y", Status: session.CApproved},
	}
	m.sess.Chat.Turns = []*session.Turn{{ID: "t1", Kind: session.KReview, Status: session.TDone, Answer: "ok"}}
	m.sess.HeadSHA = "oldhead1"
	m.invalidate()

	cmd := m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: "newhead2", BaseRefOid: "base"}, diff: newDiff})
	if cmd == nil {
		t.Fatal("refresh should download the new commits")
	}
	if c := m.sess.Comment("c1"); c.Line != 3 || c.Error != "" {
		t.Fatalf("comment should follow its code to line 3: line %d, err %q", c.Line, c.Error)
	}
	if c := m.sess.Comment("c2"); c.Error == "" {
		t.Fatal("comment on a removed file should be flagged")
	}
	if m.sess.State("a.go") != session.Reviewed && m.sess.State("a.go") != session.Unreviewed {
		t.Fatal("bad state")
	}
	if m.sess.State("a.go") == session.Reviewed {
		t.Fatal("a changed reviewed file should go back to To review")
	}
	ch := m.sess.Chat
	if ch.KnownHead != "oldhead1" || len(ch.StalePaths) != 3 {
		t.Fatalf("agent should be told about a.go, b.go and gone.go: %q %v", ch.KnownHead, ch.StalePaths)
	}

	// The next message carries the update, then it is cleared.
	m.enqueue(session.KChat, nil, "what changed?", "")
	m.update(tickMsg{})
	p := m.promptFor(m.sess.Chat.Turns[1])
	for _, want := range []string{"<pr_update>", "newhead", "+new top", "No longer in the PR: gone.go", "what changed?"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt is missing %q:\n%s", want, p)
		}
	}
	finish(m, "Two files changed.", "s")
	if len(m.sess.Chat.StalePaths) != 0 {
		t.Fatal("update should be cleared once the agent has seen it")
	}
}

func TestWatchFilesComeBackUpdated(t *testing.T) {
	const same = `diff --git a/c.go b/c.go
--- a/c.go
+++ b/c.go
@@ -1,1 +1,2 @@
 c
+d
`
	m := testModel(t, 200, 50)
	files, err := diff.Parse(oldDiff + same)
	if err != nil {
		t.Fatal(err)
	}
	m.files = files
	m.byPath = map[string]int{}
	for i, f := range files {
		m.byPath[f.Path()] = i
	}
	m.sess.Files = map[string]*session.FileState{}
	m.sess.Comments = nil
	m.sess.SetState("a.go", session.Watch, files[0].Hash())
	m.sess.SetState("c.go", session.Watch, files[2].Hash())
	m.invalidate()
	if got := m.sectionOf(m.fileIndex("a.go")); got != secWatch {
		t.Fatalf("a.go should be in Watch, got section %d", got)
	}

	m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: "newhead2", BaseRefOid: "base"}, diff: newDiff + same})
	if m.sess.State("a.go") != session.Unreviewed || !m.sess.Updated["a.go"] {
		t.Fatal("a changed Watch file should be back in To review, tagged updated")
	}
	if m.sess.State("c.go") != session.Watch || m.sess.Updated["c.go"] {
		t.Fatal("an unchanged Watch file should stay in Watch, untagged")
	}
	if m.sess.Updated["b.go"] {
		t.Fatal("a file never marked should not be tagged")
	}
	m.focus, m.view = paneStream, viewStream
	m.buildRows()
	head := m.renderFileHeader(m.fileIndex("a.go"), 160, false)
	if !strings.Contains(head, "↻ updated") {
		t.Fatalf("header should show the tag: %q", head)
	}

	// Marking it again clears the tag; undo brings it back.
	m.cursor = m.rowOfFile(m.fileIndex("a.go"))
	key(m, "r")
	if m.sess.State("a.go") != session.Reviewed || m.sess.Updated["a.go"] {
		t.Fatal("r should mark it reviewed and clear the tag")
	}
	key(m, "u")
	if m.sess.State("a.go") != session.Unreviewed || !m.sess.Updated["a.go"] {
		t.Fatal("u should bring back the state and the tag")
	}
}
