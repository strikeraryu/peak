package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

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
