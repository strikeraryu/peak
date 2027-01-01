package ui

import (
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/session"
)

// cursorOnComment puts the Diff cursor on the first comment box.
func cursorOnComment(t *testing.T, m *reviewModel) *session.Comment {
	t.Helper()
	m.view, m.focus = viewStream, paneStream
	m.buildRows()
	for i, r := range m.rows {
		if r.kind == rComment {
			m.cursor = i
			return m.sess.Comment(r.cid)
		}
	}
	t.Fatal("no comment in the diff")
	return nil
}

// With the cursor on a comment in the Diff, the Assist box's first ref is
// that comment, and the agent gets its text.
func TestCommentRef(t *testing.T) {
	m := summaryModel(t)
	c := cursorOnComment(t, m)
	o := newAskOverlay(m)
	r := o.refs[0]
	if r.Kind != "comment" || r.Comment != c.ID || r.Path != c.Path {
		t.Fatalf("first ref should be the comment: %+v", r)
	}
	if got := shortRefLabel(r); !strings.HasPrefix(got, "Comment: ") {
		t.Fatalf("label: %q", got)
	}
	if p := m.input().RefBlock(&r); !strings.Contains(p, c.Body) || !strings.Contains(p, "review comment on "+c.Path) {
		t.Fatalf("the agent gets the comment's text:\n%s", p)
	}
}

// R on a comment in the Diff asks for a rewrite, as in Staged Comments;
// elsewhere R still refreshes the PR.
func TestRewriteFromDiff(t *testing.T) {
	m := summaryModel(t)
	c := cursorOnComment(t, m)
	key(m, "R")
	o, ok := m.overlay.(*inputOverlay)
	if !ok || o.title != "Rewrite comment" {
		t.Fatalf("R on a comment opens the rewrite prompt: %#v", m.overlay)
	}
	o.onSubmit(m, "shorter")
	last := m.sess.Chat.Turns[len(m.sess.Chat.Turns)-1]
	if last.Kind != session.KRewrite || last.TargetID != c.ID || !c.Rewriting {
		t.Fatalf("a rewrite is asked for: %+v", last)
	}

	m.overlay = nil
	for i, r := range m.rows {
		if r.kind != rComment {
			m.cursor = i
			break
		}
	}
	key(m, "R")
	if _, ok := m.overlay.(*inputOverlay); ok {
		t.Fatal("R away from a comment refreshes, it doesn't rewrite")
	}
}
