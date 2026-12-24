package vimedit

import (
	"fmt"
	"math/rand"
	"os/exec"
	"strings"
	"testing"
)

var fuzzTexts = []string{
	"",
	"a",
	"hello world",
	"foo bar\n  baz qux\n\nlast line here",
	"func f(a, b int) {\n\treturn a+b // sum\n}",
	"x\ny\nz",
	"  indented\n    more\n",
	"wide 世界 and 😀 emoji",
}

// Keys normal and visual mode know, plus a few they don't, and insert-mode
// typing.
var fuzzKeys = []string{
	"h", "j", "k", "l", "w", "b", "e", "0", "^", "$", "g", "G",
	"x", "d", "c", "y", "p", "P", "J", "D", "C", ">", "<",
	"i", "a", "I", "A", "o", "O", "v", "V", "u", "ctrl+r",
	"1", "2", "3", "esc", "esc", "esc",
	"q", "z", "Q", "!", // keys that mean nothing in normal mode
	"enter", "backspace", "delete", "left", "right", "up", "down",
	"X", " ", "-", "t",
}

func randomKeys(r *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fuzzKeys[r.Intn(len(fuzzKeys))]
	}
	return out
}

// checkInvariants fails if the editor is in a state it should never be in.
func checkInvariants(t *testing.T, e *Editor, keys []string) {
	t.Helper()
	fail := func(f string, a ...any) {
		t.Fatalf("after %q: %s", strings.Join(keys, " "), fmt.Sprintf(f, a...))
	}
	if len(e.lines) == 0 {
		fail("no lines")
	}
	c := e.Cursor()
	if c.Row < 0 || c.Row >= len(e.lines) {
		fail("cursor row %d outside %d lines", c.Row, len(e.lines))
	}
	limit := len(e.lines[c.Row])
	if e.Mode() != Insert {
		limit = max(limit-1, 0)
	}
	if c.Col < 0 || c.Col > limit {
		fail("cursor col %d outside line of %d (mode %v)", c.Col, len(e.lines[c.Row]), e.Mode())
	}
}

// TestRandomKeys throws random keys at the editor: it must never crash, the
// cursor must stay in the text, and undoing everything must bring back the
// start text exactly.
func TestRandomKeys(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for round := 0; round < 4000; round++ {
		text := fuzzTexts[r.Intn(len(fuzzTexts))]
		keys := randomKeys(r, 1+r.Intn(30))
		e := New(text, Normal)
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("panic on %q with keys %q: %v", text, strings.Join(keys, " "), p)
				}
			}()
			for _, k := range keys {
				e.Key(k)
				checkInvariants(t, e, keys)
			}
			e.Key("esc")
			e.Key("esc")
			for i := 0; i < 200 && len(e.undo) > 0; i++ {
				e.Key("u")
			}
		}()
		if e.Text() != text {
			t.Fatalf("undoing everything should give back %q, got %q (keys %q)", text, e.Text(), strings.Join(keys, " "))
		}
	}
}

// TestRandomAgainstNvim runs random sequences in nvim too and compares.
// Undo is left out (its cursor rules are nvim-specific) and so is a bare
// "g" (nvim has many g commands we don't).
func TestRandomAgainstNvim(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not installed")
	}
	var keys []string
	for _, k := range fuzzKeys {
		switch k {
		case "u", "ctrl+r", "g", "q", "z", "Q", "!", "X", "-", "t", " ", "delete":
			continue
		}
		keys = append(keys, k)
	}
	r := rand.New(rand.NewSource(7))
	fails := 0
	for round := 0; round < 300 && fails < 15; round++ {
		text := fuzzTexts[r.Intn(len(fuzzTexts))]
		ks := make([]string, 1+r.Intn(12))
		for i := range ks {
			ks[i] = keys[r.Intn(len(keys))]
		}
		if opThenV(ks) {
			continue // forcing an operator charwise / linewise (dv, dV) isn't supported
		}
		c := tcase{name: fmt.Sprint(round), text: text, keys: ks, reg: "R"}
		want := runNvim(t, nvim, c)
		got := runOurs(c)
		if got != want {
			fails++
			t.Errorf("keys %q on %q\n  nvim: %q cursor %v\n  ours: %q cursor %v", strings.Join(ks, " "), text, want.text, want.cur, got.text, got.cur)
		}
	}
}

func opThenV(ks []string) bool {
	for i := 1; i < len(ks); i++ {
		if ks[i] != "v" && ks[i] != "V" {
			continue
		}
		j := i - 1
		for j > 0 && len(ks[j]) == 1 && ks[j][0] >= '0' && ks[j][0] <= '9' {
			j-- // d3v
		}
		if len(ks[j]) == 1 && strings.Contains("dcy<>", ks[j]) {
			return true
		}
	}
	return false
}
