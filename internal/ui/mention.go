package ui

import (
	"context"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Typing @ in the chat suggests files: the PR's files and folders first,
// then the rest of the repo (from peak's checkout of the PR branch).

const mentionShown = 6

type mentionState struct {
	start  int // rune index of the @ in the input
	query  string
	items  []string
	sel    int
	closed int // start of an @ the user closed with esc (-1: none)
}

type repoFilesMsg struct{ files []string }

// loadRepoFiles lists the repo's files once, in the background.
func (m *reviewModel) loadRepoFiles() tea.Cmd {
	if m.repoFiles != nil || m.repoFilesLoading || !m.sess.RepoAccess {
		return nil
	}
	m.repoFilesLoading = true
	dir := m.sess.HeadDir()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-files").Output()
		if err != nil {
			return repoFilesMsg{files: []string{}}
		}
		return repoFilesMsg{files: strings.Split(strings.TrimSpace(string(out)), "\n")}
	}
}

// updateMention looks at the word under the cursor: an @ at the start or
// after a space, with no space after it, opens the suggestions.
func (m *reviewModel) updateMention() {
	r := []rune(m.chatInput.Value())
	pos := min(m.chatInput.Position(), len(r))
	i := pos - 1
	for i >= 0 && r[i] != '@' && r[i] != ' ' {
		i--
	}
	if i < 0 || r[i] != '@' || (i > 0 && r[i-1] != ' ') || i == m.mention.closed {
		m.mention.items = nil
		if i < 0 || r[i] != '@' {
			m.mention.closed = -1
		}
		return
	}
	q := string(r[i+1 : pos])
	if m.mention.items != nil && m.mention.start == i && m.mention.query == q {
		return
	}
	m.mention.start, m.mention.query, m.mention.sel = i, q, 0
	m.mention.items = m.mentionMatches(q)
}

// mentionMatches ranks candidates for a query: PR files and folders before
// other repo files; a match in the file name before one in the path; then
// fuzzy (letters in order).
func (m *reviewModel) mentionMatches(q string) []string {
	q = strings.ToLower(q)
	type cand struct {
		p     string
		score int
	}
	seen := map[string]bool{}
	var cs []cand
	add := func(p string, boost int) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		s := matchScore(strings.ToLower(p), q)
		if s < 0 {
			return
		}
		if strings.HasSuffix(p, "/") {
			s += 50 // the folder before the files in it
		}
		cs = append(cs, cand{p, s + boost})
	}
	for _, f := range m.files {
		add(f.Path(), 1000)
		for d := path.Dir(f.Path()); d != "." && d != "/"; d = path.Dir(d) {
			add(d+"/", 1000)
		}
	}
	for _, p := range m.repoFiles {
		add(p, 0)
	}
	sort.SliceStable(cs, func(a, b int) bool {
		if cs[a].score != cs[b].score {
			return cs[a].score > cs[b].score
		}
		return len(cs[a].p) < len(cs[b].p)
	})
	// A folder is followed by its own files, so "@verify" gives the verify/
	// folder and then what's in it.
	out := make([]string, 0, 50)
	used := make([]bool, len(cs))
	for i := 0; i < len(cs) && len(out) < 50; i++ {
		if used[i] {
			continue
		}
		used[i] = true
		out = append(out, cs[i].p)
		if !strings.HasSuffix(cs[i].p, "/") {
			continue
		}
		for j := i + 1; j < len(cs) && len(out) < 50; j++ {
			if !used[j] && !strings.HasSuffix(cs[j].p, "/") && strings.HasPrefix(cs[j].p, cs[i].p) {
				used[j] = true
				out = append(out, cs[j].p)
			}
		}
	}
	return out
}

func matchScore(p, q string) int {
	if q == "" {
		return 0
	}
	base := path.Base(strings.TrimSuffix(p, "/"))
	switch {
	case strings.HasPrefix(base, q):
		return 400
	case strings.Contains(base, q):
		return 300
	case strings.Contains(p, q):
		return 200
	}
	// Fuzzy: every letter of q, in order.
	j := 0
	for i := 0; i < len(p) && j < len(q); i++ {
		if p[i] == q[j] {
			j++
		}
	}
	if j == len(q) {
		return 100
	}
	return -1
}

// mentionKey handles keys while suggestions are open. It reports whether it
// used the key.
func (m *reviewModel) mentionKey(k string) bool {
	if len(m.mention.items) == 0 {
		return false
	}
	n := len(m.mention.items)
	switch k {
	case "down", "ctrl+n":
		m.mention.sel = (m.mention.sel + 1) % n
	case "up", "ctrl+p":
		m.mention.sel = (m.mention.sel - 1 + n) % n
	case "tab", "enter":
		m.acceptMention(m.mention.items[m.mention.sel])
	case "esc":
		m.mention.closed = m.mention.start
		m.mention.items = nil
	default:
		return false
	}
	return true
}

// acceptMention replaces "@query" with "@path " (no space after a folder,
// so you can keep going into it).
func (m *reviewModel) acceptMention(p string) {
	r := []rune(m.chatInput.Value())
	pos := min(m.chatInput.Position(), len(r))
	ins := "@" + p
	if !strings.HasSuffix(p, "/") {
		ins += " "
	}
	out := string(r[:m.mention.start]) + ins + string(r[pos:])
	m.chatInput.SetValue(out)
	m.chatInput.SetCursor(m.mention.start + len([]rune(ins)))
	m.mention.items = nil
	m.updateMention() // a folder keeps suggesting what's inside it
}

// mentionLines draws the suggestions above the input.
func (m *reviewModel) mentionLines(w int) []string {
	items := m.mention.items
	if len(items) == 0 {
		return nil
	}
	first := 0
	if m.mention.sel >= mentionShown {
		first = m.mention.sel - mentionShown + 1
	}
	var out []string
	for i := first; i < len(items) && i < first+mentionShown; i++ {
		p := truncLeft(items[i], w-4)
		if i == m.mention.sel {
			out = append(out, sSelect.Render(fit(" › "+p, w)))
		} else {
			out = append(out, sDim.Render("   ")+sFg.Render(p))
		}
	}
	more := ""
	if len(items) >= 50 {
		more = " · 50+ matches"
	} else if len(items) > mentionShown {
		more = " · " + plural(len(items), "match", "matches")
	}
	out = append(out, trunc(" "+keyHint("↑↓", "choose", "tab", "insert", "esc", "close")+sDim.Render(more), w))
	return out
}

// sRef is how an @reference looks in the chat.
var sRef = lipgloss.NewStyle().Foreground(cCyan).Bold(true)

// refRe finds @ words: an @ at the start or after a space.
var refRe = regexp.MustCompile(`(^|\s)(@\S+)`)

// lineSuffix is an optional :12 or :12-20 after a path.
var lineSuffix = regexp.MustCompile(`:\d+(-\d+)?$`)

// refLen says how much of an @word is a real reference: "@path", maybe
// with ":12-20", for a file or folder in the PR or the repo. Trailing
// punctuation (a comma, a full stop) isn't part of it. 0: not a reference.
func (m *reviewModel) refLen(word string) int {
	p := strings.TrimPrefix(word, "@")
	for p != "" {
		bare := lineSuffix.ReplaceAllString(p, "")
		if m.knownPath(bare) {
			return 1 + len(p)
		}
		if !strings.ContainsAny(p[len(p)-1:], ".,;:!?)]}'\"") {
			return 0
		}
		p = p[:len(p)-1]
	}
	return 0
}

// knownPath reports whether p is a file or folder of the PR or the repo.
func (m *reviewModel) knownPath(p string) bool {
	if m.refSet == nil {
		m.refSet = map[string]bool{}
		for _, f := range m.files {
			m.refSet[f.Path()] = true
			for d := path.Dir(f.Path()); d != "." && d != "/"; d = path.Dir(d) {
				m.refSet[d+"/"] = true
				m.refSet[d] = true
			}
		}
		for _, f := range m.repoFiles {
			m.refSet[f] = true
			for d := path.Dir(f); d != "." && d != "/"; d = path.Dir(d) {
				if m.refSet[d] {
					break
				}
				m.refSet[d+"/"] = true
				m.refSet[d] = true
			}
		}
	}
	return m.refSet[p]
}

// styleRefs renders a line with its real @references in the ref colour;
// an @ followed by anything else stays plain.
func (m *reviewModel) styleRefs(line string, base lipgloss.Style) string {
	idx := refRe.FindAllStringSubmatchIndex(line, -1)
	if idx == nil {
		return base.Render(line)
	}
	var b strings.Builder
	last := 0
	for _, x := range idx {
		start, end := x[4], x[5]
		n := m.refLen(line[start:end])
		if n == 0 {
			continue
		}
		b.WriteString(base.Render(line[last:start]))
		b.WriteString(sRef.Render(line[start : start+n]))
		last = start + n
	}
	b.WriteString(base.Render(line[last:]))
	return b.String()
}

// renderChatInput draws the chat input with @references highlighted and a
// block cursor, scrolled so the cursor stays in view.
func (m *reviewModel) renderChatInput(w int) string {
	r := []rune(m.chatInput.Value())
	pos := min(m.chatInput.Position(), len(r))
	if len(r) == 0 {
		return sCursor.Render(" ") + sDim.Render(m.chatInput.Placeholder)
	}
	// Window of runes that fits, keeping the cursor visible.
	first := 0
	for ansi.StringWidth(string(r[first:pos]))+1 > w {
		first++
	}
	last := pos
	for last < len(r) && ansi.StringWidth(string(r[first:last+1]))+1 <= w {
		last++
	}
	text := string(r[first:last])
	styled := m.styleRefs(text, sFg)
	// Put the cursor on top: split the styled line at the cursor column.
	col := ansi.StringWidth(string(r[first:pos]))
	under := " "
	if pos < len(r) {
		under = string(r[pos])
	}
	left := ansi.Cut(styled, 0, col)
	right := ansi.Cut(styled, col+ansi.StringWidth(under), ansi.StringWidth(text)+1)
	return left + sCursor.Render(under) + right
}

var sCursor = lipgloss.NewStyle().Background(cAccent).Foreground(lipgloss.Color("#1a1b26")) // the blue of the rest of the panel
