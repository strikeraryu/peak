package whatsnew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/version"
)

// TestLifecycle walks through installs and updates, one after another, as a
// user would, checking what What's New shows each time.
func TestLifecycle(t *testing.T) {
	oldNotes, oldVer := notes, version.Version
	t.Cleanup(func() { notes, version.Version = oldNotes, oldVer })
	notes = sample // v0.1.0, v0.2.0, v0.2.1 (empty), v0.3.0; plus Unreleased

	home := t.TempDir()
	t.Setenv("PEAK_HOME", home)
	open := func(v string) []string { // start peak at version v
		version.Version = v
		return versions(Pending())
	}
	closeBox := func() { // esc / enter / q
		if err := MarkSeen(version.Current()); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(step string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: shows %v, want %v", step, got, want)
		}
	}

	// A dev build never shows it and writes nothing.
	expect("dev build", open("dev"))
	if _, err := os.Stat(filepath.Join(home, "state.json")); err == nil {
		t.Fatal("dev build wrote state")
	}

	// Fresh install of v0.2.0 (same as coming from v0.1.0, which kept no
	// state): everything so far, newest first. Unreleased never shows.
	expect("fresh v0.2.0", open("v0.2.0"), "v0.2.0", "v0.1.0")
	// Quit with ctrl+c while it's open: not seen, so it shows again.
	expect("v0.2.0 after ctrl+c", open("v0.2.0"), "v0.2.0", "v0.1.0")
	closeBox()
	expect("v0.2.0 after closing", open("v0.2.0"))

	// An update with nothing written (v0.2.1): nothing, and it's remembered.
	expect("v0.2.1", open("v0.2.1"))
	if LastSeen() != "v0.2.1" {
		t.Fatalf("empty version should be marked seen, last = %q", LastSeen())
	}

	// Then v0.3.0: only what's new since.
	expect("v0.2.1 → v0.3.0", open("v0.3.0"), "v0.3.0")
	closeBox()
	expect("v0.3.0 again", open("v0.3.0"))

	// Going back to v0.2.0: nothing to show.
	expect("downgrade to v0.2.0", open("v0.2.0"))

	// Skipping versions: seen v0.1.0, jump to v0.3.0 → both newer ones.
	if err := MarkSeen("v0.1.0"); err != nil {
		t.Fatal(err)
	}
	expect("v0.1.0 → v0.3.0", open("v0.3.0"), "v0.3.0", "v0.2.0")

	// Fresh install of v0.3.0 (state removed): everything.
	os.Remove(filepath.Join(home, "state.json"))
	expect("fresh v0.3.0", open("v0.3.0"), "v0.3.0", "v0.2.0", "v0.1.0")

	// Pre-releases and local builds with changes never show it.
	expect("pre-release", open("v0.4.0-rc1"))
	expect("dirty build", open("v0.3.0+dirty"))
}

// The update check's keys in the same file survive What's New saving.
func TestMarkSeenKeepsUpdateCheck(t *testing.T) {
	t.Setenv("PEAK_HOME", t.TempDir())
	p := filepath.Join(os.Getenv("PEAK_HOME"), "state.json")
	os.WriteFile(p, []byte(`{"update_latest":"v0.3.0","update_checked_at":"2026-12-28T10:00:00Z"}`), 0o600)
	if err := MarkSeen("v0.2.0"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `"update_latest": "v0.3.0"`) || !strings.Contains(string(b), `"last_seen_version": "v0.2.0"`) {
		t.Fatalf("state lost a key: %s", b)
	}
}
