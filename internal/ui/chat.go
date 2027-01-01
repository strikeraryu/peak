package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/agent"
	"github.com/strikeraryu/peak/internal/session"
)

// program is set by the app so background goroutines can stream messages.
var program *tea.Program

// SetProgram registers the running program.
func SetProgram(p *tea.Program) { program = p }

func send(msg tea.Msg) {
	if program != nil {
		program.Send(msg)
	}
}

type turnEventMsg struct {
	id string
	ev agent.Event
}

type turnDoneMsg struct {
	id      string
	res     agent.Result
	err     error
	resumed bool
}

// running is the turn the agent is working on. There is only ever one: the
// review is a single conversation and messages go in order.
type running struct {
	id        string
	cancel    context.CancelFunc
	retried   bool // asked again after invalid JSON
	restarted bool // started a new agent session after resume failed
}

func (m *reviewModel) input() agent.Input {
	return agent.Input{S: m.sess, Files: m.files, Budget: m.cfg.DiffBudgetChars}
}

// enqueue adds a message to the conversation. It runs when the agent is free.
func (m *reviewModel) enqueue(kind string, ref *session.Ref, question, target string) *session.Turn {
	t := &session.Turn{
		ID: m.sess.NewID("t"), Kind: kind, Ref: ref, Question: question,
		Status: session.TQueued, TargetID: target, StartedAt: time.Now(),
	}
	m.sess.Chat.Turns = append(m.sess.Chat.Turns, t)
	m.chatFollow = true
	m.chatSel = len(m.sess.Chat.Turns) - 1
	m.save()
	return t
}

func (m *reviewModel) interruptedCount() int {
	n := 0
	for _, t := range m.sess.Chat.Turns {
		if t.Interrupted && t.Status == session.TQueued {
			n++
		}
	}
	return n
}

// retryTurn sends a failed or stopped message again, as the newest message.
func (m *reviewModel) retryTurn(t *session.Turn) tea.Cmd {
	if !m.canRetry(t) {
		return nil
	}
	ts := m.sess.Chat.Turns
	for i, x := range ts {
		if x == t {
			m.sess.Chat.Turns = append(ts[:i:i], ts[i+1:]...)
			break
		}
	}
	m.enqueue(t.Kind, t.Ref, t.Question, t.TargetID).Title = t.Title
	if t.Kind == session.KRewrite {
		if c := m.sess.Comment(t.TargetID); c != nil {
			c.Rewriting = true
		}
	}
	m.flashAgent("sent again")
	return m.pump()
}

func (m *reviewModel) queuedCount() int {
	n := 0
	for _, t := range m.sess.Chat.Turns {
		if t.Status == session.TQueued {
			n++
		}
	}
	return n
}

func (m *reviewModel) runningTurn() *session.Turn {
	if m.run == nil {
		return nil
	}
	return m.sess.Turn(m.run.id)
}

// pump starts the next queued message when the agent is free.
func (m *reviewModel) pump() tea.Cmd {
	if m.run != nil {
		return nil
	}
	for _, t := range m.sess.Chat.Turns {
		if t.Status != session.TQueued {
			continue
		}
		t.Status = session.TRunning
		t.Interrupted = false
		t.StartedAt = time.Now()
		m.run = &running{id: t.ID}
		return m.start(t, m.promptFor(t), m.sess.Chat.SessionID)
	}
	return nil
}

// promptFor builds the message sent to the agent for a turn.
func (m *reviewModel) promptFor(t *session.Turn) string {
	p := m.basePrompt(t)
	// The opening review already reads the current diff.
	if ch := m.sess.Chat; len(ch.StalePaths) > 0 && t.Kind != session.KReview {
		p = m.input().PRUpdate(ch.KnownHead, ch.StalePaths) + p
	}
	return p
}

func (m *reviewModel) basePrompt(t *session.Turn) string {
	in := m.input()
	switch t.Kind {
	case session.KReview:
		return in.Opening()
	case session.KComments:
		if src := m.sess.Turn(t.TargetID); src != nil {
			return in.Comments(src)
		}
	case session.KRewrite:
		if c := m.sess.Comment(t.TargetID); c != nil {
			return in.Rewrite(c, t.Question)
		}
	}
	return in.Chat(t.Ref, t.Question)
}

func (m *reviewModel) start(t *session.Turn, prompt, resumeID string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.run.cancel = cancel
	t.Answer, t.Error = "", ""
	model, effort := m.cfg.Agent(m.sess.Agent)
	extra := m.cfg.ClaudeArgs
	if m.sess.Agent == "codex" {
		extra = m.cfg.CodexArgs
	}
	req := agent.Request{
		Agent: m.sess.Agent, Dir: m.sess.RepoPath, Prompt: prompt, RepoAccess: m.sess.RepoAccess,
		Model: model, Effort: effort, ExtraArgs: extra, ResumeID: resumeID,
		AllowTools: m.cfg.AllowTools,
	}
	co := m.checkouts()
	id := t.ID
	return func() tea.Msg {
		emit := func(ev agent.Event) { send(turnEventMsg{id: id, ev: ev}) }
		if req.RepoAccess {
			// Run the agent in peak's checkout of the PR branch, with the
			// base branch next to it, so its own tools see the PR's code.
			emit(agent.Event{Activity: "updating peak's checkouts of the PR…"})
			if err := co.sync(ctx); err != nil {
				if ctx.Err() != nil {
					return turnDoneMsg{id: id, err: context.Canceled, resumed: resumeID != ""}
				}
				emit(agent.Event{Activity: "couldn't prepare the PR's code, using your checkout: " + firstLine(err.Error())})
			} else {
				req.Dir, req.AddDirs = co.head, []string{co.base}
			}
		}
		res, err := agent.Run(ctx, req, emit)
		return turnDoneMsg{id: id, res: res, err: err, resumed: resumeID != ""}
	}
}

func (m *reviewModel) onTurnEvent(msg turnEventMsg) {
	t := m.sess.Turn(msg.id)
	if t == nil || t.Status != session.TRunning {
		return
	}
	if msg.ev.Activity != "" {
		t.Activity = msg.ev.Activity
	}
	if msg.ev.Reset {
		t.Answer = msg.ev.Delta
	} else if msg.ev.Delta != "" {
		t.Answer += msg.ev.Delta
	}
}

// cancelTurn stops a running message, or removes a waiting one (it was
// never sent, so nothing is left behind).
func (m *reviewModel) cancelTurn(t *session.Turn) {
	switch t.Status {
	case session.TRunning:
		if m.run != nil && m.run.cancel != nil {
			m.run.cancel()
		}
		m.promptAgent("stopping… " + m.keys.key(aRetry) + " sends it again")
	case session.TQueued:
		ts := m.sess.Chat.Turns
		for i, x := range ts {
			if x == t {
				m.sess.Chat.Turns = append(ts[:i:i], ts[i+1:]...)
				break
			}
		}
		if t.Kind == session.KRewrite {
			if c := m.sess.Comment(t.TargetID); c != nil {
				c.Rewriting = false
				m.boxCache = map[string][]string{}
				m.buildRows()
			}
		}
		m.chatSel = clamp(m.chatSel, 0, max(len(m.sess.Chat.Turns)-1, 0))
		m.flashAgent("removed: " + trunc(turnLabel(t), 30))
		m.save()
	}
}

// cancelLast cancels the most recent message that hasn't finished.
func (m *reviewModel) cancelLast() {
	ts := m.sess.Chat.Turns
	for i := len(ts) - 1; i >= 0; i-- {
		if ts[i].Status == session.TQueued || ts[i].Status == session.TRunning {
			m.cancelTurn(ts[i])
			return
		}
	}
	m.flashAgent("nothing to cancel · agent is idle")
}

func (m *reviewModel) onTurnDone(msg turnDoneMsg) tea.Cmd {
	t := m.sess.Turn(msg.id)
	if t == nil || m.run == nil || m.run.id != msg.id {
		return nil
	}
	if msg.res.SessionID != "" {
		m.sess.Chat.SessionID = msg.res.SessionID
	}
	t.Activity = ""
	finish := func(status, errText string) {
		t.Status, t.Error = status, errText
		t.FinishedAt = time.Now()
		if status == session.TDone {
			// The agent has now seen the latest version of the PR.
			m.sess.Chat.StalePaths, m.sess.Chat.KnownHead = nil, ""
		}
		m.run = nil
		m.save()
	}
	if msg.err != nil {
		if msg.err == context.Canceled {
			finish(session.TCancelled, "cancelled")
			m.afterTurnFailed(t)
			return nil
		}
		// The agent's session may be gone (expired, deleted, other machine).
		// Start a new one carrying the conversation over, once.
		if msg.resumed && !m.run.restarted {
			m.run.restarted = true
			m.sess.Chat.SessionID = ""
			t.Activity = "previous agent session unavailable, starting a new one"
			var earlier []*session.Turn
			for _, x := range m.sess.Chat.Turns {
				if x.ID != t.ID {
					earlier = append(earlier, x)
				}
			}
			return m.start(t, m.input().Restart(earlier, m.promptFor(t)), "")
		}
		finish(session.TError, msg.err.Error())
		m.afterTurnFailed(t)
		return nil
	}
	text := strings.TrimSpace(msg.res.Text)

	switch t.Kind {
	case session.KComments:
		var res struct {
			Comments []agent.DraftComment `json:"comments"`
		}
		if err := agent.ExtractJSON(text, &res); err != nil {
			if !m.run.retried && m.sess.Chat.SessionID != "" {
				m.run.retried = true
				t.Activity = "reply wasn't valid JSON, asking again"
				return m.start(t, agent.FixJSON(err), m.sess.Chat.SessionID)
			}
			finish(session.TError, err.Error())
			m.flashAgentErr("couldn't read comments: " + firstLine(err.Error()))
			return nil
		}
		t.Answer = m.addDrafts(res.Comments, t.TargetID)
		finish(session.TDone, "")

	case session.KRewrite:
		text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(text, "```"), "```"))
		t.Answer = text
		if c := m.sess.Comment(t.TargetID); c != nil {
			c.Proposed = text
			c.Rewriting = false
			m.boxCache = map[string][]string{}
			m.buildRows()
			m.flashAgent("rewrite ready · y accept · n reject")
		}
		finish(session.TDone, "")

	default:
		t.Answer = text
		finish(session.TDone, "")
		if t.Kind == session.KReview {
			m.flashAgent("opening review is ready · " + m.keys.key(aSummary) + " summary · " + m.keys.key(aToComment) + " → comments")
		}
	}
	return nil
}

// addDrafts validates drafted comments, adds them as suggestions and returns
// a short summary for the chat.
func (m *reviewModel) addDrafts(drafts []agent.DraftComment, turnID string) string {
	drafts, problems := agent.ValidateComments(drafts, m.files)
	now := time.Now()
	var b strings.Builder
	for _, d := range drafts {
		c := &session.Comment{
			ID: m.sess.NewID("c"), Path: d.Path, Line: d.Line, StartLine: d.StartLine, Side: d.Side,
			Body: d.Body, Original: d.Body, Severity: d.Severity, Status: session.CSuggested,
			Source: "chat", TurnID: turnID, CreatedAt: now, UpdatedAt: now,
		}
		if fi := m.fileIndex(d.Path); fi < 0 || !m.files[fi].HasLine(d.Side, d.Line) {
			c.Error = "line is not in the diff; press " + m.keys.key(aRelocate) + " to move it"
		}
		m.sess.Comments = append(m.sess.Comments, c)
		fmt.Fprintf(&b, "- **%s:%d** (%s) %s\n", d.Path, d.Line, d.Severity, firstLine(d.Body))
	}
	out := fmt.Sprintf("Added %s to Staged Comments.\n\n", plural(len(drafts), "suggested comment", "suggested comments")) + b.String()
	if len(problems) > 0 {
		out += "\nLocations to fix (press " + m.keys.key(aRelocate) + " in Staged Comments):\n- " + strings.Join(problems, "\n- ") + "\n"
	}
	m.boxCache = map[string][]string{}
	m.buildRows()
	m.buildExplorer()
	m.flashAgent(fmt.Sprintf("%s suggested · press %s", plural(len(drafts), "comment", "comments"), m.keys.key(aComments)))
	return out
}

func (m *reviewModel) afterTurnFailed(t *session.Turn) {
	if t.Kind == session.KRewrite {
		if c := m.sess.Comment(t.TargetID); c != nil {
			c.Rewriting = false
			m.boxCache = map[string][]string{}
			m.buildRows()
		}
	}
	if t.Status == session.TError {
		m.flashAgentErr("agent failed: " + firstLine(t.Error))
	}
	m.save()
}

// --- actions ---

func (m *reviewModel) startOpening() {
	q := "Give me an overview of this PR"
	if strings.TrimSpace(m.sess.ReviewMD) != "" {
		q += " and review it with my review.md"
	}
	m.enqueue(session.KReview, &session.Ref{Kind: "pr"}, q, "")
}

func (m *reviewModel) ask(ref *session.Ref, question string) {
	m.askAs(ref, question, "")
}

// askQuick sends a quick ask: the chat shows its name, the agent gets the
// whole prompt.
func (m *reviewModel) askQuick(ref *session.Ref, title, prompt string) {
	m.askAs(ref, prompt, title)
}

func (m *reviewModel) askAs(ref *session.Ref, question, title string) {
	m.enqueue(session.KChat, ref, question, "").Title = title
	m.showAgent, m.tab = true, tabChat
	m.buildRows()
}

// turnLabel is how a message is named: a quick ask by its name, anything
// else by its first line.
func turnLabel(t *session.Turn) string {
	if t.Title != "" {
		return t.Title
	}
	return firstLine(t.Question)
}

// lastAnswer returns the most recent finished answer to a question.
func (m *reviewModel) lastAnswer() *session.Turn {
	ts := m.sess.Chat.Turns
	for i := len(ts) - 1; i >= 0; i-- {
		t := ts[i]
		if t.Status == session.TDone && (t.Kind == session.KChat || t.Kind == session.KReview) {
			return t
		}
	}
	return nil
}

// answerForAction is the selected turn when the chat is focused and it has a
// finished answer, otherwise the latest answer.
func (m *reviewModel) answerForAction() *session.Turn {
	if m.focus == paneAgent && m.tab == tabChat {
		if t := m.selectedTurn(); t != nil && t.Status == session.TDone && (t.Kind == session.KChat || t.Kind == session.KReview) {
			return t
		}
	}
	return m.lastAnswer()
}

func (m *reviewModel) answerToComments() {
	src := m.answerForAction()
	if src == nil {
		m.flashAgentErr("no answer yet to turn into comments")
		return
	}
	label := "the opening review"
	if src.Kind == session.KChat {
		label = "“" + trunc(turnLabel(src), 60) + "”"
	}
	m.enqueue(session.KComments, nil, "Turn your answer to "+label+" into review comments", src.ID)
	m.showAgent, m.tab = true, tabChat
	m.flashAgent("asking the agent for comments…")
}

func (m *reviewModel) copyLastMessage() {
	t := m.answerForAction()
	if t == nil {
		ts := m.sess.Chat.Turns
		if len(ts) > 0 {
			t = ts[len(ts)-1]
		}
	}
	if t == nil || strings.TrimSpace(t.Answer) == "" {
		m.flashAgentErr("nothing to copy yet")
		return
	}
	m.copy(t.Answer, "agent message")
}

// askRewrite asks how the agent should change a comment, then asks it. The
// new text waits on the comment for y (accept) or n (reject).
func (m *reviewModel) askRewrite(c *session.Comment) {
	if m.isRemote(c) {
		return
	}
	id := c.ID
	m.overlay = newInputOverlay("Rewrite comment", "How should the agent change it?", rewritePresets, func(m *reviewModel, s string) {
		if cc := m.sess.Comment(id); cc != nil {
			m.rewriteComment(cc, s)
			m.flashAgent("agent is rewriting the comment…")
		}
	})
}

func (m *reviewModel) rewriteComment(c *session.Comment, instruction string) {
	c.Rewriting = true
	c.Proposed = ""
	m.enqueue(session.KRewrite, &session.Ref{Kind: "file", Path: c.Path, Start: c.Line, Side: c.Side}, instruction, c.ID)
	m.boxCache = map[string][]string{}
	m.buildRows()
}
