package whatsnew

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/strikeraryu/peak/internal/version"
)

func TestParseWelcome(t *testing.T) {
	ls := Welcome()
	if len(ls) < 5 {
		t.Fatalf("welcome.md: %+v", ls)
	}
	for _, l := range ls {
		if l.Label == "" && len(l.Text) > 3 && l.Text[:4] == "<!--" {
			t.Fatal("the comment should be skipped")
		}
	}
	got := ParseWelcome("<!-- x -->\nHi\n\n- Start: go\n- plain item")
	want := []Line{{Text: "Hi"}, {}, {Label: "Start", Text: "go"}, {Text: "plain item"}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestNewUser(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	home := t.TempDir()
	t.Setenv("PEAK_HOME", home)

	version.Version = "dev"
	if NewUser() {
		t.Fatal("dev build: never")
	}
	version.Version = "v0.3.0"
	if !NewUser() {
		t.Fatal("nothing on disk: new user")
	}
	// Welcome closed: not new any more, and the next update shows only
	// what's new since.
	MarkSeen("v0.3.0")
	if NewUser() {
		t.Fatal("seen once: not new")
	}
	oldNotes := notes
	t.Cleanup(func() { notes = oldNotes })
	notes = "## v0.4.0\n- fourth\n\n## v0.3.0\n- third\n\n## v0.1.0\n- first\n"
	version.Version = "v0.4.0"
	if got := versions(Pending()); len(got) != 1 || got[0] != "v0.4.0" {
		t.Fatalf("first update after welcome: %v", got)
	}

	// A v0.1.0 user: no state, but saved sessions → What's New, not welcome.
	home2 := t.TempDir()
	t.Setenv("PEAK_HOME", home2)
	os.MkdirAll(filepath.Join(home2, "sessions", "acme-api-pr-1"), 0o700)
	version.Version = "v0.3.0"
	if NewUser() {
		t.Fatal("has sessions: not new")
	}
	if got := versions(Pending()); len(got) != 2 || got[0] != "v0.3.0" {
		t.Fatalf("v0.1.0 user: everything since v0.1.0, got %v", got)
	}
}
