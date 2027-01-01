package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// width returns the display width of a possibly styled string.
func width(s string) int { return ansi.StringWidth(s) }

// fit truncates or pads a styled string to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw > w {
		return ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-sw)
}

// trunc truncates a styled string to at most w columns without padding.
func trunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s
}

// truncPlain truncates a plain string from the left, keeping the end
// (useful for paths).
func truncLeft(s string, w int) string {
	if runewidth.StringWidth(s) <= w {
		return s
	}
	if w <= 1 {
		return "…"
	}
	r := []rune(s)
	for len(r) > 0 && runewidth.StringWidth(string(r))+1 > w {
		r = r[1:]
	}
	return "…" + string(r)
}

// wrapText word-wraps plain text to w columns, hard-wrapping words longer
// than a line. Existing line breaks are kept.
func wrapText(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		para = strings.TrimRight(expandTabs(para), " ")
		if runewidth.StringWidth(para) <= w {
			out = append(out, para)
			continue
		}
		indent := para[:len(para)-len(strings.TrimLeft(para, " "))]
		if len(indent) > w/2 {
			indent = ""
		}
		line := ""
		lineW := 0
		flush := func() {
			out = append(out, line)
			line, lineW = indent, runewidth.StringWidth(indent)
		}
		line, lineW = indent, len(indent)
		for _, word := range strings.Fields(para) {
			ww := runewidth.StringWidth(word)
			sep := 0
			if lineW > len(indent) {
				sep = 1
			}
			if lineW+sep+ww <= w {
				if sep == 1 {
					line += " "
				}
				line += word
				lineW += sep + ww
				continue
			}
			if lineW > len(indent) {
				flush()
			}
			for ww > w-lineW {
				// Hard-split a word that doesn't fit on a line by itself.
				r := []rune(word)
				n := 0
				cw := 0
				for n < len(r) && cw+runewidth.RuneWidth(r[n]) <= w-lineW {
					cw += runewidth.RuneWidth(r[n])
					n++
				}
				if n == 0 {
					n = 1
				}
				line += string(r[:n])
				flush()
				word = string(r[n:])
				ww = runewidth.StringWidth(word)
			}
			line += word
			lineW += ww
		}
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// expandTabs replaces tabs with spaces.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col += runewidth.RuneWidth(r)
	}
	return b.String()
}

// num formats an integer with thousands separators.
func num(n int) string {
	s := fmt.Sprintf("%d", n)
	if n < 0 {
		return "-" + num(-n)
	}
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// box draws a rounded border around lines with a title in the top edge.
// Lines are fitted to the inner width; the result has exactly h lines.
func box(title string, lines []string, w, h int, focused bool) []string {
	if w < 4 || h < 2 {
		return make([]string, max(h, 0))
	}
	bc := sFaint
	tc := sDim
	if focused {
		bc = sAccent
		tc = sAccentB
	}
	inner := w - 2
	out := make([]string, 0, h)
	if title != "" {
		t := trunc(" "+title+" ", inner-1)
		if !strings.Contains(title, "\x1b") { // styled titles (keyTitle) bring their own colours
			t = tc.Render(t)
		}
		out = append(out, bc.Render("╭─")+t+bc.Render(strings.Repeat("─", max(inner-1-width(t), 0))+"╮"))
	} else {
		out = append(out, bc.Render("╭"+strings.Repeat("─", inner)+"╮"))
	}
	side := bc.Render("│")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, side+fit(l, inner)+side)
	}
	out = append(out, bc.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return out
}

// placeOver places box lines over base lines at (x, y).
func placeOver(base []string, top []string, x, y int) []string {
	out := make([]string, len(base))
	copy(out, base)
	for i, l := range top {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		b := out[row]
		bw := width(b)
		if bw < x {
			b += strings.Repeat(" ", x-bw)
		}
		left := ansi.Truncate(b, x, "")
		right := ansi.TruncateLeft(b, x+width(l), "")
		out[row] = left + "\x1b[0m" + l + "\x1b[0m" + right
	}
	return out
}

func bar(done, total, w int) string {
	if w <= 0 {
		return ""
	}
	if total <= 0 {
		return sDim.Render(strings.Repeat("░", w))
	}
	n := done * w / total
	return sGreen.Render(strings.Repeat("█", n)) + sDim.Render(strings.Repeat("░", w-n))
}

// lipglossBg paints a background behind an already styled line by
// re-applying the background after every reset.
func lipglossBg(s string, c lipgloss.Color) string {
	hex := strings.TrimPrefix(string(c), "#")
	if len(hex) != 6 {
		return s
	}
	var r, g, b int
	fmt.Sscanf(hex, "%02x%02x%02x", &r, &g, &b)
	seq := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, b)
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+seq)
	s = strings.ReplaceAll(s, "\x1b[49m", seq)
	return seq + s + "\x1b[0m"
}

var mdMarks = strings.NewReplacer("**", "", "__", "", "`", "", "~~", "")

// plainPreview is a one-line preview of markdown text without its markup.
func plainPreview(s string) string {
	l := strings.TrimSpace(firstLine(s))
	l = strings.TrimLeft(l, "#> ")
	l = strings.TrimPrefix(strings.TrimPrefix(l, "- "), "* ")
	return mdMarks.Replace(l)
}

// sTitleKey marks the letter of a panel title that is its key (E, D, A, C).
var sTitleKey = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff9e64")).Bold(true).Underline(true) // orange: stands out on the blue title

// keyTitle renders a panel title with the letter of its toggle key
// highlighted (Explore, Agent, Staged Comments), in the box's title colours.
func keyTitle(word, key string, focused bool) string {
	tc := sDim
	if focused {
		tc = sAccentB
	}
	i := -1
	if len(key) == 1 {
		i = strings.Index(word, key)
		if i < 0 {
			i = strings.Index(strings.ToLower(word), strings.ToLower(key))
		}
	}
	if i < 0 {
		return tc.Render(word)
	}
	return tc.Render(word[:i]) + sTitleKey.Render(word[i:i+1]) + tc.Render(word[i+1:])
}
