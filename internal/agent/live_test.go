//go:build live

package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// go test -tags live -run TestLive ./internal/agent/ (needs the CLIs logged in)
func TestLiveResume(t *testing.T) {
	dir := os.Getenv("PEAK_LIVE_DIR")
	for _, a := range []string{"claude", "codex"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		first, err := Run(ctx, Request{Agent: a, Dir: dir, RepoAccess: true, Prompt: "Remember the code word PELICAN. Reply with just OK."}, func(Event) {})
		if err != nil || first.SessionID == "" {
			t.Fatalf("%s first: %v (session %q)", a, err, first.SessionID)
		}
		second, err := Run(ctx, Request{Agent: a, Dir: dir, RepoAccess: true, ResumeID: first.SessionID, Prompt: "What was the code word? One word."}, func(Event) {})
		cancel()
		if err != nil {
			t.Fatalf("%s resume: %v", a, err)
		}
		if !strings.Contains(strings.ToUpper(second.Text), "PELICAN") {
			t.Fatalf("%s did not keep the conversation: %q", a, second.Text)
		}
		t.Logf("%s: session %s kept the conversation (%q)", a, first.SessionID, second.Text)
	}
}
