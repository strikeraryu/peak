package ui

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/session"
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

	// Explorer: j/k move.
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

	// A opens and focuses the chat; esc stays (it only stops the agent);
	// A from the chat hides it.
	key(m, "A")
	if m.focus != paneAgent || m.tab != tabChat || !m.showAgent {
		t.Fatal("A should open and focus the chat")
	}
	key(m, "esc")
	if m.focus != paneAgent {
		t.Fatal("idle esc in the Agent chat should do nothing")
	}
	key(m, "A")
	if m.showAgent {
		t.Fatal("A in the chat should hide the panel")
	}

	// S opens Staged Comments; j/k, enter keeps focus; esc goes back.
	key(m, "S", "j")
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
	key(m, "X")
	if !m.sess.Filters.Off || m.data.stats.filtered.files <= before {
		t.Fatalf("x should show every file: %d → %d", before, m.data.stats.filtered.files)
	}
	key(m, "X")
	if m.sess.Filters.Off || m.data.stats.filtered.files != before {
		t.Fatal("x again should turn filters back on")
	}

	// Inline comment boxes render markdown.
	out := ansi.Strip(strings.Join(m.viewLines(), "\n"))
	if strings.Contains(out, "**bold**") {
		t.Fatal("comment markdown should be rendered, not shown raw")
	}

	// Clicking the Comments tab title switches tabs.
	m.showAgent, m.tab = true, tabChat
	m.viewLines()
	x := m.width - m.agentW() + 3 + width(strings.SplitN(ansi.Strip(m.agentTitle(false)), " Comments", 2)[0]) + 3
	m.handleMouse(mouseClick(x, m.headerH()))
	if m.tab != tabComments {
		t.Fatal("clicking 'Comments' should switch tabs")
	}
}

func mouseClick(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
}

func TestMarkReviewedStaysPut(t *testing.T) {
	m := testModel(t, 220, 50)
	m.view, m.focus = viewStream, paneStream
	m.sess.Filters.Off = true // all 4 files in To review
	m.invalidate()
	first := m.cursorFile()
	sec := m.sectionOf(first)
	key(m, "r")
	if m.sess.State(m.files[first].Path()) != session.Reviewed {
		t.Fatal("r should mark the file reviewed")
	}
	if fi := m.cursorFile(); fi == first || m.sectionOf(fi) != sec {
		t.Fatalf("cursor should move on to the next file to review, not follow the file to Reviewed (at %d, section %d)", fi, m.sectionOf(fi))
	}

	// In the explorer the cursor goes on to the next file, even when the
	// folder it was in empties and the rows above it change.
	m.focus = paneExplorer
	for i, r := range m.erows {
		if r.kind == eFile {
			m.expCursor = i
			break
		}
	}
	at := func() string {
		r := m.erows[m.expCursor]
		if r.node == nil {
			return fmt.Sprintf("section %d", r.sec)
		}
		return r.node.path
	}
	moved := at()
	want := ""
	for i := m.expCursor + 1; i < len(m.erows); i++ {
		if m.erows[i].kind == eFile {
			want = m.erows[i].node.path
			break
		}
	}
	key(m, "r")
	if got := at(); got != want {
		t.Fatalf("after r on %s the explorer cursor should be on %s, is on %s", moved, want, got)
	}
}

func TestBlurredShowsClue(t *testing.T) {
	m := testModel(t, 200, 50)
	status := func() string { return ansi.Strip(m.renderStatus()) }
	m.update(tea.BlurMsg{})
	if !strings.Contains(status(), "○ peak") || strings.Contains(status(), "focused") {
		t.Fatal("blurred pane should show an open circle:", status())
	}
	m.update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: 50, Y: 20})
	if !m.blurred {
		t.Fatal("scrolling an unfocused pane shouldn't focus it")
	}
	m.update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 50, Y: 20})
	if m.blurred || !strings.Contains(status(), "● peak") {
		t.Fatal("a click should focus the pane:", status())
	}
	m.update(tea.BlurMsg{})
	m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if m.blurred {
		t.Fatal("a key press means the pane has focus")
	}
	m.update(tea.BlurMsg{})
	m.update(tea.FocusMsg{})
	if m.blurred {
		t.Fatal("focus event should clear it")
	}
}

func TestToastKeepsHints(t *testing.T) {
	m := testModel(t, 200, 50)
	m.flash("refreshed · 3 files changed")
	lines := m.viewLines()
	if len(lines) != 50 {
		t.Fatalf("layout changed: %d lines", len(lines))
	}
	above, hints := ansi.Strip(lines[len(lines)-3]), ansi.Strip(lines[len(lines)-2])
	if !strings.Contains(above, "✓ refreshed · 3 files changed") {
		t.Fatalf("message should sit just above the hints: %q", above)
	}
	if strings.Contains(hints, "refreshed") || !strings.Contains(hints, "help") {
		t.Fatalf("hints should stay: %q", hints)
	}
	m.toastAt = m.toastAt.Add(-10 * time.Second)
	if strings.Contains(ansi.Strip(strings.Join(m.viewLines(), "\n")), "refreshed") {
		t.Fatal("message should go away")
	}
}

func TestPanelTitlesHighlightKeys(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	m := testModel(t, 200, 50)
	m.showAgent = true
	top := m.viewLines()[m.headerH()]
	plain := ansi.Strip(top)
	for _, w := range []string{"Explore", "Agent", "Staged Comments"} {
		if !strings.Contains(plain, w) {
			t.Fatalf("missing %q in %q", w, plain)
		}
	}
	for _, letter := range []string{"E", "A", "S"} {
		if !strings.Contains(top, sTitleKey.Render(letter)) {
			t.Fatalf("%s should be highlighted", letter)
		}
	}
	// S toggles the comments tab; P is submit now.
	key(m, "S")
	if m.tab != tabComments || m.focus != paneAgent {
		t.Fatal("S should open Staged Comments")
	}
	key(m, "S")
	if m.focus != paneStream {
		t.Fatal("S again should go back to the diff")
	}
}

func TestFoldAllFolders(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showExplorer, m.showAgent = true, false
	m.focus = paneExplorer
	open := len(m.erows)
	file := -1
	for i, r := range m.erows {
		if r.kind == eFile && r.depth > 0 {
			file = i
		}
	}
	if file < 0 {
		t.Fatal("test data needs a nested file")
	}
	m.expCursor = file
	path := m.erows[file].node.path

	// z on a file folds its folder and moves there; z again unfolds it.
	key(m, "z")
	if r := m.erows[m.expCursor]; r.kind != eDir || !strings.HasPrefix(path, r.node.path+"/") || len(m.erows) >= open {
		t.Fatalf("z on a file should fold its folder: %+v", r)
	}
	if m.maximized {
		t.Fatal("z in Explore folds, it shouldn't maximize")
	}
	key(m, "z")
	if len(m.erows) != open {
		t.Fatal("z on a folded folder should unfold it")
	}

	// Z folds everything, Z again unfolds everything.
	m.expCursor = file
	key(m, "Z")
	for _, r := range m.erows {
		if r.kind == eFile && r.depth > 0 {
			t.Fatal("no nested file should be visible after Z")
		}
	}
	if r := m.erows[m.expCursor]; r.kind != eDir || r.depth != 0 || !strings.HasPrefix(path, r.node.path+"/") {
		t.Fatalf("cursor should be on the top folder holding the file, got %+v", r)
	}
	key(m, "Z")
	if len(m.erows) != open {
		t.Fatalf("Z again should unfold everything: %d rows, want %d", len(m.erows), open)
	}

	// h/l now just move between panels.
	key(m, "l")
	if m.focus != paneStream {
		t.Fatal("l in Explore should move to the diff")
	}
}

func TestPanelKeysFocusFirst(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showExplorer, m.showAgent = true, true
	m.focus = paneStream
	// Shown but not focused: E focuses it, E again hides it.
	key(m, "E")
	if !m.showExplorer || m.focus != paneExplorer {
		t.Fatal("E should focus Explore first")
	}
	key(m, "E")
	if m.showExplorer || m.focus != paneStream {
		t.Fatal("E in Explore should hide it")
	}
	// Hidden: E shows and focuses it.
	key(m, "E")
	if !m.showExplorer || m.focus != paneExplorer {
		t.Fatal("E should show and focus a hidden Explore")
	}
	// Same for A, from Explore.
	key(m, "A")
	if !m.showAgent || m.focus != paneAgent || m.tab != tabChat {
		t.Fatal("A should focus the Agent chat first")
	}
	key(m, "A")
	if m.showAgent || m.focus != paneStream {
		t.Fatal("A in the chat should hide it")
	}
	// From Staged Comments, A goes to the Agent tab instead of hiding.
	key(m, "S", "A")
	if !m.showAgent || m.tab != tabChat || m.focus != paneAgent {
		t.Fatal("A from Staged Comments should switch to the Agent chat")
	}
}

func TestUndoReviewed(t *testing.T) {
	m := testModel(t, 200, 50)
	m.focus, m.view = paneStream, viewStream
	toReview := append([]int{}, m.data.sections[secToReview]...)
	if len(toReview) < 2 {
		t.Fatal("test data needs two files to review")
	}
	a, b := m.files[toReview[0]].Path(), m.files[toReview[1]].Path()
	m.cursor = m.rowOfFile(toReview[0])
	start := m.cursor
	key(m, "r") // a reviewed; cursor moves on to b
	key(m, "r") // b reviewed
	if m.sess.State(a) != session.Reviewed || m.sess.State(b) != session.Reviewed {
		t.Fatal("both should be reviewed")
	}
	key(m, "u")
	if m.sess.State(b) == session.Reviewed || m.sess.State(a) != session.Reviewed {
		t.Fatal("first u should undo only the last one")
	}
	key(m, "u")
	if m.sess.State(a) == session.Reviewed {
		t.Fatal("second u should undo the one before")
	}
	if m.cursor != start {
		t.Fatalf("cursor should be back where the first r was pressed: %d, want %d", m.cursor, start)
	}
	key(m, "u")
	if !strings.Contains(m.toast, "nothing to undo") {
		t.Fatalf("with nothing left: %q", m.toast)
	}
	// Un-marking with r is undone too.
	m.cursor = m.rowOfFile(toReview[0])
	key(m, "r")
	m.cursor = m.rowOfFile(m.fileIndex(a))
	key(m, "r", "u")
	if m.sess.State(a) != session.Reviewed {
		t.Fatal("u should undo un-marking as well")
	}
}

func TestUIStateSurvivesReopen(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showExplorer, m.showAgent = true, true
	m.focus = paneExplorer
	key(m, "Z")                                                  // fold every folder in Explore
	key(m, "S")                                                  // Staged Comments tab, focused
	m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("E")}) // Explore focused
	m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("E")}) // Explore hidden (saved right away)
	if m.sess.UI.Explorer || !m.sess.UI.Saved {
		t.Fatalf("hiding Explore should be stored at once: %+v", m.sess.UI)
	}
	m.save()
	folded := len(m.sess.UI.Collapsed)
	if folded == 0 {
		t.Fatal("folded folders should be stored")
	}

	s, err := session.Load(m.sess.Path())
	if err != nil {
		t.Fatal(err)
	}
	m2 := newReviewModel(m.cfg, s, m.files, false)
	m2.resize(80, 30) // narrow: would normally hide the Agent panel
	if m2.showExplorer || !m2.showAgent || m2.tab != tabComments || m2.focus != m.focus {
		t.Fatalf("panels not restored: explore %v agent %v tab %v focus %v", m2.showExplorer, m2.showAgent, m2.tab, m2.focus)
	}
	n := 0
	for _, v := range m2.collapsed {
		if v {
			n++
		}
	}
	if n != folded {
		t.Fatalf("folded folders: %d, want %d", n, folded)
	}
}

func TestWatchKey(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showExplorer = true
	m.focus, m.view = paneStream, viewStream
	fi := m.data.sections[secToReview][0]
	p := m.files[fi].Path()
	m.cursor = m.rowOfFile(fi)
	key(m, "w")
	if m.sess.State(p) != session.Watch || m.sectionOf(fi) != secWatch {
		t.Fatalf("w should move %s to Watch", p)
	}
	m.buildExplorer()
	found := false
	for i := range m.erows {
		if strings.Contains(ansi.Strip(m.renderERow(i, 40, -1)), "WATCH (1)") {
			found = true
		}
	}
	if !found {
		t.Fatal("Explore should show a WATCH (1) section")
	}
	m.cursor = m.rowOfFile(fi)
	key(m, "w")
	if m.sess.State(p) != session.Unreviewed {
		t.Fatal("w again should move it back to To review")
	}
	key(m, "u")
	if m.sess.State(p) != session.Watch {
		t.Fatal("u should undo the w")
	}
	m.cursor = m.rowOfFile(fi)
	key(m, "r")
	if m.sess.State(p) != session.Reviewed {
		t.Fatal("r on a Watch file should mark it reviewed")
	}
}

func TestDiffKey(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	m := testModel(t, 200, 50)
	m.showExplorer, m.showAgent = true, true
	m.view = viewStream
	m.focus = paneExplorer
	key(m, "D")
	if m.focus != paneStream || m.maximized {
		t.Fatal("D should focus the Diff panel")
	}
	key(m, "D")
	if !m.maximized {
		t.Fatal("D in the Diff should maximize it")
	}
	key(m, "D")
	if m.maximized {
		t.Fatal("D again should restore it")
	}
	m.focus = paneAgent
	key(m, "D")
	if m.focus != paneStream {
		t.Fatal("D from the Agent panel should go to the Diff")
	}
	title := m.streamTitle(true)
	if !strings.HasPrefix(ansi.Strip(title), "Diff 1 │ Commits 2 │ Assist Summary 3") {
		t.Fatalf("title: %q", ansi.Strip(title))
	}
	if !strings.Contains(title, sTitleKey.Render("D")) {
		t.Fatal("the D in Diff should be highlighted")
	}
}

func TestFileHeaderStaysPinned(t *testing.T) {
	m := testModel(t, 160, 30)
	m.focus = paneStream
	// Find a file with enough rows to scroll into its middle.
	first := -1
	for i, r := range m.rows {
		if r.kind == rFile {
			first = i
			break
		}
	}
	if first < 0 {
		t.Fatal("test data needs a file")
	}
	fi := m.rows[first].file
	end := first + 1
	for end < len(m.rows) && m.rows[end].kind != rFile && m.rows[end].kind != rSection {
		end++
	}
	if end-first < 8 {
		t.Skip("first file too short to scroll into")
	}
	path := m.files[fi].Path()
	m.top, m.cursor = first+4, first+6
	lines := m.renderStream(150, 20)
	if !strings.Contains(ansi.Strip(lines[0]), path) {
		t.Fatalf("scrolled into %s: its header should be pinned on top: %q", path, ansi.Strip(lines[0]))
	}
	// At the header itself, nothing extra is pinned.
	m.top = first
	if fi2 := m.pinnedFile(); fi2 != -1 {
		t.Fatalf("header visible: no pin, got %d", fi2)
	}
	// The cursor is never hidden under the pinned header.
	m.top, m.cursor = first+4, first+4
	m.ensureVisible()
	if m.cursor == m.top && m.pinnedFile() >= 0 {
		t.Fatal("cursor under the pinned header")
	}
}

func TestExplorerCursorAfterReview(t *testing.T) {
	setup := func() *reviewModel {
		m := testModel(t, 220, 50)
		m.sess.Filters.Off = true
		m.invalidate()
		m.focus = paneExplorer
		return m
	}
	rowOf := func(m *reviewModel, kind expKind, path string) int {
		for i, r := range m.erows {
			if r.kind == kind && r.sec == secToReview && r.node.path == path {
				return i
			}
		}
		t.Fatalf("no row %s", path)
		return -1
	}
	at := func(m *reviewModel) string {
		r := m.erows[m.expCursor]
		if r.node == nil {
			return fmt.Sprintf("section %d", r.sec)
		}
		return r.node.path
	}
	files := func(m *reviewModel) []string {
		var out []string
		for _, r := range m.erows {
			if r.kind == eFile && r.sec == secToReview {
				out = append(out, r.node.path)
			}
		}
		return out
	}

	t.Run("last file goes back to the one before", func(t *testing.T) {
		m := setup()
		fs := files(m)
		m.expCursor = rowOf(m, eFile, fs[len(fs)-1])
		key(m, "r")
		if got := at(m); got != fs[len(fs)-2] {
			t.Fatalf("on %s, want %s", got, fs[len(fs)-2])
		}
	})
	t.Run("r on a folder goes to the next file", func(t *testing.T) {
		m := setup()
		fs := files(m)
		dir := m.erows[rowOf(m, eFile, fs[0])-1].node.path // the first file's folder
		var next string
		for _, f := range fs {
			if !strings.HasPrefix(f, dir+"/") {
				next = f
				break
			}
		}
		m.expCursor = rowOf(m, eDir, dir)
		key(m, "r")
		if got := at(m); got != next {
			t.Fatalf("on %s, want %s", got, next)
		}
	})
	t.Run("a collapsed folder is the next item", func(t *testing.T) {
		m := setup()
		m.collapsed[collapseKey(secToReview, "pkg/cmdutil")] = true
		m.buildExplorer()
		m.expCursor = rowOf(m, eDir, "pkg/cmdutil") - 1 // the file just above it
		if m.erows[m.expCursor].kind != eFile {
			t.Fatal("setup: expected a file above the folder")
		}
		key(m, "r")
		if got := at(m); got != "pkg/cmdutil" {
			t.Fatalf("on %s, want the collapsed pkg/cmdutil", got)
		}
	})
	t.Run("u puts the cursor back", func(t *testing.T) {
		m := setup()
		fs := files(m)
		m.expCursor = rowOf(m, eFile, fs[0])
		key(m, "r")
		key(m, "u")
		if got := at(m); got != fs[0] {
			t.Fatalf("after u on %s, want %s", got, fs[0])
		}
	})
}
