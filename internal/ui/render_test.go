package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

func testModel(t *testing.T, w, h int) *reviewModel {
	t.Helper()
	b, err := os.ReadFile("../diff/testdata/cli-9000.diff")
	if err != nil {
		t.Fatal(err)
	}
	files, err := diff.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PEAK_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	cfg := config.Default()
	s := session.New(t.TempDir(), "cli/cli", 9000)
	s.Title = "proof of concept for flag-level disable auth check"
	s.Author = "andyfeller"
	s.BaseRef, s.HeadRef = "trunk", "andyfeller/flag-level-disableauth"
	s.Agent = "claude"
	s.RepoAccess = true
	s.Filters.Presets["tests"] = true
	s.Comments = []*session.Comment{{
		ID: "c1", Path: "pkg/cmdutil/auth_check.go", Line: 30, Side: "RIGHT",
		Body: "This loop walks every flag on each call. Is that a problem for commands with many flags?", Status: session.CSuggested, Source: "review", Severity: "minor",
	}}
	s.Chat.Turns = []*session.Turn{
		{ID: "t1", Kind: session.KReview, Ref: &session.Ref{Kind: "pr"}, Question: "Give me an overview of this PR", Answer: "## Overview\nAdds flag-level auth opt-out.\n\n## Findings\n1. `verify.go:130` minor: nil flag", Status: session.TDone},
		{ID: "t2", Kind: session.KChat, Ref: &session.Ref{Kind: "file", Path: "pkg/cmdutil/auth_check.go", Start: 21, End: 27, Side: "RIGHT"}, Question: "Explain this change", Answer: "It adds **DisableAuthCheckFlag** so single flags can skip auth.\n\n- `verify --bundle` works offline", Status: session.TDone},
	}
	m := newReviewModel(cfg, s, files, false)
	m.resize(w, h)
	return m
}

func checkWidth(t *testing.T, name string, lines []string, w, h int) {
	t.Helper()
	if len(lines) > h {
		t.Errorf("%s: %d lines > height %d", name, len(lines), h)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%s: line %d is %d wide (> %d): %q", name, i, lw, w, ansi.Strip(l))
		}
	}
}

func dump(t *testing.T, name string, lines []string) {
	dir := os.Getenv("PEAK_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(ansi.Strip(l) + "\n")
	}
	_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(b.String()), 0o644)
}

func key(m *reviewModel, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m.handleKey(msg)
	}
}

func TestRenderScreens(t *testing.T) {
	for _, size := range [][2]int{{200, 50}, {120, 40}, {80, 24}} {
		w, h := size[0], size[1]
		m := testModel(t, w, h)
		name := func(s string) string { return s + "-" + itoa(w) }

		lines := m.viewLines()
		checkWidth(t, name("stream"), lines, w, h)
		dump(t, name("stream"), lines)

		// Stats: tests filter hides the two _test.go files.
		if m.data.stats.all.files != 4 || m.data.stats.filtered.files != 2 || m.data.stats.toReview.files != 2 {
			t.Fatalf("stats: %+v", m.data.stats)
		}

		// Mark the first file reviewed: it moves to the Reviewed section and
		// the cursor lands on the next file to review.
		first := m.cursorFile()
		key(m, "r")
		if m.sess.State(m.files[first].Path()) != session.Reviewed {
			t.Fatal("r should mark reviewed")
		}
		if m.data.stats.reviewed.files != 1 || m.data.stats.toReview.files != 1 {
			t.Fatalf("after r: %+v", m.data.stats)
		}
		if m.cursorFile() == first {
			t.Fatal("cursor should move to the next file to review")
		}
		lines = m.viewLines()
		checkWidth(t, name("reviewed"), lines, w, h)
		dump(t, name("reviewed"), lines)

		// Layout toggle and unified view.
		key(m, "d")
		lines = m.viewLines()
		checkWidth(t, name("layout"), lines, w, h)
		dump(t, name("layout"), lines)

		// Focus on a file, then widen.
		key(m, "f")
		if m.sess.Scope().Kind != "file" {
			t.Fatal("f should focus the file")
		}
		lines = m.viewLines()
		checkWidth(t, name("focus"), lines, w, h)
		dump(t, name("focus"), lines)
		key(m, "esc")
		if m.sess.Scope().Kind != "pr" {
			t.Fatal("esc should widen to PR")
		}

		// Summary page.
		key(m, "1")
		lines = m.viewLines()
		checkWidth(t, name("summary"), lines, w, h)
		dump(t, name("summary"), lines)
		key(m, "2")

		// Overlays.
		for _, ov := range []struct{ k, n string }{{"a", "ask"}, {"F", "filters"}, {"?", "help"}} {
			key(m, ov.k)
			if m.overlay == nil {
				t.Fatalf("%s overlay did not open", ov.n)
			}
			lines = m.viewLines()
			checkWidth(t, name(ov.n), lines, w, h)
			dump(t, name(ov.n), lines)
			key(m, "esc")
			if m.overlay != nil {
				t.Fatalf("%s overlay did not close", ov.n)
			}
		}

		// Comments tab, approve, and the comment box in the stream.
		key(m, "S")
		if m.tab != tabComments || m.focus != paneAgent {
			t.Fatal("S should open the comments tab")
		}
		key(m, "y")
		if m.sess.Comments[0].Status != session.CApproved {
			t.Fatalf("y should approve, got %s", m.sess.Comments[0].Status)
		}
		lines = m.viewLines()
		checkWidth(t, name("comments"), lines, w, h)
		dump(t, name("comments"), lines)

		// Show the hidden test files.
		key(m, "tab", "F", "h", "esc")
		if !m.sess.Filters.ShowHidden {
			t.Fatal("h in filters should show hidden files")
		}
		lines = m.viewLines()
		checkWidth(t, name("hidden"), lines, w, h)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestApplyExpansion(t *testing.T) {
	hunks := []diff.Hunk{
		{OldStart: 10, OldCount: 3, NewStart: 10, NewCount: 4, Lines: []diff.Line{
			{Kind: diff.Context, Text: "j", OldNo: 10, NewNo: 10},
			{Kind: diff.Add, Text: "new", NewNo: 11},
			{Kind: diff.Context, Text: "k", OldNo: 11, NewNo: 12},
			{Kind: diff.Context, Text: "l", OldNo: 12, NewNo: 13},
		}},
	}
	content := make([]string, 30)
	for i := range content {
		content[i] = "line" + itoa(i+1)
	}
	out := applyExpansion(hunks, map[int]grow{0: {up: 3, down: 3}}, content)
	ls := out[0].Lines
	if len(ls) != 4+3+3 {
		t.Fatalf("want 10 lines, got %d", len(ls))
	}
	if ls[0].NewNo != 7 || ls[0].OldNo != 7 || !ls[0].Extra || ls[0].Text != "line7" {
		t.Fatalf("above: %+v", ls[0])
	}
	last := ls[len(ls)-1]
	if last.NewNo != 16 || last.OldNo != 15 || last.Text != "line16" {
		t.Fatalf("below (old side shifted by the addition): %+v", last)
	}
}

func TestWrapText(t *testing.T) {
	in := "The first user is `--bundle`/`-b` on `gh attestation verify`, so verifying works.\n\n  indented line that is long enough to wrap around"
	for _, w := range []int{10, 20, 37, 80} {
		for _, l := range wrapText(in, w) {
			if ansi.StringWidth(l) > w {
				t.Fatalf("w=%d: %q too wide", w, l)
			}
		}
	}
	got := wrapText("aaa bbb ccc", 7)
	if len(got) != 2 || got[0] != "aaa bbb" || got[1] != "ccc" {
		t.Fatalf("%q", got)
	}
	if got := wrapText("abcdefghij", 4); len(got) != 3 || got[0] != "abcd" {
		t.Fatalf("hard wrap: %q", got)
	}
}
