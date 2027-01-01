package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/strikeraryu/peak/internal/vimedit"
)

// --- comment box: a small built-in vim editor ---
//
// A new comment starts in insert mode, an existing one in normal mode.
// enter adds a line while typing and saves in normal mode; esc in normal
// mode closes the box. Closing with changes and saving an empty comment
// ask first, in the footer; saving text doesn't.

type editOverlay struct {
	title    string
	ed       *vimedit.Editor
	onSave   func(m *reviewModel, text string)
	onDelete func(m *reviewModel) // saving an existing comment empty: delete it (nil for a new one)
	ask      boxQuestion
	orig     string
	top      int // first screen row shown, to keep the cursor in view

	yank   string // text yanked by the last key, for the system clipboard
	yanked bool
}

// boxQuestion is the y / n question the footer is asking, if any.
type boxQuestion int

const (
	askNone    boxQuestion = iota
	askDiscard             // Close without saving?
	askEmpty               // the text is empty: delete the comment (or, new, close)?
)

var (
	sInsertCursor = lipgloss.NewStyle().Foreground(cAccent)
	sNormalCursor = lipgloss.NewStyle().Background(cAccent2).Foreground(lipgloss.Color("#1a1b26"))
	sSelected     = lipgloss.NewStyle().Background(lipgloss.Color("#33467c"))
)

func newEditOverlay(title, text string, onSave func(m *reviewModel, text string)) *editOverlay {
	mode := vimedit.Normal
	if text == "" {
		mode = vimedit.Insert
	}
	o := &editOverlay{title: title, onSave: onSave, orig: text, ed: vimedit.New(text, mode)}
	o.ed.OnYank = func(s string) { o.yank, o.yanked = s, true }
	return o
}

// idle is normal mode with no half-typed command: where enter saves and
// esc closes.
func (o *editOverlay) idle() bool {
	return o.ed.Mode() == vimedit.Normal && o.ed.Pending() == ""
}

func (o *editOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	k := msg.String()
	if o.ask != askNone {
		switch k {
		case "y", "Y":
			if o.ask == askEmpty && o.onDelete != nil {
				o.onDelete(m)
			}
			return true, nil
		case "n", "N", "esc":
			o.ask = askNone
		}
		return false, nil
	}
	if msg.Paste {
		o.ed.InsertText(string(msg.Runes))
		return false, nil
	}
	switch {
	case k == "ctrl+s", k == "enter" && o.idle():
		if strings.TrimSpace(o.ed.Text()) == "" {
			o.ask = askEmpty // saving nothing: delete (or close) after a y
			return false, nil
		}
		o.onSave(m, o.ed.Text())
		return true, nil
	case k == "esc" && o.idle():
		if o.ed.Text() != o.orig {
			o.ask = askDiscard // written or changed something: ask first
			return false, nil
		}
		return true, nil
	}
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Alt {
		for _, r := range msg.Runes { // fast typing can arrive as one message
			o.ed.Key(string(r))
		}
	} else {
		o.ed.Key(k)
	}
	if o.yanked {
		text, custom := o.yank, m.cfg.ClipboardCmd
		o.yank, o.yanked = "", false
		return false, func() tea.Msg {
			_ = copyToClipboard(text, custom) // the yank still works inside the box without a clipboard
			return nil
		}
	}
	return false, nil
}

func (o *editOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 100)
	height := min(max(h/2, 8), 24)
	rows, curRow := o.render(max(bw-8, 10))
	if curRow < o.top {
		o.top = curRow
	}
	if curRow >= o.top+height {
		o.top = curRow - height + 1
	}
	o.top = max(min(o.top, len(rows)-height), 0)
	body := make([]string, 0, height)
	for i := o.top; i < o.top+height; i++ {
		l := ""
		if i < len(rows) {
			l = rows[i]
		}
		body = append(body, "  "+l)
	}

	mode := o.ed.Mode()
	title := o.title + " · Vim Mode"
	question := func(q, yes, no string) []string {
		// The question takes the hint line's place, so the box doesn't grow.
		return modal(title, body, bw, sYellow.Render(q)+"  "+sKey.Render("y")+sDim.Render(" "+yes+"  ")+sKey.Render("n")+sDim.Render(" "+no))
	}
	switch o.ask {
	case askDiscard:
		return question("Close without saving?", "close", "don't close")
	case askEmpty:
		if o.onDelete != nil {
			return question("The comment is empty. Delete it?", "delete", "keep editing")
		}
		return question("Nothing written. Close without a comment?", "close", "keep editing")
	}
	hint := sDim.Render(mode.String())
	if p := o.ed.Pending(); p != "" {
		hint += sDim.Render(" " + p)
	}
	switch mode {
	case vimedit.Insert:
		hint += "  " + keyHint("enter", "new line", "esc", "normal mode")
	case vimedit.Normal:
		hint += "  " + keyHint("enter", "save", "esc", "close")
	default:
		hint += "  " + keyHint("esc", "back")
	}
	// ctrl+s works in every mode: say so on the right.
	save := keyHint("ctrl+s", "save")
	if gap := bw - 4 - width(hint) - width(save); gap >= 2 {
		hint += strings.Repeat(" ", gap) + save
	}
	return modal(title, body, bw, hint)
}

// render draws the text wrapped to width w, with the cursor and any
// selection, and says which screen row the cursor is on.
func (o *editOverlay) render(w int) (rows []string, curRow int) {
	cur := o.ed.Cursor()
	start, end, linewise, selecting := o.ed.Selection()
	cursorStyle := sNormalCursor
	insert := o.ed.Mode() == vimedit.Insert
	if insert {
		cursorStyle = sInsertCursor
	}
	selected := func(r, c int) bool {
		if !selecting || r < start.Row || r > end.Row {
			return false
		}
		if linewise {
			return true
		}
		p := vimedit.Pos{Row: r, Col: c}
		return !lessPos(p, start) && !lessPos(end, p)
	}

	type cell struct {
		s     string
		w     int
		style int // 0 plain, 1 selected, 2 cursor
	}
	for r, line := range o.ed.Lines() {
		var cells []cell
		col := 0 // screen column, for tabs
		for c := 0; c <= len(line); c++ {
			var s string
			var cw int
			switch {
			case c == len(line) && insert && r == cur.Row && c == cur.Col:
				cells = append(cells, cell{"▏", 1, 2}) // the line cursor, after the last character
				continue
			case c == len(line):
				// Past the end: room for the cursor, or a selected line break.
				if !(r == cur.Row && c == cur.Col) && !selected(r, c) {
					continue
				}
				s, cw = " ", 1
			case line[c] == '\t':
				cw = 8 - col%8
				s = strings.Repeat(" ", cw)
			default:
				s, cw = string(line[c]), runewidth.RuneWidth(line[c])
				if cw == 0 {
					s, cw = " ", 1 // control or combining characters: keep the columns straight
				}
			}
			st := 0
			if selected(r, c) {
				st = 1
			}
			if r == cur.Row && c == cur.Col {
				if insert {
					// Typing: a thin line before the character, like vim.
					cells = append(cells, cell{"▏", 1, 2})
					col++
				} else {
					st = 2
				}
			}
			cells = append(cells, cell{s, cw, st})
			col += cw
		}
		// Wrap the cells into screen rows, at a space where there is one.
		var breaks []int // index of the first cell of each row after the first
		rowStart, used, lastSpace := 0, 0, -1
		for i, c := range cells {
			if used+c.w > w && i > rowStart {
				at := i
				if lastSpace >= rowStart && lastSpace+1 < i {
					at = lastSpace + 1
				}
				breaks = append(breaks, at)
				rowStart, lastSpace = at, -1
				used = 0
				for _, c := range cells[at:i] {
					used += c.w
				}
			}
			if c.s == " " && c.style != 2 {
				lastSpace = i
			}
			used += c.w
		}
		breaks = append(breaks, len(cells))
		from := 0
		for _, to := range breaks {
			var b strings.Builder
			for i := from; i < to; {
				j := i
				var run strings.Builder
				for j < to && cells[j].style == cells[i].style {
					run.WriteString(cells[j].s)
					j++
				}
				switch cells[i].style {
				case 1:
					b.WriteString(sSelected.Render(run.String()))
				case 2:
					curRow = len(rows)
					b.WriteString(cursorStyle.Render(run.String()))
				default:
					b.WriteString(run.String())
				}
				i = j
			}
			rows = append(rows, b.String())
			from = to
		}
	}
	return rows, curRow
}

func lessPos(a, b vimedit.Pos) bool { return a.Row < b.Row || a.Row == b.Row && a.Col < b.Col }
