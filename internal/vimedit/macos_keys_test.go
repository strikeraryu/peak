package vimedit

import "testing"

// Keys from macOS text fields, which vim doesn't have (or uses for other
// things): checked here, not against nvim.
func TestMacOSInsertKeys(t *testing.T) {
	run := func(text string, keys ...string) *Editor {
		e := New(text, Insert)
		for _, k := range keys {
			e.Key(k)
		}
		return e
	}
	// option+backspace deletes a word, and doesn't stop where typing began.
	if e := run("foo", " ", "b", "a", "r", "alt+backspace", "alt+backspace"); e.Text() != "" {
		t.Fatalf("alt+backspace ×2: %q", e.Text())
	}
	if e := run("foo.bar()", "alt+backspace"); e.Text() != "foo.bar" {
		t.Fatalf("alt+backspace on punctuation: %q", e.Text())
	}
	if e := run("ab\ncd", "ctrl+a", "alt+backspace"); e.Text() != "abcd" || e.Cursor() != (Pos{0, 2}) {
		t.Fatalf("alt+backspace at line start joins: %q %v", e.Text(), e.Cursor())
	}
	// ctrl+a / ctrl+e: start / end of the line.
	e := run("  hello world", "ctrl+a")
	if e.Cursor() != (Pos{0, 0}) {
		t.Fatalf("ctrl+a: %v", e.Cursor())
	}
	e.Key("x")
	e.Key("ctrl+e")
	e.Key("!")
	if e.Text() != "x  hello world!" {
		t.Fatalf("ctrl+a / ctrl+e: %q", e.Text())
	}
}
