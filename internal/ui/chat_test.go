package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/strikeraryu/peak/internal/agent"
	"github.com/strikeraryu/peak/internal/session"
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
	if !m.chatRunVisible || strings.Contains(ansi.Strip(m.agentTitle(false)), m.spinner()) {
		t.Fatal("tab should not spin while the chat spinner is on screen")
	}
	m.tab = tabComments
	m.viewLines()
	if !strings.Contains(ansi.Strip(m.agentTitle(false)), m.spinner()) {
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
	key(m, "ctrl+x") // newest waiting one goes away
	if n := len(m.sess.Chat.Turns); n != 2 || m.sess.Chat.Turns[1].Question != "two" {
		t.Fatalf("X should remove the last waiting message, have %d", n)
	}
	key(m, "ctrl+x")
	if len(m.sess.Chat.Turns) != 1 {
		t.Fatal("X again should remove the next waiting one")
	}
	key(m, "ctrl+x") // now the running one is stopped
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
	key(m, "S", "j", "j")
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
	// Approving moves the comment to APPROVED; the selection goes on to
	// the comment after it.
	key(m, "j")
	next := m.orderedComments()[2].ID
	key(m, "y")
	if m.selectedComment().ID != next {
		t.Fatal("approve should move on to the next comment")
	}
}

func TestEscTwiceStopsAgent(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	m.enqueue(session.KChat, nil, "why?", "")
	m.pump()
	run := m.runningTurn()
	if run == nil {
		t.Fatal("should be running")
	}
	m.showAgent, m.tab, m.focus = true, tabChat, paneAgent
	key(m, "esc")
	lines := m.viewLines()
	border := lines[len(lines)-3]
	x := m.width - m.agentW()
	if !strings.Contains(ansi.Strip(ansi.Cut(border, x, m.width)), "esc again") || strings.Contains(ansi.Strip(ansi.Cut(border, 0, x)), "esc again") {
		t.Fatalf("the prompt should be in the Agent panel only: %q", ansi.Strip(border))
	}
	if m.focus != paneAgent || !strings.Contains(m.agentNote, "esc again") || run.Status != session.TRunning {
		t.Fatalf("first esc should only ask: focus %v toast %q", m.focus, m.toast)
	}
	key(m, "j", "esc") // another key in between starts over
	if run.Status != session.TRunning {
		t.Fatal("esc after another key should ask again, not stop")
	}
	key(m, "esc")
	if !strings.Contains(m.agentNote, "stopping") {
		t.Fatalf("second esc should stop the agent: %q", m.toast)
	}
	// Not running: esc does nothing in the Agent chat.
	m.update(turnDoneMsg{id: run.ID, err: context.Canceled})
	key(m, "esc")
	if m.focus != paneAgent {
		t.Fatal("esc with nothing running should stay in the chat")
	}
}

func TestCommentMessagesStayInPanel(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showAgent = true
	key(m, "S")
	m.flashAgent("approved · P posts the review")
	lines := m.viewLines()
	border := lines[len(lines)-3]
	x := m.width - m.agentW()
	if !strings.Contains(ansi.Strip(ansi.Cut(border, x, m.width)), "✓ approved") || strings.Contains(ansi.Strip(ansi.Cut(border, 0, x)), "approved") {
		t.Fatalf("comment messages belong in the right panel: %q", ansi.Strip(border))
	}
	// With the panel hidden they fall back to the general line.
	key(m, "A", "A")
	m.agentNote = ""
	m.flashAgentErr("no approved comments · y approves one")
	if m.toast == "" || !m.toastErr {
		t.Fatal("hidden panel: message should use the general line")
	}
}

func TestCommentBoxEnterConfirms(t *testing.T) {
	m := testModel(t, 200, 50)
	saved := ""
	o := newEditOverlay("New comment", "", func(m *reviewModel, body string) { saved = body })
	m.overlay = o
	send := func(msgs ...tea.KeyMsg) {
		for _, k := range msgs {
			m.update(k)
		}
	}
	runes := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	shiftEnter, _ := parseExtendedKey("\x1b[27;2;13~") // what the terminal sends for shift+enter
	send(runes("line one"), shiftEnter, runes("two"), tea.KeyMsg{Type: tea.KeyEnter, Alt: true}, runes("three"), tea.KeyMsg{Type: tea.KeyCtrlJ})
	if v := o.ta.Value(); v != "line one\ntwo\nthree" {
		t.Fatalf("shift+enter / ⌥ enter should add lines, ctrl+j shouldn't: %q", v)
	}
	// enter asks; n goes back to editing with the text kept.
	send(tea.KeyMsg{Type: tea.KeyEnter})
	if !o.confirm || !strings.Contains(ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")), "Save this comment?") {
		t.Fatal("enter should ask to save")
	}
	send(runes("n"))
	if o.confirm || m.overlay == nil || saved != "" || o.ta.Value() != "line one\ntwo\nthree" {
		t.Fatal("n should keep editing")
	}
	send(tea.KeyMsg{Type: tea.KeyEnter}, runes("y"))
	if m.overlay != nil || saved != "line one\ntwo\nthree" {
		t.Fatalf("y should save and close: %q", saved)
	}
}

func TestEditCommentFromDiff(t *testing.T) {
	m := testModel(t, 200, 50)
	m.focus, m.view = paneStream, viewStream
	row := -1
	for i, r := range m.rows {
		if r.kind == rComment {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("test data needs a comment in the diff")
	}
	m.cursor = row
	if !strings.Contains(hintText(m), "edit comment") {
		t.Fatalf("hint on a comment: %s", hintText(m))
	}
	key(m, "e")
	o, ok := m.overlay.(*editOverlay)
	if !ok || !strings.HasPrefix(o.title, "Edit comment") {
		t.Fatal("e on a comment in the diff should open the comment box")
	}
	if o.ta.Value() != m.sess.Comment(m.rows[row].cid).Body {
		t.Fatal("the box should hold the comment's text")
	}
	// Off a comment, e still expands context.
	m.overlay = nil
	for i, r := range m.rows {
		if r.kind == rLine || r.kind == rPair {
			m.cursor = i
			break
		}
	}
	key(m, "e")
	if m.overlay != nil {
		t.Fatal("e on a code line should expand context, not edit")
	}
}

func TestMentionAutocomplete(t *testing.T) {
	m := testModel(t, 200, 50)
	m.repoFiles = []string{"README.md", "pkg/cmd/root.go", "internal/authflow/flow.go"}
	m.startTyping()
	typeText := func(s string) {
		for _, r := range s {
			m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	typeText("why does @auth")
	if len(m.mention.items) == 0 || m.mention.items[0] != "pkg/cmdutil/auth_check.go" {
		t.Fatalf("PR files should come first: %v", m.mention.items)
	}
	found := false
	for _, it := range m.mention.items {
		found = found || it == "internal/authflow/flow.go"
	}
	if !found {
		t.Fatalf("other repo files should be suggested too: %v", m.mention.items)
	}
	out := ansi.Strip(strings.Join(m.renderAgentPanel(60, 30), "\n"))
	if !strings.Contains(out, "› pkg/cmdutil/auth_check.go") || !strings.Contains(out, "tab insert") {
		t.Fatalf("suggestions should show above the input:\n%s", out)
	}
	m.update(tea.KeyMsg{Type: tea.KeyTab})
	if v := m.chatInput.Value(); v != "why does @pkg/cmdutil/auth_check.go " {
		t.Fatalf("tab should insert the path: %q", v)
	}
	if len(m.mention.items) != 0 {
		t.Fatal("suggestions should close after inserting")
	}
	// A folder keeps suggesting what's inside it.
	typeText("and @verify")
	m.update(tea.KeyMsg{Type: tea.KeyDown})
	for m.mention.items[m.mention.sel] != "pkg/cmd/attestation/verify/" {
		m.update(tea.KeyMsg{Type: tea.KeyDown})
	}
	m.update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.HasSuffix(m.chatInput.Value(), "@pkg/cmd/attestation/verify/") || len(m.mention.items) == 0 {
		t.Fatalf("folder should stay open for more: %q %v", m.chatInput.Value(), m.mention.items)
	}
	// esc closes the list but keeps typing; enter then sends.
	m.update(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.typing || len(m.mention.items) != 0 {
		t.Fatal("esc should only close the suggestions")
	}
	m.sess.Chat.Turns = nil
	m.update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.sess.Chat.Turns) != 1 || !strings.Contains(m.sess.Chat.Turns[0].Question, "@pkg/cmdutil/auth_check.go") {
		t.Fatal("enter should send the message with the refs")
	}
	// An email address isn't a mention.
	typeText("ask a@b")
	if len(m.mention.items) != 0 {
		t.Fatal("@ inside a word shouldn't open suggestions")
	}
}

func TestMentionFolderFirstAndRefsHighlighted(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	m := testModel(t, 200, 50)
	m.repoFiles = []string{"pkg/cmd/attestation/verify/policy.go", "docs/verify.md"}
	got := m.mentionMatches("verify")
	want := []string{
		"pkg/cmd/attestation/verify/",
		"pkg/cmd/attestation/verify/verify.go",
		"pkg/cmd/attestation/verify/verify_test.go",
	}
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Fatalf("folder should come first, then its files:\n got %v\nwant %v…", got, want)
		}
	}
	// Repo files in the folder come after the PR's, still before others.
	if got[3] != "pkg/cmd/attestation/verify/policy.go" {
		t.Fatalf("folder's other files should follow: %v", got)
	}

	// Refs stand out in the input and in sent messages.
	m.startTyping()
	m.chatInput.SetValue("look at @pkg/cmdutil/auth_check.go please")
	m.chatInput.CursorEnd()
	in := m.renderChatInput(80)
	if !strings.Contains(in, sRef.Render("@pkg/cmdutil/auth_check.go")) {
		t.Fatalf("input should highlight the ref: %q", in)
	}
	if ansi.Strip(in) != "look at @pkg/cmdutil/auth_check.go please " {
		t.Fatalf("input text: %q", ansi.Strip(in))
	}
	for _, c := range []struct {
		text string
		want string // the part that should be coloured, "" for none
	}{
		{"mail a@b", ""},
		{"ping @andy about it", ""}, // @ + a word that isn't a file
		{"see @pkg/cmdutil/auth_check.go", "@pkg/cmdutil/auth_check.go"},
		{"see @pkg/cmdutil/auth_check.go:12-20", "@pkg/cmdutil/auth_check.go:12-20"},
		{"in @pkg/cmdutil/, mostly", "@pkg/cmdutil/"},                                           // trailing comma isn't part of it
		{"and @pkg/cmd/attestation/verify/policy.go.", "@pkg/cmd/attestation/verify/policy.go"}, // repo file
		{"half typed @pkg/cmdut", ""},
	} {
		out := m.styleRefs(c.text, sFg)
		if c.want != "" && !strings.Contains(out, sRef.Render(c.want)) {
			t.Errorf("%q: %q should be coloured: %q", c.text, c.want, out)
		}
		if c.want == "" && out != sFg.Render(c.text) {
			t.Errorf("%q: nothing should be coloured: %q", c.text, out)
		}
	}
}

func TestChatHistoryArrows(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Chat.Turns = nil
	for _, q := range []string{"first question", "second question"} {
		m.enqueue(session.KChat, nil, q, "")
	}
	m.startTyping()
	m.chatInput.SetValue("half typed")
	up := tea.KeyMsg{Type: tea.KeyUp}
	down := tea.KeyMsg{Type: tea.KeyDown}
	m.update(up)
	if v := m.chatInput.Value(); v != "second question" {
		t.Fatalf("↑ should bring back the last message: %q", v)
	}
	m.update(up)
	m.update(up) // stops at the oldest
	if v := m.chatInput.Value(); v != "first question" {
		t.Fatalf("↑ again: %q", v)
	}
	m.update(down)
	if v := m.chatInput.Value(); v != "second question" {
		t.Fatalf("↓: %q", v)
	}
	m.update(down)
	if v := m.chatInput.Value(); v != "half typed" {
		t.Fatalf("↓ past the newest should restore the draft: %q", v)
	}
	// With @ suggestions open, the arrows move through them instead.
	m.chatInput.SetValue("")
	for _, r := range "@auth" {
		m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.update(down)
	if m.mention.sel != 1 || m.chatInput.Value() != "@auth" {
		t.Fatal("↓ should move in the suggestion list")
	}
}

func TestApproveMovesToNextComment(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Comments = []*session.Comment{
		{ID: "c1", Path: "a.go", Line: 1, Side: "RIGHT", Body: "one", Original: "one", Status: session.CSuggested},
		{ID: "c2", Path: "a.go", Line: 2, Side: "RIGHT", Body: "two", Original: "two", Status: session.CSuggested},
		{ID: "c3", Path: "a.go", Line: 3, Side: "RIGHT", Body: "three", Original: "three", Status: session.CSuggested},
	}
	m.showAgent = true
	key(m, "S")
	m.selectCommentKeep("c1")
	key(m, "y")
	if c := m.selectedComment(); c.ID != "c2" {
		t.Fatalf("after approving c1 the next comment should be selected, got %s", c.ID)
	}
	key(m, "d")
	if c := m.selectedComment(); c.ID != "c3" {
		t.Fatalf("after dismissing c2 the next comment should be selected, got %s", c.ID)
	}
	// The last one in the list: go back to the one before it.
	m.selectCommentKeep("c2") // dismissed, last
	key(m, "u")
	if c := m.selectedComment(); c.ID == "c2" {
		t.Fatal("restoring should move on as well")
	}
	// Approving the last suggested comment goes back to one still
	// waiting, never into the APPROVED group it just joined.
	m.sess.Comments = append(m.sess.Comments,
		&session.Comment{ID: "c4", Path: "a.go", Line: 4, Side: "RIGHT", Body: "four", Original: "four", Status: session.CSuggested},
		&session.Comment{ID: "c5", Path: "a.go", Line: 5, Side: "RIGHT", Body: "five", Original: "five", Status: session.CSuggested})
	m.selectCommentKeep("c5")
	key(m, "y")
	if c := m.selectedComment(); c.Status != session.CSuggested {
		t.Fatalf("after approving the last waiting comment, stay among the waiting ones: got %s (%s)", c.ID, c.Status)
	}
	// Accepting a rewrite stays on the comment, ready for y to approve.
	c3 := m.sess.Comment("c3")
	c3.Status, c3.Proposed = session.CSuggested, "three, softer"
	m.selectCommentKeep("c3")
	key(m, "y")
	if c := m.selectedComment(); c.ID != "c3" || c.Status != session.CEdited {
		t.Fatalf("accepting a rewrite should stay on it: %s %s", c.ID, c.Status)
	}
}
