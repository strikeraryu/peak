package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/diff"
)

// y copies the relative path; Y opens this menu of other things to copy
// about the file, folder or lines under the cursor.

type copyItem struct{ label, text string }

type copyOverlay struct {
	title string
	items []copyItem
	sel   int
}

// copyRelPath is y: the repo-relative path of the file or folder.
func (m *reviewModel) copyRelPath() {
	_, label := m.targetFiles()
	if label == "" {
		return
	}
	rel := strings.TrimSuffix(label, "/")
	m.copy(rel, rel)
}

// openCopyMenu is Y.
func (m *reviewModel) openCopyMenu() {
	title, items := m.copyChoices()
	if len(items) == 0 {
		return
	}
	m.overlay = &copyOverlay{title: title, items: items}
}

// webBase is the repo's web address (https://github.com/owner/name), from
// the PR's URL.
func (m *reviewModel) webBase() string {
	u := m.sess.URL
	if i := strings.LastIndex(u, "/pull/"); i > 0 {
		return u[:i]
	}
	return ""
}

func (m *reviewModel) copyChoices() (string, []copyItem) {
	var items []copyItem
	add := func(label, text string) {
		if text != "" {
			items = append(items, copyItem{label, text})
		}
	}
	web := m.webBase()
	if m.focus == paneExplorer {
		idx, label := m.targetFiles()
		switch {
		case label == "":
			return "", nil
		case strings.HasSuffix(label, "/"):
			rel := strings.TrimSuffix(label, "/")
			add("relative path", rel)
			add("path in the PR checkout", m.checkoutPath(rel, false))
			if web != "" {
				add("GitHub link to the folder", web+"/tree/"+m.sess.HeadSHA+"/"+urlPath(rel))
			}
			add("PR link", m.sess.URL)
			return "Copy · " + label, items
		default:
			return m.fileChoices(m.files[idx[0]], "", 0, 0, "")
		}
	}
	if m.cursor >= len(m.rows) {
		return "", nil
	}
	r := m.rows[m.cursor]
	if r.file < 0 || r.file >= len(m.files) {
		add("PR link", m.sess.URL)
		return "Copy", items
	}
	side, start, end, code := m.copyLines()
	return m.fileChoices(m.files[r.file], side, start, end, code)
}

// copyLines is the line or visual range under the cursor: its side, first
// and last line numbers (0 when not on a line) and its code.
func (m *reviewModel) copyLines() (side string, start, end int, code string) {
	r := m.rows[m.cursor]
	side, end, ok := m.target(r)
	if !ok {
		return "", 0, 0, ""
	}
	start = end
	a, b := m.cursor, m.cursor
	if m.visual >= 0 && m.visual != m.cursor && m.visual < len(m.rows) {
		a, b = min(m.visual, m.cursor), max(m.visual, m.cursor)
		s1, l1, ok1 := m.target(m.rows[a])
		s2, l2, ok2 := m.target(m.rows[b])
		if m.rows[a].file == r.file && m.rows[b].file == r.file && ok1 && ok2 && s1 == side && s2 == side {
			start, end = min(l1, l2), max(l1, l2)
		} else {
			a, b = m.cursor, m.cursor
		}
	}
	var lines []string
	last := -1
	for i := a; i <= b; i++ {
		row := m.rows[i]
		s, n, ok := m.target(row)
		if !ok || s != side || n == last {
			continue // wrapped rows of one line, or the other side
		}
		last = n
		left, right := m.lineAt(row)
		switch {
		case side == "RIGHT" && right != nil && !right.Extra:
			lines = append(lines, right.Text)
		case left != nil:
			lines = append(lines, left.Text)
		}
	}
	return side, start, end, strings.Join(lines, "\n")
}

func (m *reviewModel) fileChoices(f *diff.File, side string, start, end int, code string) (string, []copyItem) {
	var items []copyItem
	add := func(label, text string) {
		if text != "" {
			items = append(items, copyItem{label, text})
		}
	}
	old := side == "LEFT" || f.Status == diff.Deleted
	p, sha := f.Path(), m.sess.HeadSHA
	if old {
		sha = m.sess.BaseSHA
		if f.OldPath != "" {
			p = f.OldPath
		}
	}
	at, anchor, hash := "", "", ""
	if start > 0 {
		s := "R"
		if side == "LEFT" {
			s = "L"
		}
		at, anchor, hash = fmt.Sprintf(":%d", start), fmt.Sprintf("%s%d", s, start), fmt.Sprintf("#L%d", start)
		if end > start {
			at += fmt.Sprintf("-%d", end)
			anchor += fmt.Sprintf("-%s%d", s, end)
			hash += fmt.Sprintf("-L%d", end)
		}
	}
	title := "Copy · " + p + at
	if side == "LEFT" {
		title += " (old)"
	}
	if at != "" {
		add("relative path:line", p+at)
	}
	add("relative path", p)
	add("path in the PR checkout", m.checkoutPath(p, old)+at)
	if web := m.webBase(); web != "" {
		sum := sha256.Sum256([]byte(f.Path()))
		add("link in the PR's Files changed", m.sess.URL+"/files#diff-"+hex.EncodeToString(sum[:])+anchor)
		add("permalink at this commit", web+"/blob/"+sha+"/"+urlPath(p)+hash)
	}
	add("the code", code)
	add("PR link", m.sess.URL)
	return title, items
}

// urlPath escapes what a path can't carry in a URL as-is.
func urlPath(p string) string {
	return strings.NewReplacer("%", "%25", " ", "%20", "#", "%23", "?", "%3F").Replace(p)
}

func (o *copyOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	k := msg.String()
	switch k {
	case "esc", "q", "Y":
		return true, nil
	case "j", "down", "tab":
		o.sel = (o.sel + 1) % len(o.items)
	case "k", "up", "shift+tab":
		o.sel = (o.sel - 1 + len(o.items)) % len(o.items)
	case "enter", "y":
		m.visual = -1
		m.copy(o.items[o.sel].text, o.items[o.sel].label)
		return true, nil
	default:
		if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(o.items) {
			it := o.items[k[0]-'1']
			m.visual = -1
			m.copy(it.text, it.label)
			return true, nil
		}
	}
	return false, nil
}

func (o *copyOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 100)
	lw := 0
	for _, it := range o.items {
		lw = max(lw, width(it.label))
	}
	var body []string
	for i, it := range o.items {
		preview := strings.ReplaceAll(it.text, "\n", " ⏎ ")
		label := it.label + strings.Repeat(" ", lw-width(it.label))
		line := sKey.Render(fmt.Sprintf("%d", i+1)) + "  " + label + "  " + sDim.Render(trunc(preview, max(bw-lw-12, 10)))
		if i == o.sel {
			line = sAccent.Render("›") + " " + line
		} else {
			line = "  " + line
		}
		body = append(body, line)
	}
	return modal(trunc(o.title, bw-6), body, bw, keyHint("1-9 / enter", "copy", "j/k", "move", "esc", "close"))
}
