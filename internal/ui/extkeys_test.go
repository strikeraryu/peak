package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// Same name as Bubble Tea's own type for codes it doesn't know.
type unknownCSISequenceMsg []byte

func TestExtendedKeys(t *testing.T) {
	for seq, want := range map[string]string{
		"\x1b[27;2;13~": "alt+enter", // shift+enter, xterm format (tmux)
		"\x1b[13;2u":    "alt+enter", // shift+enter, CSI u format
		"\x1b[27;3;13~": "alt+enter", // alt+enter
		"\x1b[27;5;13~": "enter",     // ctrl+enter: just enter
		"\x1b[27;2;9~":  "shift+tab",
		"\x1b[27;2;65~": "A",
	} {
		k, ok := parseExtendedKey(seq)
		if !ok || k.String() != want {
			t.Errorf("%q: got %q (%v), want %q", seq, k.String(), ok, want)
		}
	}
	if _, ok := parseExtendedKey("\x1b[200~"); ok {
		t.Error("other codes should pass through")
	}
	// Through the app, the way Bubble Tea hands it over.
	if k, ok := extendedKey(unknownCSISequenceMsg("\x1b[27;2;13~")); !ok || k.Type != tea.KeyEnter || !k.Alt {
		t.Fatalf("extendedKey: %v %v", k, ok)
	}
	if _, ok := extendedKey(tea.KeyMsg{Type: tea.KeyEnter}); ok {
		t.Fatal("normal keys aren't touched")
	}
}
