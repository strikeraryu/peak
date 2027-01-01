package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/version"
	"github.com/strikeraryu/peak/internal/whatsnew"
)

func TestWhatsNewBox(t *testing.T) {
	t.Setenv("PEAK_HOME", t.TempDir())
	n := &newsBox{entries: []whatsnew.Entry{
		{Version: "v0.3.0", Items: []string{"vim comment box: `esc` for normal mode"}},
		{Version: "v0.2.0", Items: []string{"older thing"}},
	}}
	v := ansi.Strip(strings.Join(n.view(120, 40), "\n"))
	for _, want := range []string{"What's New ✨", "v0.3.0", "• vim comment box: esc for normal mode", "v0.2.0", "older thing"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Index(v, "v0.3.0") > strings.Index(v, "v0.2.0") {
		t.Fatal("newest first")
	}
	if n.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")}) {
		t.Fatal("j scrolls, doesn't close")
	}
	if !n.key(tea.KeyMsg{Type: tea.KeyEsc}) {
		t.Fatal("esc closes")
	}
	if whatsnew.LastSeen() == "" {
		t.Fatal("closing should remember the version")
	}
}

func TestNewsBoxCloseMarksSeen(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v0.2.0"
	for _, k := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune{'q'}}} {
		t.Setenv("PEAK_HOME", t.TempDir())
		n := &newsBox{entries: []whatsnew.Entry{{Version: "v0.2.0", Items: []string{"x"}}}}
		if n.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}) {
			t.Fatal("j scrolls, doesn't close")
		}
		if whatsnew.LastSeen() != "" {
			t.Fatal("scrolling isn't seeing it")
		}
		if !n.key(k) || whatsnew.LastSeen() != "v0.2.0" {
			t.Fatalf("%s should close and mark v0.2.0 seen", k.String())
		}
	}
	// ctrl+c goes past the box (quits), so nothing is marked seen.
	t.Setenv("PEAK_HOME", t.TempDir())
	a := &App{cfg: config.Default(), picker: &pickerModel{cfg: config.Default()}, news: &newsBox{entries: []whatsnew.Entry{{Version: "v0.2.0"}}}}
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if whatsnew.LastSeen() != "" {
		t.Fatal("ctrl+c shouldn't mark it seen")
	}
}

// The welcome box names keys; they must be the default keys for what it
// says they do.
func TestWelcomeKeysMatchDefaults(t *testing.T) {
	want := map[string]Action{
		"r": aReviewed, "w": aWatch, "j": aDown, "k": aUp, "]": aNextFile, "[": aPrevFile,
		"/": aSearch, "m": aComment, "a": aAsk, "S": aComments, "y": aApprove, "P": aSubmit, "?": aHelp,
	}
	km := newKeymap(nil)
	seen := 0
	for _, l := range whatsnew.Welcome() {
		parts := strings.Split(l.Text, "`")
		for i := 1; i < len(parts); i += 2 {
			k := parts[i]
			a, ok := want[k]
			if !ok {
				t.Fatalf("welcome.md mentions `%s`: add it to this test with its action", k)
			}
			if km.key(a) != k {
				t.Fatalf("welcome.md says `%s` for %s, but its default key is %q", k, a, km.key(a))
			}
			seen++
		}
	}
	if seen < len(want) {
		t.Fatalf("checked %d keys, the table has %d: drop ones welcome.md no longer uses", seen, len(want))
	}
}

func TestWelcomeBox(t *testing.T) {
	n := &newsBox{welcome: whatsnew.Welcome()}
	v := ansi.Strip(strings.Join(n.view(100, 40), "\n"))
	for _, s := range []string{"Welcome to peak", "Start     paste a PR link", "P submit review", "enter / esc start"} {
		if !strings.Contains(v, s) {
			t.Fatalf("missing %q:\n%s", s, v)
		}
	}
	if strings.Contains(v, "CHANGELOG") || strings.Contains(v, "What's New") {
		t.Fatalf("welcome isn't a changelog:\n%s", v)
	}
}
