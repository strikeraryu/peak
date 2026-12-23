package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Mouse selection in the chat: press and drag over the conversation to
// select text; releasing copies it. A plain click selects the message under
// the pointer.

type chatPos struct{ line, col int }

type chatSelection struct {
	on, dragging bool
	a, b         chatPos
	moved        bool
	follow       bool // chatFollow before the drag started
}

var sSelect = lipgloss.NewStyle().Foreground(lipgloss.Color("#1a1b26")).Background(cAccent)

// ordered returns the selection's start and end (end column inclusive).
func (s chatSelection) ordered() (chatPos, chatPos) {
	a, b := s.a, s.b
	if b.line < a.line || (b.line == a.line && b.col < a.col) {
		a, b = b, a
	}
	return a, b
}

// inChatBody reports whether a screen cell is over the chat's message area.
func (m *reviewModel) inChatBody(x, y int) bool {
	return m.tab == tabChat && m.chatAreaH > 0 && x >= m.chatBodyX &&
		y >= m.chatBodyY && y < m.chatBodyY+m.chatAreaH
}

func (m *reviewModel) chatPosAt(x, y int) chatPos {
	row := clamp(y-m.chatBodyY, 0, max(m.chatAreaH-1, 0))
	line := clamp(m.chatScroll+row, 0, max(len(m.chatPlain)-1, 0))
	return chatPos{line: line, col: max(x-m.chatBodyX, 0)}
}

// chatMouse handles presses, drags and releases for selection. It reports
// whether it used the event.
func (m *reviewModel) chatMouse(msg tea.MouseMsg) bool {
	s := &m.csel
	switch msg.Action {
	case tea.MouseActionPress:
		if msg.Button != tea.MouseButtonLeft || !m.inChatBody(msg.X, msg.Y) || len(m.chatPlain) == 0 {
			return false
		}
		m.focus = paneAgent
		p := m.chatPosAt(msg.X, msg.Y)
		*s = chatSelection{on: true, dragging: true, a: p, b: p, follow: m.chatFollow}
		m.chatFollow = false // keep the text still while selecting
		return true
	case tea.MouseActionMotion:
		if !s.dragging {
			return false
		}
		// Dragging past the top or bottom edge scrolls.
		if msg.Y < m.chatBodyY {
			m.chatScroll = max(m.chatScroll-1, 0)
		} else if msg.Y >= m.chatBodyY+m.chatAreaH {
			m.chatScroll++
		}
		s.b = m.chatPosAt(msg.X, msg.Y)
		if s.b != s.a {
			s.moved = true
		}
		return true
	case tea.MouseActionRelease:
		if !s.dragging {
			return false
		}
		s.dragging = false
		if !s.moved {
			// A click: select that message.
			s.on = false
			m.chatFollow = s.follow
			for i := len(m.chatStarts) - 1; i >= 0; i-- {
				if m.chatStarts[i] <= s.a.line {
					m.chatSel = i
					break
				}
			}
			return true
		}
		if text := m.selectedChatText(); text != "" {
			n := strings.Count(text, "\n") + 1
			m.copy(text, fmt.Sprintf("selection · %s", plural(n, "line", "lines")))
		}
		return true
	}
	return false
}

// selectedChatText is the plain text under the selection, without the
// message bar column and with common indentation removed.
func (m *reviewModel) selectedChatText() string {
	a, b := m.csel.ordered()
	var out []string
	for i := a.line; i <= b.line && i < len(m.chatPlain); i++ {
		l := m.chatPlain[i]
		from, to := 1, ansi.StringWidth(l) // column 0 is the message bar
		if i == a.line {
			from = max(a.col, 1)
		}
		if i == b.line {
			to = min(b.col+1, to)
		}
		seg := ""
		if to > from {
			seg = ansi.Cut(l, from, to)
		}
		out = append(out, strings.TrimRight(seg, " "))
	}
	// Remove indentation shared by every non-empty line after the first
	// (the first may start mid-line).
	indent := -1
	for i, l := range out {
		if i == 0 && len(out) > 1 || strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " "))
		if indent < 0 || n < indent {
			indent = n
		}
	}
	for i, l := range out {
		if indent > 0 && (i > 0 || len(out) == 1) && len(l) >= indent {
			out[i] = l[indent:]
		}
	}
	if len(out) > 0 {
		out[0] = strings.TrimLeft(out[0], " ")
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// highlightChatLine paints the selected part of chat line i.
func (m *reviewModel) highlightChatLine(i int, line string, w int) string {
	if !m.csel.on || !m.csel.moved {
		return line
	}
	a, b := m.csel.ordered()
	if i < a.line || i > b.line {
		return line
	}
	from, to := 0, w
	if i == a.line {
		from = a.col
	}
	if i == b.line {
		to = b.col + 1
	}
	lw := ansi.StringWidth(line)
	if lw < to {
		line += strings.Repeat(" ", to-lw)
	}
	if to <= from {
		return line
	}
	plain := m.chatPlain[i]
	if pw := ansi.StringWidth(plain); pw < to {
		plain += strings.Repeat(" ", to-pw)
	}
	return ansi.Cut(line, 0, from) + "\x1b[0m" + sSelect.Render(ansi.Cut(plain, from, to)) + ansi.Cut(line, to, max(lw, to))
}

// --- copy notice ---

type noticeDoneMsg struct{}

const noticeFor = 2 * time.Second

// notify shows a short confirmation in a box at the top right.
func (m *reviewModel) notify(s string) {
	m.notice, m.noticeAt, m.noticePending = s, time.Now(), true
}

func (m *reviewModel) noticeCmd() tea.Cmd {
	if !m.noticePending {
		return nil
	}
	m.noticePending = false
	return tea.Tick(noticeFor+50*time.Millisecond, func(time.Time) tea.Msg { return noticeDoneMsg{} })
}

func (m *reviewModel) placeNotice(out []string) []string {
	if m.notice == "" || time.Since(m.noticeAt) > noticeFor {
		return out
	}
	text := " " + sGreen.Render("✓ ") + sFg.Render(trunc(m.notice, m.width-10)) + " "
	b := box("", []string{text}, width(text)+2, 3, true)
	return placeOver(out, b, max(m.width-width(text)-4, 0), m.headerH()+1)
}
