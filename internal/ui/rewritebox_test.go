package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/session"
)

// A rewrite waiting for a comment shows in its Diff box, and y / n there
// accept or reject it.
func TestRewriteInDiffBox(t *testing.T) {
	for _, tc := range []struct {
		key, want string
	}{{"y", "new text"}, {"n", "old text"}} {
		m := testModel(t, 160, 40)
		now := time.Now()
		c := &session.Comment{ID: "rw-test", Path: m.files[0].Path(), Line: 1, Side: "RIGHT", Body: "old text",
			Proposed: "new text", Status: session.CSuggested, Source: "manual", CreatedAt: now, UpdatedAt: now}
		m.sess.Comments = append(m.sess.Comments, c)
		m.view, m.focus = viewStream, paneStream
		m.buildRows()
		box := ansi.Strip(strings.Join(m.commentBoxLines(c, 120), "\n"))
		if !strings.Contains(box, "PROPOSED REWRITE") || !strings.Contains(box, "new text") {
			t.Fatalf("the rewrite should show in the box:\n%s", box)
		}
		for i, r := range m.rows {
			if r.kind == rComment && r.cid == c.ID {
				m.cursor = i
				break
			}
		}
		key(m, tc.key)
		if c.Body != tc.want || c.Proposed != "" {
			t.Fatalf("%s: body %q, proposed %q", tc.key, c.Body, c.Proposed)
		}
	}
}
