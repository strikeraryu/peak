package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// fakeClock moves only when told to.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) frames(n int)   { c.t = c.t.Add(time.Duration(n) * budFrame) }

// The eyes look ahead most of the time, and slowly left and right now and
// then: each look holds for seconds, never a flicker.
func TestBuddyLooksSlowly(t *testing.T) {
	seen := map[int]bool{}
	run, last := 0, budLook(0)
	for f := 1; f < 300; f++ {
		l := budLook(f)
		seen[l] = true
		if l == last {
			run++
			continue
		}
		if run < 12 { // 1.4 seconds
			t.Fatalf("a look of %d lasted only %d frames, at frame %d", last, run+1, f)
		}
		run, last = 0, l
	}
	if !seen[-1] || !seen[0] || !seen[1] {
		t.Fatalf("looks seen: %v, want left, ahead and right", seen)
	}
	for _, dx := range []int{-1, 0, 1} {
		rows := budDraw(dx).rows()
		if len(rows) != budH/2 {
			t.Fatalf("look %d: %d rows", dx, len(rows))
		}
		for i, r := range rows {
			if w := ansi.StringWidth(r); w != budW {
				t.Fatalf("look %d row %d: %d wide", dx, i, w)
			}
		}
	}
}

// Ticks come only when the eyes move, and one at a time.
func TestBuddyTicks(t *testing.T) {
	m := testModel(t, 140, 40)
	c := &fakeClock{t: time.Unix(0, 0)}
	m.bud = newBuddy(c.now)
	if m.buddySync() == nil {
		t.Fatal("no tick on its way")
	}
	if m.buddySync() != nil {
		t.Fatal("a second tick for the same move")
	}
	gen := m.bud.gen
	c.frames(34) // the first look to the left
	m.onBuddyTick(buddyTickMsg{gen})
	if m.buddySync() == nil {
		t.Fatal("no tick for the next move")
	}
}

func TestBuddyInHeader(t *testing.T) {
	m := testModel(t, 140, 40)
	lines := m.renderHeader()
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 140 {
			t.Errorf("header line %d is %d wide, want 140", i, w)
		}
		has := strings.ContainsAny(l, "▀▄")
		if want := i >= 1 && i <= budH/2; has != want {
			t.Errorf("header line %d: buddy shown %v, want %v: %q", i, has, want, ansi.Strip(l))
		}
	}
	label := ansi.Strip(buddyLabel())
	if l := ansi.Strip(lines[0]); !strings.HasSuffix(strings.TrimRight(l, " "), label) || strings.Contains(l, " PR") {
		t.Errorf("want %q above the buddy and no PR: %q", label, l)
	}
	for _, narrow := range []bool{true, false} {
		if narrow {
			m.resize(budMinW-1, 40)
		} else {
			m.resize(140, 40)
			m.cfg.Buddy = false
		}
		lines := m.renderHeader()
		for _, l := range lines {
			if strings.ContainsAny(l, "▀▄") {
				t.Fatalf("buddy shown (narrow %v): %q", narrow, ansi.Strip(l))
			}
		}
		if !strings.Contains(ansi.Strip(lines[0]), ansi.Strip(buddyLabel())) {
			t.Errorf("without the buddy the version goes on the title line: %q", ansi.Strip(lines[0]))
		}
	}
}
