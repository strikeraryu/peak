package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/session"
)

func TestPickerShowsPRStatus(t *testing.T) {
	p := &pickerModel{cfg: config.Default(), repoRoot: "/x", repoName: "acme/api", width: 140, height: 40, mode: pmList}
	mk := func(id string, n int, head string) *session.Session {
		return &session.Session{ID: id, Repo: "acme/api", Number: n, Title: "PR " + id, HeadSHA: head}
	}
	p.sessions = []*session.Session{mk("a", 1, "h1"), mk("b", 2, "h2"), mk("c", 3, "h3"), mk("d", 4, "h4"), mk("e", 5, "h5")}
	p.statuses = map[string]*session.PRStatus{
		"a": {State: "OPEN", Head: "h1"},
		"b": {State: "OPEN", Draft: true, Head: "h2"},
		"c": {State: "MERGED", Head: "h3"},
		"d": {State: "CLOSED", Head: "h4"},
		// e: not known yet
	}
	p.update(prStatusMsg{id: "a", st: session.PRStatus{State: "OPEN", Decision: "CHANGES_REQUESTED", Head: "new"}})
	view := ansi.Strip(strings.Join(p.view(), "\n"))
	for _, want := range []string{"● open   #1", "◌ draft  #2", "✓ merged #3", "✗ closed #4", "·        #5", "changes requested", "↻ new commits"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in:\n%s", want, view)
		}
	}
	if strings.Count(view, "↻ new commits") != 1 {
		t.Fatal("only the PR whose head moved has new commits")
	}
}
