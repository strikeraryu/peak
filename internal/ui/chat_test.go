package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/strikeraryu/peak/internal/agent"
	"github.com/strikeraryu/peak/internal/session"
	"github.com/strikeraryu/peak/internal/vimedit"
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
	if p := m.promptFor(m.sess.Chat.Turns[1]); len(p) > 4000 { // the quick ask and its answer rules, not the PR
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
	if !strings.Contains(hintText(m), "e edit") {
		t.Fatalf("hint on a comment: %s", hintText(m))
	}
	key(m, "e")
	o, ok := m.overlay.(*editOverlay)
	if !ok || !strings.HasPrefix(o.title, "Edit comment") {
		t.Fatal("e on a comment in the diff should open the comment box")
	}
	if o.ed.Text() != m.sess.Comment(m.rows[row].cid).Body {
		t.Fatal("the box should hold the comment's text")
	}
	// Off a comment, e doesn't edit (on a code line it just says where to press it).
	m.overlay = nil
	for i, r := range m.rows {
		if r.kind == rLine || r.kind == rPair {
			m.cursor = i
			break
		}
	}
	key(m, "e")
	if m.overlay != nil {
		t.Fatal("e on a code line shouldn't edit")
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

func TestAskRefsAllVisible(t *testing.T) {
	m := testModel(t, 120, 40)
	m.focus, m.view = paneStream, viewStream
	for i, r := range m.rows {
		if r.kind == rLine {
			m.cursor = i
			break
		}
	}
	o := newAskOverlay(m)
	if len(o.refs) < 3 {
		t.Fatalf("expected line, file, folder and PR refs, got %d", len(o.refs))
	}
	for sel := range o.refs {
		o.sel = sel
		view := ansi.Strip(strings.Join(o.view(m, m.width, m.height), "\n"))
		if want := shortRefLabel(o.refs[sel]); !strings.Contains(view, want) {
			t.Fatalf("ref %q should be visible:\n%s", want, view)
		}
	}
}

func TestShortRefLabel(t *testing.T) {
	cases := map[string]session.Ref{
		"Line: …/SandboxCapability.ts:12": {Kind: "file", Path: "src/sandbox/SandboxCapability.ts", Start: 12},
		"Lines: …/login.go:3-9 (old)":     {Kind: "file", Path: "a/login.go", Start: 3, End: 9, Side: "LEFT"},
		"File: …/SandboxCapability.ts":    {Kind: "file", Path: "src/sandbox/SandboxCapability.ts"},
		"File: main.go":                   {Kind: "file", Path: "main.go"},
		"Folder: …/sandbox/":              {Kind: "dir", Path: "src/sandbox"},
		"Folder: src/":                    {Kind: "dir", Path: "src/"},
		"PR":                              {Kind: "pr"},
	}
	for want, r := range cases {
		if got := shortRefLabel(r); got != want {
			t.Errorf("shortRefLabel(%+v) = %q, want %q", r, got, want)
		}
	}
}

func TestRetryFollowsCursor(t *testing.T) {
	m := testModel(t, 200, 50)
	m.showAgent = true
	old := &session.Turn{ID: "t1", Kind: session.KChat, Question: "old?", Status: session.TError, Error: "boom"}
	mid := &session.Turn{ID: "t2", Kind: session.KChat, Question: "fine", Status: session.TDone, Answer: "ok"}
	last := &session.Turn{ID: "t3", Kind: session.KChat, Question: "last?", Status: session.TCancelled}
	m.sess.Chat.Turns = []*session.Turn{old, mid, last}
	key(m, "A")
	retryShown := func() string {
		// Message headers say "· error" or "· cancelled"; the hint line at
		// the bottom also says "r retry", so look only at headers.
		view := ansi.Strip(strings.Join(m.viewLines(), "\n"))
		found := ""
		for _, l := range strings.Split(view, "\n") {
			if strings.Contains(l, "r retry") && (strings.Contains(l, "· error") || strings.Contains(l, "· cancelled")) {
				if found != "" {
					t.Fatalf("r retry should show on one message at most:\n%s", view)
				}
				found = l
			}
		}
		return found
	}
	// By default the cursor is on the last message.
	m.chatSel = 2
	if l := retryShown(); !strings.Contains(l, "cancelled") {
		t.Fatalf("the last (stopped) message should show r retry: %q", l)
	}
	// Move to the old failed one: the label follows, and r retries it.
	m.chatSel = 0
	if l := retryShown(); !strings.Contains(l, "error") {
		t.Fatalf("r retry should follow the cursor to the failed message: %q", l)
	}
	key(m, "r")
	ts := m.sess.Chat.Turns
	if len(ts) != 3 || ts[0] != mid || ts[len(ts)-1].Question != "old?" || ts[len(ts)-1].Status == session.TError {
		t.Fatal("r should send the selected failed message again")
	}
	// On a message that didn't fail, nothing to retry.
	m.chatSel = 0 // mid
	if l := retryShown(); l != "" && strings.Contains(l, "fine") {
		t.Fatal("a finished message has no retry")
	}
}

// typeKeys sends keys to the model: "esc", "enter", "backspace" by name,
// anything else as typed text.
func typeKeys(m *reviewModel, keys ...string) {
	for _, k := range keys {
		switch k {
		case "esc":
			m.update(tea.KeyMsg{Type: tea.KeyEsc})
		case "enter":
			m.update(tea.KeyMsg{Type: tea.KeyEnter})
		case "backspace":
			m.update(tea.KeyMsg{Type: tea.KeyBackspace})
		case "ctrl+s":
			m.update(tea.KeyMsg{Type: tea.KeyCtrlS})
		default:
			m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
}

func TestNewCommentTypesAndSaves(t *testing.T) {
	m := testModel(t, 200, 50)
	saved := ""
	o := newEditOverlay("New comment", "", func(m *reviewModel, body string) { saved = body })
	m.overlay = o
	if o.ed.Mode() != vimedit.Insert {
		t.Fatal("a new comment should start typing")
	}
	// enter adds a line while typing; it doesn't save.
	typeKeys(m, "line one", "enter", "two")
	if m.overlay == nil || o.ed.Text() != "line one\ntwo" {
		t.Fatalf("enter should add a line: %q", o.ed.Text())
	}
	if v := ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")); !strings.Contains(v, "INSERT") || !strings.Contains(v, "line one") {
		t.Fatalf("the box should show the mode and the text:\n%s", v)
	}
	if v := ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")); !strings.Contains(v, "ctrl+s save") {
		t.Fatalf("ctrl+s should be in the hints:\n%s", v)
	}
	// esc goes to normal mode; enter there saves, without asking.
	typeKeys(m, "esc")
	if m.overlay == nil || o.ed.Mode() != vimedit.Normal {
		t.Fatal("esc while typing should go to normal mode, not close")
	}
	typeKeys(m, "enter")
	if m.overlay != nil || saved != "line one\ntwo" {
		t.Fatalf("enter in normal mode should save: %q", saved)
	}

	// ctrl+s saves from any mode.
	saved = ""
	m.overlay = newEditOverlay("New comment", "", func(m *reviewModel, body string) { saved = body })
	typeKeys(m, "quick", "ctrl+s")
	if m.overlay != nil || saved != "quick" {
		t.Fatalf("ctrl+s should save: %q", saved)
	}
}

func TestVimInCommentBox(t *testing.T) {
	m := testModel(t, 200, 50)
	saved := ""
	o := newEditOverlay("Edit", "first line\nsecond line\nthird", func(m *reviewModel, body string) { saved = body })
	m.overlay = o
	if o.ed.Mode() != vimedit.Normal {
		t.Fatal("an existing comment should open in normal mode")
	}
	typeKeys(m, "k", "d", "d") // the cursor starts on the last line
	if got := o.ed.Text(); got != "first line\nthird" {
		t.Fatalf("dd should delete the line: %q", got)
	}
	typeKeys(m, "g", "g", "0", "d", "w")
	if got := o.ed.Text(); got != "line\nthird" {
		t.Fatalf("gg 0 dw: %q", got)
	}
	typeKeys(m, "u")
	if got := o.ed.Text(); got != "first line\nthird" {
		t.Fatalf("u should undo: %q", got)
	}
	typeKeys(m, "V", "j", "y", "G", "p")
	if got := o.ed.Text(); got != "first line\nthird\nfirst line\nthird" {
		t.Fatalf("V j y G p: %q", got)
	}
	typeKeys(m, "z", "q") // keys vim mode doesn't use are not typed
	if got := o.ed.Text(); got != "first line\nthird\nfirst line\nthird" {
		t.Fatalf("unknown keys must not be typed: %q", got)
	}
	typeKeys(m, "d", "esc") // esc cancels a half-typed command, and keeps the box open
	if m.overlay == nil || o.ed.Pending() != "" {
		t.Fatal("esc should only cancel the pending d")
	}
	typeKeys(m, "enter")
	if saved != "first line\nthird\nfirst line\nthird" || m.overlay != nil {
		t.Fatalf("enter should save: %q", saved)
	}
}

func TestCommentBoxYankCopies(t *testing.T) {
	m := testModel(t, 200, 50)
	m.overlay = newEditOverlay("Edit", "hello world", func(m *reviewModel, body string) {})
	o := m.overlay.(*editOverlay)
	if _, cmd := o.update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); cmd != nil {
		t.Fatal("y alone waits for a motion")
	}
	if _, cmd := o.update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); cmd == nil {
		t.Fatal("yy should copy to the system clipboard too")
	}
}

func TestCommentBoxPaste(t *testing.T) {
	m := testModel(t, 200, 50)
	o := newEditOverlay("New comment", "", func(m *reviewModel, body string) {})
	m.overlay = o
	m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a\nb"), Paste: true})
	if o.ed.Text() != "a\nb" || o.ed.Mode() != vimedit.Insert {
		t.Fatalf("a paste goes in as text: %q", o.ed.Text())
	}
}

func TestCommentBoxWrapsAndScrolls(t *testing.T) {
	m := testModel(t, 80, 30)
	long := strings.Repeat("word ", 40)
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	o := newEditOverlay("Edit", long+"\n"+strings.Join(lines, "\n"), func(m *reviewModel, body string) {})
	m.overlay = o
	v := ansi.Strip(strings.Join(o.view(m, 80, 30), "\n"))
	if !strings.Contains(v, "line 39") {
		t.Fatalf("the cursor's line (the last) should be in view:\n%s", v)
	}
	typeKeys(m, "g", "g")
	v = ansi.Strip(strings.Join(o.view(m, 80, 30), "\n"))
	if !strings.Contains(v, "word word") || strings.Contains(v, "line 39") {
		t.Fatalf("gg should scroll to the top:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if ansi.StringWidth(l) > 80 {
			t.Fatalf("a long line should wrap inside the box: %q", l)
		}
	}
}

func TestCommentBoxAsksBeforeDiscarding(t *testing.T) {
	m := testModel(t, 200, 50)
	saved := false
	m.overlay = newEditOverlay("New comment", "", func(m *reviewModel, body string) { saved = true })
	typeKeys(m, "draft", "esc", "esc") // to normal mode, then close: there's unsaved text
	o := m.overlay.(*editOverlay)
	if o.ask != askDiscard {
		t.Fatal("closing with unsaved text should ask first")
	}
	if v := ansi.Strip(strings.Join(o.view(m, m.width, m.height), "\n")); !strings.Contains(v, "Close without saving?") {
		t.Fatalf("the question should show:\n%s", v)
	}
	typeKeys(m, "n")
	if m.overlay == nil || o.ask != askNone || o.ed.Text() != "draft" {
		t.Fatal("n should keep the box open with the text")
	}
	typeKeys(m, "esc", "y")
	if m.overlay != nil || saved {
		t.Fatal("y should close without saving")
	}

	// Nothing changed: close straight away.
	m.overlay = newEditOverlay("Edit comment", "same", func(m *reviewModel, body string) {})
	typeKeys(m, "esc")
	if m.overlay != nil {
		t.Fatal("an unchanged comment should close without asking")
	}
}

func TestSubmitReviewChoices(t *testing.T) {
	m := testModel(t, 200, 50)
	m.sess.Comments = nil
	press := func(k string) (bool, tea.Cmd) {
		return m.overlay.update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}

	// No comments: only approve is offered.
	m.confirmSubmit()
	o, ok := m.overlay.(*submitOverlay)
	if !ok {
		t.Fatal("P with no comments should still offer to approve")
	}
	v := ansi.Strip(strings.Join(o.view(m, 200, 50), "\n"))
	if !strings.Contains(v, "a approve") || strings.Contains(v, "c comment") || strings.Contains(v, "request changes") {
		t.Fatalf("with no comments only approve makes sense:\n%s", v)
	}
	if closed, cmd := press("c"); closed || cmd != nil {
		t.Fatal("c must do nothing without comments")
	}
	if closed, cmd := press("esc"); !closed || cmd != nil {
		t.Fatal("esc cancels and posts nothing")
	}

	// With comments: comment, approve, request changes.
	m.sess.Comments = []*session.Comment{{ID: "c1", Path: "a.go", Line: 1, Side: "RIGHT", Body: "hi", Status: session.CApproved}}
	m.confirmSubmit()
	v = ansi.Strip(strings.Join(m.overlay.view(m, 200, 50), "\n"))
	for _, want := range []string{"c comment", "a approve", "r request changes", "1 approved comment"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if closed, cmd := press("x"); closed || cmd != nil {
		t.Fatal("other keys do nothing")
	}
	// (Pressing a/c/r returns the command that posts; it isn't run here.)
	if closed, cmd := press("a"); !closed || cmd == nil || !m.submitting {
		t.Fatal("a should start posting the review")
	}
}

func TestHeaderShowsPRAndCI(t *testing.T) {
	m := testModel(t, 200, 50)
	m.prStatus = &session.PRStatus{State: "OPEN", Decision: "APPROVED", CIPassed: 7, CIFailed: 2}
	h := ansi.Strip(m.renderHeader()[0])
	for _, want := range []string{"● open", "✗ 2 of 9 checks failing", "approved"} {
		if !strings.Contains(h, want) {
			t.Fatalf("header should show %q: %q", want, h)
		}
	}
	m.prStatus = &session.PRStatus{State: "OPEN", CIPassed: 3}
	if h := ansi.Strip(m.renderHeader()[0]); !strings.Contains(h, "✓ checks passed") {
		t.Fatalf("passing CI: %q", h)
	}
	m.prStatus = &session.PRStatus{State: "MERGED"}
	if h := ansi.Strip(m.renderHeader()[0]); !strings.Contains(h, "✓ merged") || strings.Contains(h, "checks") {
		t.Fatalf("no checks: no CI tag: %q", h)
	}
}

// New sessions don't queue the chat's old opening review: the Summary is
// made in the background instead, and the chat starts empty.
func TestNoOpeningReview(t *testing.T) {
	for _, on := range []bool{false, true} {
		m := testModel(t, 200, 50)
		m.sess.Chat.Turns = nil
		m.sess.OpeningReview = on // a session started by an older peak
		m.init(true)
		if m.sess.FirstReview() != nil {
			t.Fatalf("opening review on=%v: nothing should be queued in the chat", on)
		}
	}
	// The form's Summary switch: ←/→ on its row turns it off and on.
	p := &pickerModel{mode: pmForm, field: fOpening, opening: true}
	p.update(tea.KeyMsg{Type: tea.KeyRight})
	if p.opening {
		t.Fatal("→ should turn it off")
	}
}

func TestSavingAnEmptyComment(t *testing.T) {
	m := testModel(t, 200, 50)
	// A new comment with nothing written: offer to close.
	saved := false
	m.overlay = newEditOverlay("New comment", "", func(m *reviewModel, body string) { saved = true })
	o := m.overlay.(*editOverlay)
	typeKeys(m, "ctrl+s")
	if o.ask != askEmpty || !strings.Contains(ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")), "Nothing written") {
		t.Fatal("saving nothing should ask")
	}
	typeKeys(m, "y")
	if m.overlay != nil || saved {
		t.Fatal("y closes without adding a comment")
	}

	// An existing comment emptied: offer to delete it.
	c := m.sess.Comments[0]
	m.editComment(c)
	o = m.overlay.(*editOverlay)
	typeKeys(m, "d", "G", "ctrl+s") // dG empties it
	if o.ask != askEmpty || !strings.Contains(ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")), "Delete it?") {
		t.Fatalf("an emptied comment should offer to delete: %q", o.ed.Text())
	}
	typeKeys(m, "n")
	if m.overlay == nil || c.Status == session.CDismissed {
		t.Fatal("n keeps editing")
	}
	typeKeys(m, "ctrl+s", "y")
	if m.overlay != nil || c.Status != session.CDismissed {
		t.Fatalf("y should delete (dismiss) it: %v", c.Status)
	}
}

func TestInsertModeLineCursor(t *testing.T) {
	m := testModel(t, 200, 50)
	o := newEditOverlay("New comment", "", func(m *reviewModel, body string) {})
	m.overlay = o
	typeKeys(m, "hello")
	v := ansi.Strip(strings.Join(o.view(m, 200, 50), "\n"))
	if !strings.Contains(v, "hello▏") {
		t.Fatalf("typing shows a line cursor:\n%s", v)
	}
	typeKeys(m, "esc")
	if v := ansi.Strip(strings.Join(o.view(m, 200, 50), "\n")); strings.Contains(v, "▏") || !strings.Contains(v, "hello") {
		t.Fatalf("normal mode uses a block, not the line:\n%s", v)
	}
}

func TestApproveAndDismissInDiff(t *testing.T) {
	m := testModel(t, 200, 50)
	c := m.sess.Comments[0]
	row := -1
	for i, r := range m.rows {
		if r.kind == rComment && r.cid == c.ID {
			row = i
		}
	}
	if row < 0 {
		t.Fatal("the comment should be in the diff")
	}
	m.focus, m.cursor = paneStream, row
	if h := ansi.Strip(m.renderHints()); !strings.Contains(h, "approve") || !strings.Contains(h, "dismiss") {
		t.Fatalf("hints on a comment: %q", h)
	}
	key(m, "y")
	if c.Status != session.CApproved {
		t.Fatalf("y on a comment approves it: %v", c.Status)
	}
	m.cursor = row
	key(m, "d")
	if c.Status != session.CDismissed {
		t.Fatalf("d on a comment dismisses it: %v", c.Status)
	}
}

// A quick ask shows in the chat by its name, marked as a quick ask; the
// agent still gets the whole prompt, and ↑ in the input skips it.
func TestQuickAskShowsItsName(t *testing.T) {
	m := testModel(t, 160, 40)
	ref := session.Ref{Kind: "file", Path: m.files[0].Path()}
	m.ask(&ref, "why is this here?")
	m.askQuick(&ref, "How it works?", "How does this work? Show me the path through the code.")
	turns := m.sess.Chat.Turns
	last := turns[len(turns)-1]
	if last.Title != "How it works?" || !strings.HasPrefix(last.Question, "How does this work?") {
		t.Fatalf("the agent gets the prompt, the chat the name: %+v", last)
	}
	lines, _ := m.chatLines(80)
	chat := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(chat, "⚡ Quick Ask · ") || !strings.Contains(chat, "How it works?") {
		t.Fatalf("missing the quick ask's name:\n%s", chat)
	}
	if strings.Contains(chat, "Show me the path") {
		t.Fatalf("the prompt shouldn't show:\n%s", chat)
	}
	if got := m.sentMessages(); len(got) == 0 || got[len(got)-1] != "why is this here?" {
		t.Fatalf("↑ recalls only typed messages: %v", got)
	}
}
