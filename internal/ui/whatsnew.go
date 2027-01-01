package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/version"
	"github.com/strikeraryu/peak/internal/whatsnew"
)

// newsBox is the What's New box shown over everything the first time peak
// opens after an update. It takes keys until it's closed.
type newsBox struct {
	entries []whatsnew.Entry
	welcome []whatsnew.Line // set for a new user: Welcome to peak instead
	scroll  int
}

// key handles a key; it reports whether the box closed.
func (n *newsBox) key(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "esc", "enter", "q":
		_ = whatsnew.MarkSeen(version.Current())
		return true
	case "j", "down":
		n.scroll++
	case "k", "up":
		n.scroll = max(n.scroll-1, 0)
	}
	return false
}

func (n *newsBox) view(w, h int) []string {
	bw := min(w-4, 76)
	var body []string
	title, footer := "What's New ✨", keyHint("enter / esc", "close")
	tail := sDim.Render("  full list in CHANGELOG.md")
	if n.welcome != nil {
		title, footer, tail = "Welcome to peak ✨", keyHint("enter / esc", "start"), ""
		body = n.welcomeBody(bw)
	}
	for i, e := range n.entries {
		if i > 0 {
			body = append(body, "")
		}
		body = append(body, sAccentB.Render(e.Version))
		for _, it := range e.Items {
			// Wrap the plain text, then colour the keys, so colour codes
			// don't count as width.
			open := false
			for j, l := range wrapText(it, bw-10) {
				lead := sAccent.Render("  • ")
				if j > 0 {
					lead = "    "
				}
				var r string
				r, open = renderTicks(l, open)
				body = append(body, lead+r)
			}
		}
	}
	room := max(min(len(body), h-8), 3)
	more := len(body) > room
	if more {
		room-- // a line for the more markers
	}
	n.scroll = min(n.scroll, max(len(body)-room, 0))
	shown := append([]string{}, body[n.scroll:min(n.scroll+room, len(body))]...)
	if more {
		var m []string
		if n.scroll > 0 {
			m = append(m, "↑ more")
		}
		if n.scroll+room < len(body) {
			m = append(m, "↓ more")
		}
		mark := strings.Join(m, "  ")
		shown = append(shown, strings.Repeat(" ", max(bw-6-width(mark), 0))+sDim.Render(mark))
		footer = keyHint("j/k", "scroll") + "  " + footer
	}
	return modal(title, shown, bw, footer+tail)
}

// welcomeBody lays out the welcome lines: paragraphs wrapped, rows with
// their labels in a column.
func (n *newsBox) welcomeBody(bw int) []string {
	const labelW = 10
	var body []string
	for _, l := range n.welcome {
		if l.Text == "" && l.Label == "" {
			body = append(body, "")
			continue
		}
		lead, rest := "", ""
		tw := bw - 6
		if l.Label != "" {
			lead = sAccentB.Render(fmt.Sprintf("%-*s", labelW, l.Label))
			rest = strings.Repeat(" ", labelW)
			tw -= labelW
		}
		open := false
		for j, part := range wrapText(l.Text, tw) {
			var r string
			r, open = renderTicks(part, open)
			if j == 0 {
				body = append(body, lead+r)
			} else {
				body = append(body, rest+r)
			}
		}
	}
	return body
}

// renderTicks shows `code` spans as keys. open says a span began on an
// earlier line; it returns whether one is still open at the end.
func renderTicks(s string, open bool) (string, bool) {
	parts := strings.Split(s, "`")
	for i := range parts {
		if open {
			parts[i] = sKey.Render(parts[i])
		}
		if i < len(parts)-1 {
			open = !open
		}
	}
	return strings.Join(parts, ""), open
}
