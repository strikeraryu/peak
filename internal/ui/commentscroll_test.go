package ui

import (
	"testing"
	"time"

	"github.com/strikeraryu/peak/internal/session"
)

// The Staged Comments list scrolls only at its edges: from the bottom, k
// moves the cursor up, not the list.
func TestStagedCommentsScrollAtEdges(t *testing.T) {
	m := testModel(t, 160, 40)
	p := m.files[0].Path()
	now := time.Now()
	for i := 0; i < 30; i++ {
		m.sess.Comments = append(m.sess.Comments, &session.Comment{ID: m.sess.NewID("c"), Path: p, Line: i + 1, Side: "RIGHT",
			Body: "a comment", Severity: "major", Status: session.CSuggested, CreatedAt: now, UpdatedAt: now})
	}
	m.renderComments(80, 30)
	m.commentSel = len(m.sess.Comments) - 1
	m.renderComments(80, 30)
	top := m.commentTop
	if top == 0 {
		t.Fatal("the list should have scrolled to the last comment")
	}
	m.commentSel--
	m.renderComments(80, 30)
	if m.commentTop != top {
		t.Fatalf("moving up from the bottom moved the list: top %d → %d", top, m.commentTop)
	}
	m.commentSel = 0
	m.renderComments(80, 30)
	if m.commentTop != 0 {
		t.Fatalf("back at the first comment, its heading shows too: top %d", m.commentTop)
	}
}
