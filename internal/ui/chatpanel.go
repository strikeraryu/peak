package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/session"
)

func padLines(lines []string, h int) []string {
	if len(lines) > h {
		return lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

func newChatInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "message the agent…"
	ti.CharLimit = 8000
	return ti
}

func (m *reviewModel) selectedTurn() *session.Turn {
	ts := m.sess.Chat.Turns
	if len(ts) == 0 {
		return nil
	}
	m.chatSel = clamp(m.chatSel, 0, len(ts)-1)
	return ts[m.chatSel]
}

func (m *reviewModel) agentTitle(focused bool) string {
	label := "Agent"
	// The chat shows its own spinner; the tab shows one only when that
	// isn't on screen (another tab, or scrolled away).
	if t := m.runningTurn(); t != nil && !(m.tab == tabChat && m.chatRunVisible) {
		label = "Agent " + m.spinner()
	}
	nc := 0
	for _, c := range m.sess.Comments {
		if c.Active() && c.Status != session.CPosted {
			nc++
		}
	}
	tab := func(t rightTab, s string, a Action) string {
		if m.tab == t {
			return keyTitle("[", "", focused) + keyTitle(s, m.keys.key(a), focused) + keyTitle("]", "", focused)
		}
		return keyTitle(s, m.keys.key(a), focused)
	}
	return tab(tabChat, label, aToggleAgent) + keyTitle(" ", "", focused) + tab(tabComments, fmt.Sprintf("Staged Comments %d", nc), aComments)
}

func (m *reviewModel) renderAgentPanel(w, h int) []string {
	if m.tab == tabComments {
		return m.renderComments(w, h)
	}
	return m.renderChat(w, h)
}

// chatLines renders the whole conversation and returns the first line of
// each turn.
func (m *reviewModel) chatLines(w int) ([]string, []int) {
	var lines []string
	var starts []int
	m.chatRunLine = -1
	agentName := "claude"
	if m.sess.Agent == "codex" {
		agentName = "codex"
	}
	for i, t := range m.sess.Chat.Turns {
		starts = append(starts, len(lines))
		sel := i == m.chatSel && m.focus == paneAgent
		bar := " "
		if sel {
			bar = sAccent.Render("▌")
		}
		add := func(s string) { lines = append(lines, bar+s) }

		// The reviewer's message.
		who := sAccent2.Bold(true).Render("you")
		ref := ""
		if t.Ref != nil && t.Kind != session.KReview {
			ref = " " + sChipDim.Render(trunc(t.Ref.Label(), w-12))
		}
		switch {
		case t.Title != "": // a quick ask: its name, not the prompt it sent
			label := "⚡ Quick Ask"
			if t.Ref != nil {
				label += " · " + t.Ref.Label()
			}
			ref = " " + sChipDim.Render(trunc(label, w-12))
		}
		switch t.Kind {
		case session.KComments:
			ref = " " + sChipDim.Render("✎ comments")
		case session.KRewrite:
			ref = " " + sChipDim.Render("↻ rewrite "+trunc(t.Ref.Label(), w-24))
		case session.KReview:
			ref = " " + sChipDim.Render("opening review")
		}
		add(who + ref)
		if t.Title != "" {
			add("  " + sDim.Italic(true).Render(trunc(t.Title, w-4)))
		} else {
			for _, l := range wrapText(t.Question, w-4) {
				add("  " + m.styleRefs(l, sFg))
			}
		}
		add("")

		// The agent's reply.
		head := sCyan.Bold(true).Render(agentName)
		switch t.Status {
		case session.TQueued:
			if t.Interrupted {
				add(head + sDim.Render(" · peak closed before this finished; sending it again"))
			} else {
				add(head + sDim.Render(" · waiting for the previous message"))
			}
		case session.TRunning:
			act := t.Activity
			if act == "" {
				act = "thinking"
			}
			el := time.Since(t.StartedAt).Round(time.Second)
			m.chatRunLine = len(lines)
			add(head + " " + sAccent.Render(m.spinner()) + sDim.Render(" "+trunc(act, w-22)+fmt.Sprintf(" · %s", el)))
			if t.Answer != "" {
				for _, l := range wrapText(t.Answer, w-3) {
					add(" " + l)
				}
				add(sAccent.Render(" ▍"))
			}
		case session.TError, session.TCancelled:
			retry := ""
			if m.canRetry(t) && t == m.selectedTurn() {
				retry = sDim.Render(" · ") + sKey.Render(m.keys.key(aRetry)) + sDim.Render(" retry")
			}
			add(head + sErr.Render(" · "+t.Status) + retry)
			if t.Error != t.Status { // a cancel's message is just "cancelled"
				for _, l := range wrapText(t.Error, w-3) {
					add(" " + sErr.Render(l))
				}
			}
		case session.TDone:
			add(head)
			for _, l := range m.md.render(t.Answer, w-1) {
				add(l)
			}
		}
		lines = append(lines, "")
	}
	return lines, starts
}

func (m *reviewModel) renderChat(w, h int) []string {
	var top []string
	model, effort := m.cfg.Agent(m.sess.Agent)
	if model == "" {
		model = "default model"
	}
	if effort != "" {
		model += " " + effort
	}
	status := sDim.Render(m.sess.Agent + " · " + model)
	if id := m.sess.Chat.SessionID; id != "" {
		status += sDim.Render(" · session " + short(id))
	}
	if q := m.queuedCount(); q > 0 {
		status += sDim.Render(fmt.Sprintf(" · %d waiting", q))
	}
	if n := len(m.sess.Chat.StalePaths); n > 0 {
		status += sYellow.Render(fmt.Sprintf(" · PR updated: %s go with your next message", plural(n, "change", "changes")))
	}
	top = append(top, fit(status, w), sFaint.Render(strings.Repeat("─", w)))

	// Input area.
	var bottom []string
	bottom = append(bottom, sFaint.Render(strings.Repeat("─", w)))
	if m.typing {
		bottom = append(bottom, m.mentionLines(w)...)
		m.chatInput.Width = w - 3
		bottom = append(bottom, sAccent.Render("› ")+m.renderChatInput(w-3))
	} else {
		bottom = append(bottom, sDim.Render("› ")+sKey.Render(m.keys.key(aChatInput))+sDim.Render(" type a message · ")+
			sKey.Render(m.keys.key(aAsk))+sDim.Render(" ask about what you're on"))
	}
	areaH := h - len(top) - len(bottom)
	if areaH < 1 {
		return padLines(top, h)
	}

	var body []string
	if len(m.sess.Chat.Turns) == 0 {
		body = []string{"", sDim.Render(" No messages yet."), "",
			" " + sKey.Render(m.keys.key(aAsk)) + sDim.Render(" ask about the file, lines or folder"),
			sDim.Render("   you're on"),
			" " + sKey.Render(m.keys.key(aChatInput)) + sDim.Render(" just type a message"),
		}
	} else {
		lines, starts := m.chatLines(w)
		maxScroll := max(len(lines)-areaH, 0)
		if m.chatFollow {
			m.chatScroll = maxScroll
		}
		if m.chatJump {
			m.chatScroll = starts[clamp(m.chatSel, 0, len(starts)-1)]
			m.chatJump = false
		}
		m.chatScroll = clamp(m.chatScroll, 0, maxScroll)
		end := min(m.chatScroll+areaH, len(lines))
		m.chatPlain = m.chatPlain[:0]
		for _, l := range lines {
			m.chatPlain = append(m.chatPlain, ansi.Strip(l))
		}
		m.chatStarts = starts
		m.chatBodyY += len(top)
		m.chatAreaH = areaH
		m.chatRunVisible = m.chatRunLine >= m.chatScroll && m.chatRunLine < end
		for i := m.chatScroll; i < end; i++ {
			body = append(body, m.highlightChatLine(i, lines[i], w))
		}
		if maxScroll > 0 && !m.chatFollow && len(body) > 0 {
			ind := sDim.Render(fmt.Sprintf(" %d%% ", m.chatScroll*100/maxScroll))
			body[0] = fit(body[0], w-width(ind)) + ind
		}
	}
	out := append(top, padLines(body, areaH)...)
	return append(out, bottom...)
}

// chatKey handles keys in the chat tab.
func (m *reviewModel) chatKey(k string) (tea.Cmd, bool) {
	km := m.keys
	n := len(m.sess.Chat.Turns)
	t := m.selectedTurn()
	switch {
	case km.is(k, aChatInput), km.is(k, aSelect) && t == nil:
		return m.startTyping(), true
	case km.is(k, aDown):
		if m.chatSel >= n-1 {
			m.chatFollow = true
		} else {
			m.chatSel++
			m.chatFollow, m.chatJump = false, true
		}
	case km.is(k, aUp):
		m.chatSel = clamp(m.chatSel-1, 0, n-1)
		m.chatFollow, m.chatJump = false, true
	case km.is(k, aScrollDown):
		m.chatFollow = false
		m.chatScroll += 3
	case km.is(k, aScrollUp):
		m.chatFollow = false
		m.chatScroll = max(m.chatScroll-3, 0)
	case km.is(k, aPageDown):
		m.chatFollow = false
		m.chatScroll += m.bodyH() / 2
	case km.is(k, aPageUp):
		m.chatFollow = false
		m.chatScroll = max(m.chatScroll-m.bodyH()/2, 0)
	case km.is(k, aTop):
		m.chatFollow = false
		m.chatSel, m.chatScroll = 0, 0
	case km.is(k, aBottom):
		m.chatSel = n - 1
		m.chatFollow = true
	case km.is(k, aRetry) && m.canRetry(t):
		return m.retryTurn(t), true
	case km.is(k, aCancel):
		if t != nil && (t.Status == session.TQueued || t.Status == session.TRunning) {
			m.cancelTurn(t)
		} else {
			m.cancelLast()
		}
	case km.is(k, aSelect):
		// enter shows the message's @ref in the diff; with nothing to show,
		// it starts typing.
		if t != nil && t.Ref != nil && (t.Ref.Kind == "file" || t.Ref.Kind == "comment") {
			if t.Ref.Start > 0 {
				m.gotoLine(t.Ref.Path, t.Ref.Side, t.Ref.Start)
			} else {
				m.gotoFile(m.fileIndex(t.Ref.Path), false)
			}
		} else {
			return m.startTyping(), true
		}
	default:
		return nil, false
	}
	return nil, true
}

func (m *reviewModel) startTyping() tea.Cmd {
	m.showAgent, m.tab, m.focus = true, tabChat, paneAgent
	m.typing = true
	m.chatFollow = true
	return tea.Batch(m.chatInput.Focus(), m.loadRepoFiles())
}

// typingKey handles keys while the chat input has focus.
func (m *reviewModel) typingKey(msg tea.KeyMsg) tea.Cmd {
	if m.mentionKey(msg.String()) {
		return nil
	}
	switch msg.String() {
	case "up", "down":
		m.recallSent(msg.String() == "up")
		return nil
	case "esc":
		m.hist = chatHistory{}
		m.typing = false
		m.chatInput.Blur()
		return nil
	case "enter":
		q := strings.TrimSpace(m.chatInput.Value())
		if q == "" {
			return nil
		}
		m.chatInput.SetValue("")
		m.mention = mentionState{closed: -1}
		m.hist = chatHistory{}
		m.enqueue(session.KChat, nil, q, "")
		return m.pump()
	}
	var cmd tea.Cmd
	m.chatInput, cmd = m.chatInput.Update(msg)
	m.updateMention()
	return cmd
}

// canRetry: a failed or stopped message can be sent again; r acts on the
// message under the cursor, and only that one shows "r retry", so the
// chat isn't full of them. The cursor sits on the last message by default.
func (m *reviewModel) canRetry(t *session.Turn) bool {
	return t != nil && (t.Status == session.TError || t.Status == session.TCancelled)
}

// agentKey routes keys for the right panel.
func (m *reviewModel) agentKey(k string) (tea.Cmd, bool) {
	if m.tab == tabComments {
		return m.commentsKey(k)
	}
	return m.chatKey(k)
}

// chatHistory walks back through the messages you sent, like a shell.
type chatHistory struct {
	on    bool
	idx   int    // index into sentMessages, newest last
	draft string // what you were typing before going back
}

// sentMessages are the messages you typed in this review, oldest first,
// without repeats in a row.
func (m *reviewModel) sentMessages() []string {
	var out []string
	for _, t := range m.sess.Chat.Turns {
		if t.Kind != session.KChat || t.Title != "" || strings.TrimSpace(t.Question) == "" {
			continue
		}
		if len(out) > 0 && out[len(out)-1] == t.Question {
			continue
		}
		out = append(out, t.Question)
	}
	return out
}

// recallSent puts an earlier (up) or later (down) sent message in the input.
// Going past the newest brings back what you were typing.
func (m *reviewModel) recallSent(up bool) {
	sent := m.sentMessages()
	if len(sent) == 0 {
		return
	}
	h := &m.hist
	switch {
	case up && !h.on:
		h.on, h.idx, h.draft = true, len(sent)-1, m.chatInput.Value()
	case up:
		h.idx = max(h.idx-1, 0)
	case !h.on:
		return
	case h.idx < len(sent)-1:
		h.idx++
	default:
		m.chatInput.SetValue(h.draft)
		m.chatInput.CursorEnd()
		m.hist = chatHistory{}
		m.mention.items = nil
		return
	}
	m.chatInput.SetValue(sent[h.idx])
	m.chatInput.CursorEnd()
	m.mention.items = nil
}
