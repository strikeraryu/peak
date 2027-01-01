package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/session"
)

// When another window opens this session, this one stops saving, stops
// Assist and says so until you leave.
func TestTakenOverWindowStops(t *testing.T) {
	m := assistModel(t)
	m.save()
	if err := m.sess.Lock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.sess.Unlock)
	other, err := session.Load(m.sess.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Lock(); err != nil {
		t.Fatal(err)
	}
	defer m.sess.Lock() // give the shared test session back

	m.save()
	if m.gone == "" || m.assistOn() {
		t.Fatalf("taken over: gone %q, assist on %v", m.gone, m.assistOn())
	}
	if !strings.Contains(m.gone, "open in another window") || !strings.Contains(m.gone, "aren't saved") {
		t.Fatalf("notice: %q", m.gone)
	}
	m.flashErr("something else")
	out := ansi.Strip(strings.Join(m.placeToast(m.viewLines()), "\n"))
	if !strings.Contains(out, "open in another window") {
		t.Fatal("the notice stays on screen over other messages")
	}
}
