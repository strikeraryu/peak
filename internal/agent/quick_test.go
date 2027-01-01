package agent

import (
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

func TestQuickAsks(t *testing.T) {
	in := Input{S: &session.Session{}, Files: []*diff.File{
		{NewPath: "new.go", Status: diff.Added},
		{OldPath: "old.go", NewPath: "old.go", Status: diff.Modified},
		{OldPath: "gone.go", Status: diff.Deleted},
	}}
	q := func(i int, p string) string {
		return in.QuickAsk(QuickBuiltin[i].Prompt, &session.Ref{Kind: "file", Path: p}, "", nil)
	}
	if names := []string{QuickBuiltin[0].Name, QuickBuiltin[1].Name, QuickBuiltin[2].Name}; strings.Join(names, " · ") != "How it works? · Is it needed? · What it breaks?" {
		t.Fatalf("names: %v", names)
	}
	// Where the two versions are depends on the file, for every quick ask.
	for i := range QuickBuiltin {
		if !strings.Contains(q(i, "new.go"), "new in this PR") || !strings.Contains(q(i, "gone.go"), "deletes this file") {
			t.Errorf("%d: new and deleted files", i)
		}
		if s := q(i, "old.go"); !strings.Contains(s, "Before: ") || !strings.Contains(s, "Now: old.go") || !strings.Contains(s, "How to answer:") {
			t.Errorf("%d: existing file: %s", i, s)
		}
	}
	// A custom question gets the same template; the note and standards go in.
	s := in.QuickAsk("Does it follow our API rules?", &session.Ref{Kind: "file", Path: "old.go", Start: 3, End: 5},
		"- This change: adds a lock.", []session.AssistStandard{{Text: "Versioned routes.", Source: "CONTRIBUTING.md"}})
	for _, want := range []string{"Does it follow our API rules?", "Focus on the lines", "Before: ", "What's already known about this file:\n- This change: adds a lock.",
		"Versioned routes. (CONTRIBUTING.md)", "How to answer:"} {
		if !strings.Contains(s, want) {
			t.Errorf("custom ask missing %q:\n%s", want, s)
		}
	}
	if !strings.HasPrefix(s, "Does it follow our API rules?") {
		t.Error("the question comes first (the chat puts what I'm looking at before it)")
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
