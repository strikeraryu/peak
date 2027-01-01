package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/filter"
	"github.com/strikeraryu/peak/internal/session"
)

// overlay is a modal box drawn over the review screen.
type overlay interface {
	update(m *reviewModel, msg tea.KeyMsg) (closed bool, cmd tea.Cmd)
	view(m *reviewModel, w, h int) []string
}

// keyHint renders "key label" pairs the way the hint bar does: the key in
// colour, its label grey.
func keyHint(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, sKey.Render(pairs[i])+" "+sDim.Render(pairs[i+1]))
	}
	return strings.Join(parts, "  ")
}

func modal(title string, body []string, w int, footer string) []string {
	inner := w - 4
	lines := []string{""}
	for _, l := range body {
		lines = append(lines, " "+fit(l, inner))
	}
	if footer != "" {
		if !strings.Contains(footer, "\x1b") { // plain hints are dim; a styled one (a question) keeps its colours
			footer = sDim.Render(footer)
		}
		lines = append(lines, "", " "+fit(footer, inner))
	}
	lines = append(lines, "")
	return box(title, lines, w, len(lines)+2, true)
}

// --- help ---

type helpOverlay struct{ scroll int }

func (o *helpOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		o.scroll++
	case "k", "up":
		o.scroll = max(o.scroll-1, 0)
	case "ctrl+d", "pgdown", " ":
		o.scroll += 10
	case "ctrl+u", "pgup":
		o.scroll = max(o.scroll-10, 0)
	default:
		return true, nil
	}
	return false, nil
}

func (o *helpOverlay) view(m *reviewModel, w, h int) []string {
	groups := []string{"View", "Move", "Review", "Panels", "Agent", "Comments", "General"}
	var cols [][]string
	for _, g := range groups {
		col := []string{sSection.Render(g)}
		for _, b := range defaultBindings {
			if b.group != g {
				continue
			}
			keys := m.keys.byAction[b.action]
			var ks []string
			for _, k := range keys {
				ks = append(ks, displayKey(k))
			}
			col = append(col, sKey.Render(fmt.Sprintf("%-10s", strings.Join(ks, " ")))+" "+sFg.Render(b.help))
		}
		cols = append(cols, col)
	}
	bw := min(w-4, 110)
	colW := (bw - 6) / 2
	// Two columns: fill left then right.
	var left, right []string
	for i, c := range cols {
		if i%2 == 0 {
			left = append(left, c...)
			left = append(left, "")
		} else {
			right = append(right, c...)
			right = append(right, "")
		}
	}
	n := max(len(left), len(right))
	var body []string
	body = append(body, sDim.Render("Keys can be remapped in ~/.config/peak/config.toml under [keys], e.g. reviewed = [\"r\", \"space\"]."), "")
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, fit(l, colW)+"  "+fit(r, colW))
	}
	maxH := h - 6
	o.scroll = clamp(o.scroll, 0, max(len(body)-maxH, 0))
	end := min(o.scroll+maxH, len(body))
	return modal("Keys", body[o.scroll:end], bw, keyHint("j/k", "scroll")+sDim.Render("  any other key closes"))
}

// --- filters ---

type filterOverlay struct {
	sel    int
	input  textinput.Model
	adding bool
}

func newFilterOverlay(m *reviewModel) *filterOverlay {
	ti := textinput.New()
	ti.Placeholder = "glob, e.g. **/*.pb.go or migrations/**"
	ti.Prompt = "glob: "
	ti.CharLimit = 200
	return &filterOverlay{input: ti}
}

func (o *filterOverlay) items(m *reviewModel) int {
	return len(filter.Presets) + len(m.sess.Filters.Globs)
}

func (o *filterOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	f := &m.sess.Filters
	if o.adding {
		switch msg.String() {
		case "enter":
			g := strings.TrimSpace(o.input.Value())
			if g != "" {
				f.Globs = append(f.Globs, g)
				m.invalidate()
				m.save()
			}
			o.adding = false
			o.input.SetValue("")
			o.input.Blur()
			return false, nil
		case "esc":
			o.adding = false
			o.input.Blur()
			return false, nil
		}
		var cmd tea.Cmd
		o.input, cmd = o.input.Update(msg)
		return false, cmd
	}
	n := o.items(m)
	switch msg.String() {
	case "j", "down":
		o.sel = clamp(o.sel+1, 0, n-1)
	case "k", "up":
		o.sel = clamp(o.sel-1, 0, n-1)
	case " ", "enter", "x":
		if o.sel < len(filter.Presets) {
			name := filter.Presets[o.sel].Name
			f.Presets[name] = !f.Presets[name]
			f.Off = false // changing a filter turns filtering back on
			m.invalidate()
			m.save()
		}
	case "a":
		o.adding = true
		o.input.Focus()
		return false, textinput.Blink
	case "d", "backspace":
		if i := o.sel - len(filter.Presets); i >= 0 && i < len(f.Globs) {
			f.Globs = append(f.Globs[:i], f.Globs[i+1:]...)
			o.sel = clamp(o.sel, 0, o.items(m)-1)
			m.invalidate()
			m.save()
		}
	case "h":
		f.ShowHidden = !f.ShowHidden
		m.invalidate()
		m.save()
	case "s":
		rc := m.cfg.Repo(m.sess.Repo)
		rc.FilterGlobs = append([]string(nil), f.Globs...)
		if rc.Path == "" {
			rc.Path = m.sess.RepoPath
		}
		m.cfg.SetRepo(m.sess.Repo, rc)
		var on []string
		for _, p := range filter.Presets {
			if f.Presets[p.Name] {
				on = append(on, p.Name)
			}
		}
		m.cfg.DefaultPresets = on
		if err := m.cfg.Save(); err != nil {
			m.flashErr("could not save config: " + err.Error())
		} else {
			m.flash("saved as defaults for " + m.sess.Repo)
		}
	case "esc", "q", "F":
		return true, nil
	}
	return false, nil
}

func (o *filterOverlay) view(m *reviewModel, w, h int) []string {
	f := m.sess.Filters
	counts := map[string]int{}
	for _, file := range m.files {
		for _, p := range filter.Presets {
			for _, g := range p.Globs {
				if filter.Match(g, file.Path()) {
					counts[p.Name]++
					break
				}
			}
		}
		for _, g := range f.Globs {
			if filter.Match(g, file.Path()) {
				counts["glob:"+g]++
			}
		}
	}
	bw := min(w-4, 72)
	var body []string
	body = append(body, sSection.Render("Presets"))
	for i, p := range filter.Presets {
		check := sDim.Render("[ ]")
		if f.Presets[p.Name] {
			check = sGreen.Render("[x]")
		}
		cur := "  "
		if i == o.sel {
			cur = sAccent.Render("▌ ")
		}
		body = append(body, cur+check+" "+fmt.Sprintf("%-16s", p.Label)+sDim.Render(fmt.Sprintf("%3d files  %s", counts[p.Name], trunc(strings.Join(p.Globs[:min(3, len(p.Globs))], " "), bw-40))))
	}
	body = append(body, "", sSection.Render("Custom globs"))
	if len(f.Globs) == 0 {
		body = append(body, sDim.Render("  none · a to add"))
	}
	for i, g := range f.Globs {
		cur := "  "
		if len(filter.Presets)+i == o.sel {
			cur = sAccent.Render("▌ ")
		}
		body = append(body, cur+sGreen.Render("[x]")+" "+fmt.Sprintf("%-30s", g)+sDim.Render(fmt.Sprintf("%3d files", counts["glob:"+g])))
	}
	if o.adding {
		body = append(body, "", "  "+o.input.View())
	}
	show := "off"
	if f.ShowHidden {
		show = "on"
	}
	body = append(body, "", sDim.Render(fmt.Sprintf("Hidden files: %d · show them in a FILTERED OUT section: %s", len(m.data.sections[secHidden]), show)))
	return modal("Noise filters", body, bw, keyHint("space", "toggle", "a", "add glob", "d", "delete", "h", "show hidden", "s", "save as repo default", "esc", "close"))
}

// --- ask with a reference ---

// The Assist box (a): Ask (a question, or a quick ask, about what you're
// looking at), and below it the summary of the file or folder: what it
// does, and what the PR changed in it.
type askOverlay struct {
	input textinput.Model
	refs  []session.Ref
	sel   int
	path  string // the file the box is about ("" for none)
	dir   string // or the folder (opened on a folder in Explore)
}

// newAskOverlay offers references to what the reviewer is looking at: the
// selected range or cursor line, the file, its folder, and the whole PR.
func newAskOverlay(m *reviewModel) *askOverlay {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "ask about this…"
	ti.CharLimit = 8000
	ti.Focus()
	o := &askOverlay{input: ti}
	add := func(r session.Ref) {
		for _, x := range o.refs {
			if x == r {
				return
			}
		}
		o.refs = append(o.refs, r)
	}
	path := ""
	if m.focus == paneExplorer && m.expCursor < len(m.erows) {
		r := m.erows[m.expCursor]
		switch r.kind {
		case eFile:
			path = m.files[r.node.file].Path()
		case eDir:
			add(session.Ref{Kind: "dir", Path: r.node.path})
			o.dir = r.node.path
		}
	} else if m.view == viewStream && m.cursor < len(m.rows) {
		r := m.rows[m.cursor]
		if r.file >= 0 {
			path = m.files[r.file].Path()
			// The comment under the cursor first.
			if r.kind == rComment {
				if c := m.sess.Comment(r.cid); c != nil {
					start, end := c.Line, 0
					if c.StartLine > 0 && c.StartLine < c.Line {
						start, end = c.StartLine, c.Line
					}
					add(session.Ref{Kind: "comment", Path: c.Path, Start: start, End: end, Side: c.Side, Comment: c.ID})
				}
			}
			// Selected range first, then the cursor line.
			if m.visual >= 0 && m.visual != m.cursor {
				a, b := m.visual, m.cursor
				if a > b {
					a, b = b, a
				}
				s1, l1, ok1 := m.target(m.rows[a])
				s2, l2, ok2 := m.target(m.rows[b])
				if ok1 && ok2 && s1 == s2 && m.rows[a].file == r.file && m.rows[b].file == r.file && !m.watchedSide(r.file, s1) {
					if l1 > l2 {
						l1, l2 = l2, l1
					}
					add(session.Ref{Kind: "file", Path: path, Start: l1, End: l2, Side: s1})
				}
			}
			if side, line, ok := m.target(r); ok && !m.watchedSide(r.file, side) {
				add(session.Ref{Kind: "file", Path: path, Start: line, Side: side})
			}
		}
	}
	o.path = path
	if path != "" {
		add(session.Ref{Kind: "file", Path: path})
		if d := parentDir(path); d != "" {
			add(session.Ref{Kind: "dir", Path: d})
		}
	}
	if sc := m.sess.Scope(); sc.Kind == "dir" {
		add(session.Ref{Kind: "dir", Path: sc.Path})
	}
	add(session.Ref{Kind: "pr"})
	return o
}

// shortRefLabel names a ref by its kind and the end of its path, e.g.
// "Line: …/auth/login.go:12" or "Folder: …/sandbox/". The agent still
// gets the full path.
func shortRefLabel(r session.Ref) string {
	tail := func(p string) string {
		p = strings.TrimSuffix(p, "/")
		if i := strings.LastIndex(p, "/"); i >= 0 {
			return "…/" + p[i+1:]
		}
		return p
	}
	switch r.Kind {
	case "dir":
		return "Folder: " + tail(r.Path) + "/"
	case "file":
		if r.Start == 0 {
			return "File: " + tail(r.Path)
		}
		kind, at := "Line", fmt.Sprintf(":%d", r.Start)
		if r.End > r.Start {
			kind, at = "Lines", fmt.Sprintf(":%d-%d", r.Start, r.End)
		}
		if r.Side == "LEFT" {
			at += " (old)"
		}
		return kind + ": " + tail(r.Path) + at
	case "comment":
		return "Comment: " + tail(r.Path) + fmt.Sprintf(":%d", r.Start)
	}
	return "PR"
}

func parentDir(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return ""
}

func (o *askOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	ref := o.refs[o.sel]
	switch msg.String() {
	case "esc":
		return true, nil
	case "tab":
		o.sel = (o.sel + 1) % len(o.refs)
		return false, nil
	case "shift+tab":
		o.sel = (o.sel - 1 + len(o.refs)) % len(o.refs)
		return false, nil
	case "enter":
		q := strings.TrimSpace(o.input.Value())
		if q == "" {
			return false, nil
		}
		m.visual = -1
		m.ask(&ref, q)
		return true, m.pump()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		qs := m.quickQs()
		if i := int(msg.String()[0] - '1'); o.input.Value() == "" && i < len(qs) {
			m.visual = -1
			note, standards := m.assistContext(ref.Path)
			m.askQuick(&ref, qs[i].Name, m.input().QuickAsk(qs[i].Prompt, &ref, note, standards))
			return true, m.pump()
		}
	}
	var cmd tea.Cmd
	o.input, cmd = o.input.Update(msg)
	return false, cmd
}

func (o *askOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 96)
	// Refs flow left to right as short chips (kind + the end of the path)
	// and wrap only when a line is full, so every one, the selected one
	// included, stays in view.
	var body []string
	const lead = 6 // "ref   "
	line, lineW := "", 0
	for i, r := range o.refs {
		label := shortRefLabel(r)
		if lim := bw - 6 - lead - 2; width(label) > lim {
			label = trunc(label, lim)
		}
		chip := sChipDim.Render(label)
		if i == o.sel {
			chip = sChip.Render(label)
		}
		cw := width(chip)
		if lineW > 0 && lineW+1+cw > bw-6-lead {
			body = append(body, line)
			line, lineW = "", 0
		}
		if lineW > 0 {
			line += " "
			lineW++
		}
		line += chip
		lineW += cw
	}
	body = append(body, line)
	for k := range body {
		if k == 0 {
			body[k] = sDim.Render("ref   ") + body[k]
		} else {
			body[k] = strings.Repeat(" ", lead) + body[k]
		}
	}
	o.input.Width = bw - 8
	body = append(body,
		"",
		sAccent.Render("› ")+o.input.View(),
		"",
	)
	qs := m.quickQs()
	if o.input.Value() == "" && len(qs) > 0 {
		var parts []string
		for i, q := range qs {
			parts = append(parts, sKey.Render(fmt.Sprint(i+1))+" "+q.Name)
		}
		quick := strings.Join(parts, sDim.Render(" · "))
		if width(quick) > bw-6 { // short names when the box is narrow
			parts = parts[:0]
			for i, q := range qs {
				parts = append(parts, sKey.Render(fmt.Sprint(i+1))+" "+trunc(q.Name, max((bw-6)/len(qs)-4, 6)))
			}
			quick = strings.Join(parts, " ")
		}
		body = append(body, quick, "")
	}
	note := "goes into the review chat, which has the PR, your review.md and everything said so far"
	if m.runningTurn() != nil {
		note = "the agent is busy · this will be sent right after the current answer"
	}
	body = append(body, sDim.Render(trunc(note, bw-6)))
	if sum := m.assistBoxLines(o, bw-6, h-len(body)-12); len(sum) > 0 {
		label := " File summary "
		if o.path == "" {
			label = " Folder summary "
		}
		body = append(body, "", sDim.Render("─"+label+strings.Repeat("─", max(bw-6-width(label)-1, 0))))
		body = append(body, sum...)
	}
	keys := keyHint("tab", "change ref", "enter", "send", "esc", "close")
	if len(qs) > 0 {
		keys = keyHint("tab", "change ref", fmt.Sprintf("1-%d", len(qs)), "quick ask", "enter", "send", "esc", "close")
	}
	return modal("Assist", body, bw, keys)
}

// --- one-line input with presets ---

type inputOverlay struct {
	title    string
	prompt   string
	presets  []string
	input    textinput.Model
	onSubmit func(m *reviewModel, s string)
}

func newInputOverlay(title, prompt string, presets []string, onSubmit func(m *reviewModel, s string)) *inputOverlay {
	ti := textinput.New()
	ti.Placeholder = "type an instruction"
	ti.Prompt = ""
	ti.CharLimit = 1000
	ti.Focus()
	return &inputOverlay{title: title, prompt: prompt, presets: presets, input: ti, onSubmit: onSubmit}
}

func (o *inputOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	k := msg.String()
	switch k {
	case "esc":
		return true, nil
	case "enter":
		v := strings.TrimSpace(o.input.Value())
		if v == "" {
			return false, nil
		}
		o.onSubmit(m, v)
		return true, nil
	}
	if o.input.Value() == "" && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		i := int(k[0] - '1')
		if i < len(o.presets) {
			o.onSubmit(m, o.presets[i])
			return true, nil
		}
	}
	var cmd tea.Cmd
	o.input, cmd = o.input.Update(msg)
	return false, cmd
}

func (o *inputOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 80)
	o.input.Width = bw - 8
	body := []string{sDim.Render(o.prompt), "", "> " + o.input.View(), ""}
	if o.input.Value() == "" {
		for i, p := range o.presets {
			body = append(body, sKey.Render(fmt.Sprint(i+1))+" "+p)
		}
	}
	return modal(o.title, body, bw, keyHint("enter", "send", "esc", "cancel"))
}

// --- confirm ---

type confirmOverlay struct {
	title string
	text  string
	onYes func(m *reviewModel) tea.Cmd
}

func (o *confirmOverlay) update(m *reviewModel, msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		return true, o.onYes(m)
	case "n", "N", "esc", "q":
		return true, nil
	}
	return false, nil
}

func (o *confirmOverlay) view(m *reviewModel, w, h int) []string {
	bw := min(w-4, 70)
	var body []string
	for _, p := range strings.Split(o.text, "\n") {
		body = append(body, wrapText(p, bw-6)...)
	}
	return modal(o.title, body, bw, keyHint("y", "confirm", "n", "cancel"))
}
