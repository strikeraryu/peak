package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"peak/internal/session"
)

func hintText(m *reviewModel) string { return ansi.Strip(m.renderHints()) }

// TestNavigation walks the main keys in every focus.
func TestNavigation(t *testing.T) {
	m := testModel(t, 220, 50)
	m.toast = ""
	m.sess.Comments = nil
	for i := 0; i < 3; i++ {
		m.sess.Comments = append(m.sess.Comments, &session.Comment{ID: m.sess.NewID("c"), Path: "pkg/cmd/attestation/verify/verify.go", Line: 130, Side: "RIGHT", Body: "**bold** and `code`", Status: session.CSuggested})
	}
	m.afterCommentsChanged()
	m.showExplorer, m.showAgent = true, true

	// Panels: tab wraps, h/l stop at the edges.
	m.focus = paneExplorer
	key(m, "h")
	if m.focus != paneExplorer {
		t.Fatal("h at the left edge should stay")
	}
	key(m, "tab", "tab")
	if m.focus != paneAgent {
		t.Fatal("tab should go explorer → diff → agent")
	}
	key(m, "l")
	if m.focus != paneAgent {
		t.Fatal("l at the right edge should stay")
	}
	key(m, "tab")
	if m.focus != paneExplorer {
		t.Fatal("tab should wrap")
	}

	// Explorer: j/k move, l opens a file and focuses the diff.
	m.expCursor = 0
	key(m, "j", "j", "j")
	if m.expCursor != 3 {
		t.Fatalf("explorer j: %d", m.expCursor)
	}
	if !strings.Contains(hintText(m), "j/k move") {
		t.Fatalf("explorer hint: %s", hintText(m))
	}

	// Diff: ] next file, j moves, esc cancels visual.
	m.focus, m.view = paneStream, viewStream
	c0 := m.cursor
	key(m, "]")
	if m.cursor == c0 {
		t.Fatal("] should move to the next file")
	}
	key(m, "v")
	if !strings.Contains(hintText(m), "ask about range") {
		t.Fatalf("visual hint: %s", hintText(m))
	}
	key(m, "esc")
	if m.visual >= 0 {
		t.Fatal("esc should cancel the selection")
	}

	// A opens and focuses the chat; esc leaves; A from the chat hides it.
	key(m, "A")
	if m.focus != paneAgent || m.tab != tabChat || !m.showAgent {
		t.Fatal("A should open and focus the chat")
	}
	key(m, "esc")
	if m.focus != paneStream {
		t.Fatal("esc in the panel should go back to the diff")
	}
	key(m, "A", "A")
	if m.showAgent {
		t.Fatal("A in the chat should hide the panel")
	}

	// c opens comments; j/k, enter keeps focus; esc goes back.
	key(m, "c", "j")
	if m.focus != paneAgent || m.tab != tabComments || m.commentSel != 1 {
		t.Fatalf("comments: focus %v tab %v sel %d", m.focus, m.tab, m.commentSel)
	}
	key(m, "enter")
	if m.focus != paneAgent {
		t.Fatal("enter should show the comment in the diff but keep you in the list")
	}
	if fi := m.cursorFile(); fi < 0 || m.files[fi].Path() != "pkg/cmd/attestation/verify/verify.go" {
		t.Fatal("enter should move the diff to the comment")
	}
	if h := hintText(m); !strings.Contains(h, "j/k comment") || !strings.Contains(h, "show in diff") {
		t.Fatalf("comments hint: %s", h)
	}
	key(m, "esc")
	if m.focus != paneStream {
		t.Fatal("esc should leave the comments list")
	}

	// Filters on/off.
	before := m.data.stats.filtered.files
	key(m, "H")
	if !m.sess.Filters.Off || m.data.stats.filtered.files <= before {
		t.Fatalf("H should show every file: %d → %d", before, m.data.stats.filtered.files)
	}
	key(m, "H")
	if m.sess.Filters.Off || m.data.stats.filtered.files != before {
		t.Fatal("H again should turn filters back on")
	}

	// Inline comment boxes render markdown.
	out := ansi.Strip(strings.Join(m.viewLines(), "\n"))
	if strings.Contains(out, "**bold**") {
		t.Fatal("comment markdown should be rendered, not shown raw")
	}

	// Clicking the Comments tab title switches tabs.
	m.showAgent, m.tab = true, tabChat
	m.viewLines()
	x := m.width - m.agentW() + 3 + width(strings.SplitN(m.agentTitle(), " Comments", 2)[0]) + 3
	m.handleMouse(mouseClick(x, m.headerH()))
	if m.tab != tabComments {
		t.Fatal("clicking 'Comments' should switch tabs")
	}
}

func mouseClick(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
}
