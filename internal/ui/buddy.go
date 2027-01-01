package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/strikeraryu/peak/internal/version"
)

// Peeker, peak's buddy: a small pixel-art head peeking over a ledge in the
// top right corner, with peak's name and version under it. It only looks
// slowly from side to side, so it never pulls your eye from the review.
// It's drawn with half blocks (▀): each cell holds two pixels, so its
// 10×6 pixels, with a pixel of space above and below, take 10 columns and
// 4 rows: under its label, clear of the panels' top border.

const (
	budW, budH = 10, 8 // the head is 6 pixels tall, a pixel of space above and below
	budFrame   = 120 * time.Millisecond
	budMinW    = 110 // narrower terminals don't get the buddy
)

var budPal = map[byte]string{
	'b': "#7aa2f7", 'h': "#c0d3ff", 's': "#5577c4", // head, highlight, shade
	'H': "#89acf8",                 // hands
	'L': "#71717a",                 // the ledge
	'E': "#1a1b26", 'W': "#ffffff", // eyes, glint
}

// The head; the last row is the ledge, with a hand over it each side.
var budMap = []string{
	"...bbbb...",
	".bbhbbbbs.",
	".bhbbbbbs.",
	".bbbbbbbs.",
	"HbbbbbbbsH",
	"HLLLLLLLLH",
}

var budEyes = [2][2]int{{2, 2}, {6, 2}}

// budLook is where the eyes look at frame t: mostly ahead, now and then a
// slow look to the left and later to the right. One round is 12 seconds.
func budLook(t int) int {
	switch p := t % 100; {
	case p >= 34 && p < 50:
		return -1
	case p >= 84:
		return 1
	}
	return 0
}

type budGrid [budH][budW]byte

// budDraw is the picture with the eyes looking dx (-1 left, 0, 1 right).
func budDraw(dx int) budGrid {
	var g budGrid
	for y, row := range budMap {
		for x := 0; x < len(row); x++ {
			if c := row[x]; c != '.' {
				g[y+1][x] = c
			}
		}
	}
	for _, e := range budEyes {
		x, y := e[0]+dx, e[1]+1
		g[y][x], g[y][x+1], g[y+1][x], g[y+1][x+1] = 'W', 'E', 'E', 'E'
	}
	return g
}

var budStyles = map[[2]string]lipgloss.Style{}

// rows turns the picture into lines of half blocks.
func (g budGrid) rows() []string {
	out := make([]string, 0, budH/2)
	for y := 0; y < budH; y += 2 {
		var b strings.Builder
		for x := 0; x < budW; x++ {
			top, bot := budPal[g[y][x]], budPal[g[y+1][x]]
			switch {
			case top == "" && bot == "":
				b.WriteByte(' ')
			case top == "":
				b.WriteString(budStyle(bot, "").Render("▄"))
			default:
				b.WriteString(budStyle(top, bot).Render("▀"))
			}
		}
		out = append(out, b.String())
	}
	return out
}

func budStyle(fg, bg string) lipgloss.Style {
	k := [2]string{fg, bg}
	if st, ok := budStyles[k]; ok {
		return st
	}
	st := lipgloss.NewStyle().Foreground(lipgloss.Color(fg))
	if bg != "" {
		st = st.Background(lipgloss.Color(bg))
	}
	budStyles[k] = st
	return st
}

// --- in the review ---

type buddy struct {
	start   time.Time
	now     func() time.Time
	gen     int       // the latest tick; older ones are dropped
	ticking bool      // a tick is on its way
	nextAt  time.Time // when it lands
}

func newBuddy(now func() time.Time) *buddy {
	if now == nil {
		now = time.Now
	}
	return &buddy{start: now(), now: now}
}

func (b *buddy) frameNo() int { return int(b.now().Sub(b.start) / budFrame) }

type buddyTickMsg struct{ gen int }

func (m *reviewModel) buddyOn() bool {
	return m.bud != nil && m.cfg.Buddy && m.width >= budMinW
}

// buddyLabel is peak's version, plain, then its name, bold in the accent
// colour: above the buddy (or at the right of the title line without it).
func buddyLabel() string { return sFg.Render(version.Current()) + " " + sAccentB.Render("Peak") }

// buddyColW is the width of the column the buddy and its label take.
func buddyColW() int { return max(budW, width(buddyLabel())) }

// buddySync, run after every message, keeps one tick on its way for the
// next time the eyes move. Between moves nothing redraws for it: a look
// lasts seconds.
func (m *reviewModel) buddySync() tea.Cmd {
	if !m.buddyOn() {
		return nil
	}
	b := m.bud
	t := b.frameNo()
	next := t + 1
	for budLook(next) == budLook(t) {
		next++
	}
	at := b.start.Add(time.Duration(next) * budFrame)
	if b.ticking && b.nextAt.Equal(at) {
		return nil
	}
	b.gen++
	b.ticking, b.nextAt = true, at
	gen := b.gen
	return tea.Tick(max(at.Sub(b.now()), time.Millisecond), func(time.Time) tea.Msg { return buddyTickMsg{gen} })
}

func (m *reviewModel) onBuddyTick(msg buddyTickMsg) {
	if m.bud != nil && msg.gen == m.bud.gen {
		m.bud.ticking = false
	}
}

// buddyColumn is the right column of the header: the label, then the
// buddy, each line buddyColW wide and flush with the right edge.
func (m *reviewModel) buddyColumn() []string {
	w := buddyColW()
	out := []string{alignRight(buddyLabel(), w)}
	for _, r := range budDraw(budLook(m.bud.frameNo())).rows() {
		out = append(out, alignRight(r, w))
	}
	return out
}

func alignRight(s string, w int) string {
	return strings.Repeat(" ", max(w-width(s), 0)) + s
}
