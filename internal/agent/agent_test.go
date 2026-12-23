package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

func files(t *testing.T) []*diff.File {
	b, err := os.ReadFile("../diff/testdata/cli-9000.diff")
	if err != nil {
		t.Fatal(err)
	}
	fs, err := diff.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestExtractJSON(t *testing.T) {
	var v struct {
		Comments []DraftComment `json:"comments"`
	}
	for _, in := range []string{
		`{"comments":[{"path":"a","line":1,"body":"x"}]}`,
		"Here you go:\n```json\n{\"comments\":[{\"path\":\"a\",\"line\":1,\"body\":\"x\"}]}\n```\n",
		"Sure! {\"comments\":[{\"path\":\"a\",\"line\":1,\"body\":\"x\"}]} hope that helps",
	} {
		v.Comments = nil
		if err := ExtractJSON(in, &v); err != nil || len(v.Comments) != 1 {
			t.Errorf("%q: err=%v comments=%d", in, err, len(v.Comments))
		}
	}
	if err := ExtractJSON("no json here", &v); err == nil {
		t.Error("want error")
	}
}

func TestValidateComments(t *testing.T) {
	fs := files(t)
	drafts := []DraftComment{
		{Path: "pkg/cmd/attestation/verify/verify.go", Line: 130, Side: "RIGHT", Body: "ok"},
		{Path: "pkg/cmd/attestation/verify/verify.go", Line: 999, Side: "RIGHT", Body: "not in diff"},
		{Path: "nope.go", Line: 1, Body: "unknown file"},
		{Path: "pkg/cmd/attestation/verify/verify.go", Line: 130, Body: "   "},
	}
	out, problems := ValidateComments(drafts, fs)
	if len(out) != 3 {
		t.Fatalf("empty bodies are dropped: got %d", len(out))
	}
	if len(problems) != 2 {
		t.Fatalf("want 2 problems, got %v", problems)
	}
	if out[2].Side != "RIGHT" {
		t.Fatal("side defaults to RIGHT")
	}
}

func TestOpeningAndFollowUps(t *testing.T) {
	s := session.New(t.TempDir(), "cli/cli", 9000)
	s.Title = "t"
	s.ReviewMD = "Check error handling."
	s.RepoAccess = true
	in := Input{S: s, Files: files(t), Budget: 100000}
	open := in.Opening()
	for _, want := range []string{"Check error handling.", "## Findings", "git show", "pkg/cmdutil/auth_check.go", "one ongoing conversation"} {
		if !strings.Contains(open, want) {
			t.Errorf("opening missing %q", want)
		}
	}
	// A follow-up with a line reference carries the label and the lines.
	ref := &session.Ref{Kind: "file", Path: "pkg/cmd/attestation/verify/verify.go", Start: 129, End: 130, Side: "RIGHT"}
	msg := in.Chat(ref, "why?")
	if !strings.Contains(msg, "@pkg/cmd/attestation/verify/verify.go:129-130") || !strings.Contains(msg, "DisableAuthCheckFlag") || !strings.HasSuffix(msg, "why?") {
		t.Errorf("follow-up: %s", msg)
	}
	// Follow-ups are short: they don't resend the diff.
	if strings.Contains(msg, "diff --git") {
		t.Error("follow-ups should not resend the PR")
	}
	// Restart carries the conversation over.
	s.Chat.Turns = []*session.Turn{
		{ID: "t1", Kind: session.KReview, Status: session.TDone, Answer: "OPENING"},
		{ID: "t2", Kind: session.KChat, Question: "first?", Answer: "FIRST ANSWER", Status: session.TDone},
	}
	r := in.Restart(s.Chat.Turns, "next?")
	if !strings.Contains(r, "OPENING") || !strings.Contains(r, "FIRST ANSWER") || !strings.HasSuffix(r, "next?") {
		t.Error("restart should include the opening review, the conversation and the new message")
	}
}

func TestDiffBudget(t *testing.T) {
	fs := files(t)
	out := Diffs(fs, 3000, 0)
	if !strings.Contains(out, "left out to save space") {
		t.Fatal("files over budget should be listed, not silently dropped")
	}
}
