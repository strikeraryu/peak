package agent

import (
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

func TestExplainDependsOnFileStatus(t *testing.T) {
	in := Input{S: &session.Session{}, Files: []*diff.File{
		{NewPath: "new.go", Status: diff.Added},
		{OldPath: "old.go", NewPath: "old.go", Status: diff.Modified},
		{OldPath: "gone.go", Status: diff.Deleted},
	}}
	q := func(p string) string { return in.Quick(0, &session.Ref{Kind: "file", Path: p}) }
	if !strings.Contains(q("new.go"), "new in this PR") {
		t.Error("new file:", q("new.go"))
	}
	if s := q("old.go"); !strings.Contains(s, "as it was before") || !strings.Contains(s, "adds or changes") {
		t.Error("existing file:", s)
	}
	if !strings.Contains(q("gone.go"), "deletes this file") {
		t.Error("deleted file:", q("gone.go"))
	}
	if in.Quick(1, nil) != QuickActions[1].Question {
		t.Error("other quick actions unchanged")
	}
}

func TestAgentEnvDropsEditorLink(t *testing.T) {
	got := strings.Join(agentEnv([]string{"PATH=/bin", "CLAUDE_CODE_SSE_PORT=1234", "ENABLE_IDE_INTEGRATION=true", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=x", "ANTHROPIC_API_KEY=k", "NO_COLOR=0"}), " ")
	for _, bad := range []string{"SSE_PORT", "ENABLE_IDE", "CLAUDECODE", "SESSION_ID", "NO_COLOR=0"} {
		if strings.Contains(got, bad) {
			t.Error("kept", bad, got)
		}
	}
	for _, want := range []string{"PATH=/bin", "ANTHROPIC_API_KEY=k", "NO_COLOR=1", "CLAUDE_CODE_AUTO_CONNECT_IDE=false"} {
		if !strings.Contains(got, want) {
			t.Error("missing", want, got)
		}
	}
}
