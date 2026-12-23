package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"peak/internal/agent"
	"peak/internal/session"
)

// finish fakes the agent replying to the running message.
func finish(m *reviewModel, text, sessionID string) {
	id := m.run.id
	m.update(turnDoneMsg{id: id, res: agent.Result{Text: text, SessionID: sessionID}, resumed: m.sess.Chat.SessionID != ""})
}

func TestSingleChatFlow(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	m.startOpening()
	m.update(tickMsg{}) // pump
	if m.run == nil || m.sess.Chat.Turns[0].Kind != session.KReview {
		t.Fatal("opening review should start first")
	}

	// Ask with a reference while the opening review is still running: it waits.
	key(m, "]", "a")
	ask, ok := m.overlay.(*askOverlay)
	if !ok {
		t.Fatal("a should open the ask box")
	}
	if ask.refs[0].Kind != "file" || ask.refs[0].Start == 0 && ask.refs[0].Path == "" {
		t.Fatalf("first ref should point at the file/line under the cursor: %+v", ask.refs[0])
	}
	if last := ask.refs[len(ask.refs)-1]; last.Kind != "pr" {
		t.Fatal("PR should always be offered")
	}
	key(m, "1")
	if len(m.sess.Chat.Turns) != 2 || m.sess.Chat.Turns[1].Status != session.TQueued {
		t.Fatal("second message should wait for the first")
	}

	// Opening finishes; its session id is kept and the next message starts.
	finish(m, "## Overview\nok\n## Findings\n1. verify.go:130", "sess-1")
	if m.sess.Chat.SessionID != "sess-1" || m.sess.Chat.Turns[0].Status != session.TDone {
		t.Fatal("opening should finish and keep the agent session id")
	}
	if m.run == nil || m.run.id != m.sess.Chat.Turns[1].ID {
		t.Fatal("queued message should start next")
	}
	if p := m.promptFor(m.sess.Chat.Turns[1]); len(p) > 2000 {
		t.Fatal("follow-ups should be short: the agent session already has the PR")
	}
	finish(m, "It adds a flag-level opt-out.", "sess-1")

	// Normal chat: i, type, enter.
	key(m, "i")
	if !m.typing {
		t.Fatal("i should focus the chat input")
	}
	for _, r := range "and the tests?" {
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	last := m.sess.Chat.Turns[len(m.sess.Chat.Turns)-1]
	if last.Question != "and the tests?" || last.Ref != nil {
		t.Fatalf("typed message: %+v", last)
	}
	m.update(tickMsg{})
	finish(m, "Tests cover both paths.", "sess-1")
	key(m, "esc")

	// C turns the latest answer into comments, in the same conversation.
	key(m, "C")
	m.update(tickMsg{})
	ct := m.runningTurn()
	if ct == nil || ct.Kind != session.KComments || ct.TargetID != last.ID {
		t.Fatal("C should ask for comments from the latest answer")
	}
	before := len(m.sess.Comments)
	finish(m, `{"comments":[{"path":"pkg/cmd/attestation/verify/verify.go","line":130,"side":"RIGHT","severity":"minor","body":"Guard against a nil flag."}]}`, "sess-1")
	if len(m.sess.Comments) != before+1 || m.sess.Comments[before].Error != "" {
		t.Fatalf("comment should be added at a valid line: %+v", m.sess.Comments)
	}

	lines := m.viewLines()
	checkWidth(t, "chat", lines, 200, 50)
	dump(t, "chat-200", lines)
}

func TestResumeFailureRestarts(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.SessionID = "gone"
	m.ask(&session.Ref{Kind: "pr"}, "hello?")
	m.update(tickMsg{})
	id := m.run.id
	m.update(turnDoneMsg{id: id, err: errString("No conversation found"), resumed: true})
	if m.run == nil || m.sess.Chat.SessionID != "" {
		t.Fatal("a failed resume should restart in a new agent session")
	}
	finish(m, "hi", "new-sess")
	if m.sess.Turn(id).Status != session.TDone || m.sess.Chat.SessionID != "new-sess" {
		t.Fatal("restarted message should finish in the new session")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestChatSelectionAndSpinner(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	m.enqueue(session.KChat, nil, "what does verify do?", "")
	m.update(tickMsg{})
	finish(m, "Line one of the answer.\n\nLine two of the answer.", "s")
	m.viewLines()
	if m.chatAreaH == 0 || len(m.chatPlain) == 0 {
		t.Fatal("chat geometry should be recorded")
	}
	// Find the screen rows of the two answer lines and drag across them.
	first, last := -1, -1
	for i, l := range m.chatPlain {
		if strings.Contains(l, "Line one") && first < 0 {
			first = i
		}
		if strings.Contains(l, "Line two") {
			last = i
		}
	}
	if first < 0 || last < 0 {
		t.Fatalf("answer not in chat: %q", m.chatPlain)
	}
	y0, y1 := m.chatBodyY+first-m.chatScroll, m.chatBodyY+last-m.chatScroll
	m.update(tea.MouseMsg{X: m.chatBodyX, Y: y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.update(tea.MouseMsg{X: m.chatBodyX + 150, Y: y1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	got := m.selectedChatText()
	if got != "Line one of the answer.\n\nLine two of the answer." {
		t.Fatalf("selection = %q", got)
	}
	m.cfg.ClipboardCmd = "cat >/dev/null"
	m.update(tea.MouseMsg{X: m.chatBodyX + 150, Y: y1, Action: tea.MouseActionRelease})
	if !strings.Contains(m.notice, "Copied selection") {
		t.Fatalf("copy should show a notice, got %q / toast %q", m.notice, m.toast)
	}
	if !strings.Contains(strings.Join(m.viewLines(), "\n"), "Copied selection") {
		t.Fatal("notice should be drawn")
	}

	// Spinner: visible in the chat → not in the tab; other tab → in the tab.
	m.enqueue(session.KChat, nil, "next", "")
	m.update(tickMsg{})
	m.tab, m.chatFollow = tabChat, true
	m.viewLines()
	if !m.chatRunVisible || strings.Contains(m.agentTitle(), m.spinner()) {
		t.Fatal("tab should not spin while the chat spinner is on screen")
	}
	m.tab = tabComments
	m.viewLines()
	if !strings.Contains(m.agentTitle(), m.spinner()) {
		t.Fatal("tab should spin when the chat is not shown")
	}
	if strings.Contains(m.renderStatus(), m.spinner()) {
		t.Fatal("status bar should not spin while the panel is open")
	}
}

func TestRetryAndReopen(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	m.enqueue(session.KChat, nil, "why?", "")
	m.update(tickMsg{})
	id := m.run.id
	m.update(turnDoneMsg{id: id, err: context.Canceled})
	if m.sess.Chat.Turns[0].Status != session.TCancelled {
		t.Fatalf("stopped message should be cancelled: %s", m.sess.Chat.Turns[0].Status)
	}
	m.focus, m.tab = paneAgent, tabChat
	key(m, "r")
	ts := m.sess.Chat.Turns
	if len(ts) != 1 || ts[0].Question != "why?" || m.run == nil || m.run.id != ts[0].ID {
		t.Fatalf("r should send the message again: %d turns, run %v", len(ts), m.run)
	}

	// Reopening with an unfinished message starts it again.
	if err := m.sess.Save(); err != nil {
		t.Fatal(err)
	}
	s2, err := session.Load(m.sess.Path())
	if err != nil {
		t.Fatal(err)
	}
	r := newReviewModel(m.cfg, s2, m.files, false)
	r.resize(200, 50)
	r.init(false)
	if r.run == nil || r.run.id != ts[0].ID {
		t.Fatal("interrupted message should run again on reopen")
	}
	r.run.cancel()
}

func TestCancelLast(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	m.enqueue(session.KChat, nil, "one", "")
	m.update(tickMsg{})
	m.enqueue(session.KChat, nil, "two", "")
	m.enqueue(session.KChat, nil, "three", "")
	m.focus = paneStream
	key(m, "X") // newest waiting one goes away
	if n := len(m.sess.Chat.Turns); n != 2 || m.sess.Chat.Turns[1].Question != "two" {
		t.Fatalf("X should remove the last waiting message, have %d", n)
	}
	key(m, "X")
	if len(m.sess.Chat.Turns) != 1 {
		t.Fatal("X again should remove the next waiting one")
	}
	key(m, "X") // now the running one is stopped
	m.update(turnDoneMsg{id: m.run.id, err: context.Canceled})
	if m.sess.Chat.Turns[0].Status != session.TCancelled || m.run != nil {
		t.Fatal("X should stop the running message")
	}
}

func TestCommentsNavigation(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Comments = nil
	for i := 0; i < 3; i++ {
		m.sess.Comments = append(m.sess.Comments, &session.Comment{ID: m.sess.NewID("c"), Path: "pkg/cmd/attestation/verify/verify.go", Line: 130, Side: "RIGHT", Body: "x", Status: session.CSuggested})
	}
	key(m, "c", "j", "j")
	if m.commentSel != 2 {
		t.Fatalf("j should move down the comments list, at %d", m.commentSel)
	}
	key(m, "k")
	if m.commentSel != 1 {
		t.Fatalf("k should move up, at %d", m.commentSel)
	}
	key(m, "g")
	if m.commentSel != 0 {
		t.Fatal("g should go to the first comment")
	}
	// Approving regroups the list but keeps the same comment selected.
	key(m, "j")
	id := m.selectedComment().ID
	key(m, "y")
	if m.selectedComment().ID != id {
		t.Fatal("approve should keep the selection on that comment")
	}
}
