package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/agent"
	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
	"github.com/strikeraryu/peak/internal/update"
	"github.com/strikeraryu/peak/internal/version"
)

type pickerMode int

const (
	pmList pickerMode = iota
	pmForm
	pmCreating
	pmConfirmDelete
	pmConfirmTakeover // the session is open in another window: open it here?
)

const (
	fPR = iota
	fReview
	fAgent
	fAccess
	fOpening
	fStart
	fCount
)

type pickerModel struct {
	pending  *sessionReadyMsg // waiting on "open it here?" (pmConfirmTakeover)
	cfg      *config.Config
	repoRoot string
	repoName string
	repoErr  string

	sessions []*session.Session
	statuses map[string]*session.PRStatus // by session ID: saved, then refreshed
	sel      int
	mode     pickerMode

	pr          textinput.Model
	review      textinput.Model
	agentName   string
	repoAccess  bool
	opening     bool   // make the Summary in the background (config: assist)
	newVersion  string // a newer peak release, shown on the list ("" none)
	field       int
	completions []string
	err         string
	status      string
	spin        int
	width       int
	height      int
}

// Options are command-line settings for the start screen.
type Options struct {
	PR       string
	ReviewMD string
	Agent    string
	Dir      string
	Summary  bool // make the Summary in the background, even with assist = false
}

func newPicker(cfg *config.Config, opts Options) *pickerModel {
	p := &pickerModel{cfg: cfg, agentName: cfg.DefaultAgent, repoAccess: cfg.RepoAccess}
	dir := opts.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	root, err := gh.RepoRoot(dir)
	if err != nil {
		p.repoErr = "Not inside a git repo. Run peak from the repository you are reviewing (it gives the agent context and stores sessions in .peak/)."
	} else {
		p.repoRoot = root
		p.repoName = gh.RemoteRepo(root)
	}
	p.pr = textinput.New()
	p.pr.Prompt = ""
	p.pr.Placeholder = "https://github.com/owner/repo/pull/123  ·  owner/repo#123  ·  123"
	p.pr.CharLimit = 300
	p.review = textinput.New()
	p.review.Prompt = ""
	p.review.Placeholder = "~/notes/review.md (optional, Tab completes)"
	p.review.CharLimit = 500
	rv := cfg.DefaultReviewMD
	if rc := cfg.Repo(p.repoName); rc.ReviewMD != "" {
		rv = rc.ReviewMD
	}
	if opts.ReviewMD != "" {
		rv = opts.ReviewMD
	}
	p.review.SetValue(rv)
	if opts.Agent != "" {
		p.agentName = opts.Agent
	}
	if opts.PR != "" {
		p.pr.SetValue(opts.PR)
	}
	p.opening = cfg.Assist || opts.Summary
	p.reload()
	if len(p.sessions) == 0 || opts.PR != "" {
		p.openForm()
	}
	return p
}

func (p *pickerModel) reload() {
	if p.repoRoot == "" {
		return
	}
	ss, err := session.List(p.repoName, p.repoRoot)
	if err != nil {
		p.err = err.Error()
	}
	p.sessions = ss
	p.sel = clamp(p.sel, 0, len(ss))
	p.statuses = map[string]*session.PRStatus{}
	for _, s := range ss {
		if st := s.LoadStatus(); st != nil {
			p.statuses[s.ID] = st
		}
	}
}

// prStatusMsg is a session's PR status, fresh from GitHub.
type prStatusMsg struct {
	id string
	st session.PRStatus
}

// refreshStatuses asks GitHub for every listed session's PR status in the
// background; the list shows the saved one until the answer comes.
func (p *pickerModel) refreshStatuses() tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range p.sessions {
		s := s
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			st, err := gh.FetchStatus(ctx, s.Repo, s.Number)
			if err != nil {
				return nil
			}
			ps := toPRStatus(st)
			_ = s.SaveStatus(ps)
			return prStatusMsg{id: s.ID, st: ps}
		})
	}
	return tea.Batch(cmds...)
}

func toPRStatus(st *gh.Status) session.PRStatus {
	ps := session.PRStatus{State: st.State, Draft: st.IsDraft, Decision: st.ReviewDecision, Head: st.HeadRefOid, CheckedAt: time.Now()}
	ps.CIPassed, ps.CIFailed, ps.CIRunning = st.CICounts()
	return ps
}

// ciTag sums up CI: "✓ checks passed", "✗ 2 of 9 failing", "◌ 3 running";
// empty when the PR has no checks.
func ciTag(st *session.PRStatus) string {
	if st == nil {
		return ""
	}
	total := st.CIPassed + st.CIFailed + st.CIRunning
	switch {
	case total == 0:
		return ""
	case st.CIFailed > 0:
		return sRed.Render(fmt.Sprintf("✗ %d of %d checks failing", st.CIFailed, total))
	case st.CIRunning > 0:
		return sYellow.Render(fmt.Sprintf("◌ %d of %d checks running", st.CIRunning, total))
	}
	return sGreen.Render("✓ checks passed")
}

// statusTag is the short PR state shown before each session.
func statusTag(st *session.PRStatus) string {
	if st == nil {
		return sDim.Render(fmt.Sprintf("%-8s", "·"))
	}
	switch {
	case st.State == "MERGED":
		return sAccent2.Render(fmt.Sprintf("%-8s", "✓ merged"))
	case st.State == "CLOSED":
		return sRed.Render(fmt.Sprintf("%-8s", "✗ closed"))
	case st.Draft:
		return sDim.Render(fmt.Sprintf("%-8s", "◌ draft"))
	}
	return sGreen.Render(fmt.Sprintf("%-8s", "● open"))
}

// statusNotes are the extras: review decision and new commits.
func statusNotes(s *session.Session, st *session.PRStatus) string {
	if st == nil {
		return ""
	}
	var parts []string
	switch st.Decision {
	case "APPROVED":
		parts = append(parts, sGreen.Render("approved"))
	case "CHANGES_REQUESTED":
		parts = append(parts, sRed.Render("changes requested"))
	}
	if st.State == "OPEN" && st.Head != "" && s.HeadSHA != "" && st.Head != s.HeadSHA {
		parts = append(parts, sYellow.Render("↻ new commits"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, sDim.Render(" · ")) + sDim.Render(" · ")
}

func (p *pickerModel) openForm() {
	p.mode = pmForm
	p.field = fPR
	p.err = ""
	p.focusField()
}

func (p *pickerModel) focusField() {
	p.pr.Blur()
	p.review.Blur()
	switch p.field {
	case fPR:
		p.pr.Focus()
	case fReview:
		p.review.Focus()
	}
	p.completions = nil
}

type sessionReadyMsg struct {
	sess     *session.Session
	files    []*diff.File
	isNew    bool
	warn     string
	takeover bool // open even though another window has it: that one stops saving
}

func (p *pickerModel) listed(id string) bool {
	for _, s := range p.sessions {
		if s.ID == id {
			return true
		}
	}
	return false
}

// askTakeover asks before opening a session another window has open.
func (p *pickerModel) askTakeover(msg sessionReadyMsg) {
	p.pending = &msg
	p.mode = pmConfirmTakeover
	for i, s := range p.sessions {
		if s.ID == msg.sess.ID {
			p.sel = i
		}
	}
}

type sessionErrMsg struct{ err error }

type pickerTickMsg struct{}

func pickerTick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return pickerTickMsg{} })
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || p == "~" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// complete does shell-like path completion.
func complete(value string) (string, []string) {
	v := expandHome(value)
	dir, base := filepath.Split(v)
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return value, nil
	}
	var matches []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if strings.HasPrefix(n, base) {
			if e.IsDir() {
				n += "/"
			}
			matches = append(matches, n)
		}
	}
	if len(matches) == 0 {
		return value, nil
	}
	common := matches[0]
	for _, mt := range matches[1:] {
		for !strings.HasPrefix(mt, common) {
			common = common[:len(common)-1]
		}
	}
	prefix := value[:len(value)-len(base)]
	if strings.HasPrefix(value, "~") && !strings.HasPrefix(prefix, "~") {
		prefix = value[:strings.LastIndex(value, "/")+1]
	}
	if len(matches) == 1 {
		return prefix + matches[0], nil
	}
	return prefix + common, matches
}

func (p *pickerModel) create() tea.Cmd {
	p.mode = pmCreating
	p.err = ""
	p.status = "Fetching the PR…"
	cfg := p.cfg
	root, repoName := p.repoRoot, p.repoName
	prArg := strings.TrimSpace(p.pr.Value())
	reviewPath := strings.TrimSpace(p.review.Value())
	agentName := p.agentName
	access := p.repoAccess
	opening := p.opening
	return tea.Batch(pickerTick(), func() tea.Msg {
		ref, err := gh.ParseRef(prArg, repoName)
		if err != nil {
			return sessionErrMsg{err}
		}
		id := fmt.Sprintf("%s-pr-%d", strings.ReplaceAll(ref.Repo(), "/", "-"), ref.Number)
		if session.Exists(id) {
			s, err := session.Load(filepath.Join(session.Root(), id))
			if err == nil {
				return openSession(s, false, "resumed your existing session for this PR")
			}
		}
		reviewMD := ""
		if reviewPath != "" {
			b, err := os.ReadFile(expandHome(reviewPath))
			if err != nil {
				return sessionErrMsg{fmt.Errorf("review.md: %w", err)}
			}
			reviewMD = string(b)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		pr, err := gh.FetchPR(ctx, ref)
		if err != nil {
			return sessionErrMsg{err}
		}
		d, err := gh.FetchDiff(ctx, ref, root, pr)
		if err != nil {
			return sessionErrMsg{err}
		}
		s := session.New(root, ref.Repo(), ref.Number)
		s.Title, s.Body, s.URL, s.Author = pr.Title, pr.Body, pr.URL, pr.Author.Login
		s.BaseRef, s.HeadRef, s.BaseSHA, s.HeadSHA = pr.BaseRefName, pr.HeadRefName, pr.BaseRefOid, pr.HeadRefOid
		if reviewPath != "" {
			s.ReviewMDPath = expandHome(reviewPath)
		}
		s.ReviewMD = reviewMD
		s.Agent = agentName
		s.RepoAccess = access
		s.AssistOff = !opening
		for _, name := range cfg.DefaultPresets {
			s.Filters.Presets[name] = true
		}
		s.Filters.Globs = append(s.Filters.Globs, cfg.Repo(ref.Repo()).FilterGlobs...)
		if err := s.SaveDiff(d); err != nil {
			return sessionErrMsg{err}
		}
		if err := s.Save(); err != nil {
			return sessionErrMsg{err}
		}
		warn := ""
		if repoName != "" && !strings.EqualFold(repoName, ref.Repo()) {
			warn = fmt.Sprintf("this checkout is %s but the PR is in %s · the agent's repo context may not match", repoName, ref.Repo())
		}
		return openSession(s, true, warn)
	})
}

// openSession parses the cached diff of a session.
func openSession(s *session.Session, isNew bool, warn string) tea.Msg {
	text, err := s.LoadDiff()
	if err != nil {
		return sessionErrMsg{fmt.Errorf("cached diff missing: %w", err)}
	}
	files, err := diff.Parse(text)
	if err != nil {
		return sessionErrMsg{err}
	}
	return sessionReadyMsg{sess: s, files: files, isNew: isNew, warn: warn}
}

func (p *pickerModel) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case pickerTickMsg:
		if p.mode == pmCreating {
			p.spin++
			return pickerTick()
		}
	case prStatusMsg:
		if p.statuses == nil {
			p.statuses = map[string]*session.PRStatus{}
		}
		st := msg.st
		p.statuses[msg.id] = &st
	case sessionErrMsg:
		p.mode = pmForm
		p.err = msg.err.Error()
		p.focusField()
	case tea.KeyMsg:
		return p.key(msg)
	}
	return nil
}

func (p *pickerModel) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	switch p.mode {
	case pmCreating:
		return nil
	case pmConfirmTakeover:
		msg := p.pending
		p.pending, p.mode = nil, pmList
		if k == "y" && msg != nil {
			msg.takeover = true
			p.mode, p.status = pmCreating, "Opening session…"
			return func() tea.Msg { return *msg }
		}
		return nil
	case pmConfirmDelete:
		if k == "y" && p.sel < len(p.sessions) && p.sessions[p.sel].OpenElsewhere() {
			p.err = "this session is open in another peak window · close it there first"
		} else if k == "y" && p.sel < len(p.sessions) {
			if err := deleteSession(p.sessions[p.sel]); err != nil {
				p.err = err.Error()
			}
			p.reload()
		}
		p.mode = pmList
		return nil
	case pmList:
		n := len(p.sessions) + 1
		switch k {
		case "q", "esc":
			return tea.Quit
		case "j", "down":
			p.sel = clamp(p.sel+1, 0, n-1)
		case "k", "up":
			p.sel = clamp(p.sel-1, 0, n-1)
		case "n":
			p.openForm()
		case "d", "x":
			if p.sel < len(p.sessions) {
				p.mode = pmConfirmDelete
			}
		case "enter", "l":
			if p.sel >= len(p.sessions) {
				p.openForm()
				return nil
			}
			s := p.sessions[p.sel]
			p.mode = pmCreating
			p.status = "Opening session…"
			return func() tea.Msg { return openSession(s, false, "") }
		}
		return nil
	}

	// form
	switch k {
	case "esc":
		if len(p.sessions) > 0 {
			p.mode = pmList
			return nil
		}
		return tea.Quit
	case "ctrl+s":
		return p.submit()
	case "down", "ctrl+n":
		p.field = (p.field + 1) % fCount
		p.focusField()
		return nil
	case "up", "ctrl+p", "shift+tab":
		p.field = (p.field - 1 + fCount) % fCount
		p.focusField()
		return nil
	case "tab":
		if p.field == fReview {
			v, cands := complete(p.review.Value())
			p.review.SetValue(v)
			p.review.CursorEnd()
			p.completions = cands
			return nil
		}
		p.field = (p.field + 1) % fCount
		p.focusField()
		return nil
	case "enter":
		if p.field == fStart || p.field == fPR && strings.TrimSpace(p.pr.Value()) != "" && strings.TrimSpace(p.review.Value()) != "" {
			return p.submit()
		}
		p.field = (p.field + 1) % fCount
		p.focusField()
		return nil
	}
	switch p.field {
	case fPR:
		var cmd tea.Cmd
		p.pr, cmd = p.pr.Update(msg)
		return cmd
	case fReview:
		var cmd tea.Cmd
		p.review, cmd = p.review.Update(msg)
		p.completions = nil
		return cmd
	case fAgent:
		if k == "left" || k == "right" || k == " " || k == "h" || k == "l" {
			if p.agentName == "claude" {
				p.agentName = "codex"
			} else {
				p.agentName = "claude"
			}
		}
	case fAccess:
		if k == "left" || k == "right" || k == " " || k == "h" || k == "l" {
			p.repoAccess = !p.repoAccess
		}
	case fOpening:
		if k == "left" || k == "right" || k == " " || k == "h" || k == "l" {
			p.opening = !p.opening
		}
	}
	return nil
}

func (p *pickerModel) submit() tea.Cmd {
	if p.repoRoot == "" {
		p.err = p.repoErr
		return nil
	}
	if strings.TrimSpace(p.pr.Value()) == "" {
		p.err = "Paste a PR link first."
		p.field = fPR
		p.focusField()
		return nil
	}
	if !agent.Available(p.agentName) {
		p.err = fmt.Sprintf("%s CLI not found on PATH.", p.agentName)
		return nil
	}
	if v := strings.TrimSpace(p.review.Value()); v != "" {
		if _, err := os.Stat(expandHome(v)); err != nil {
			p.err = "review.md not found: " + v
			p.field = fReview
			p.focusField()
			return nil
		}
	}
	return p.create()
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// setLatest notes the latest release: shown when it's newer than this peak.
func (p *pickerModel) setLatest(tag string) {
	p.newVersion = ""
	if update.Newer(tag, version.Current()) {
		p.newVersion = tag
	}
}

func (p *pickerModel) view() []string {
	w := min(p.width-4, 100)
	if w < 40 {
		w = max(p.width, 20)
	}
	var body []string
	repo := p.repoName
	if repo == "" {
		repo = "(no GitHub remote)"
	}
	if p.repoRoot != "" {
		body = append(body, sDim.Render("repo ")+sFg.Render(repo)+sDim.Render("  "+truncLeft(p.repoRoot, w-width(repo)-12)))
	} else {
		body = append(body, sErr.Render(p.repoErr))
	}
	body = append(body, "")
	// A newer peak: on the list and on the new-session form (which is what
	// you see first when a repo has no sessions yet).
	if p.newVersion != "" && p.mode != pmCreating {
		body = append(body, sYellow.Render("✨ "+p.newVersion+" available")+sDim.Render(" · run ")+sKey.Render("peak update"), "")
	}

	switch p.mode {
	case pmCreating:
		body = append(body, sAccent.Render(spinFrames[p.spin%len(spinFrames)]+" ")+sFg.Render(p.status))
	case pmList, pmConfirmDelete, pmConfirmTakeover:
		body = append(body, sSection.Render("RECENT SESSIONS"), "")
		if p.mode == pmConfirmTakeover && p.pending != nil && !p.listed(p.pending.sess.ID) {
			body = append(body, sYellow.Render("#"+fmt.Sprint(p.pending.sess.Number)+" is open in another window. Open it here? That one stops saving.")+"  "+keyHint("y", "open here", "n", "cancel"), "")
		}
		for i, s := range p.sessions {
			cur := "  "
			if i == p.sel {
				cur = sAccent.Render("▌ ")
			}
			prog := fmt.Sprintf("%d/%d reviewed", s.ProgressDone, s.ProgressTotal)
			st := p.statuses[s.ID]
			line1 := cur + statusTag(st) + " " + sBold.Render(fmt.Sprintf("#%d ", s.Number)) + sFg.Render(trunc(s.Title, w-49)) + "  " + bar(s.ProgressDone, s.ProgressTotal, 10) + " " + sDim.Render(prog)
			notes := statusNotes(s, st)
			if s.OpenElsewhere() {
				notes = sYellow.Render("open in another window") + sDim.Render(" · ") + notes
			}
			line2 := "    " + notes + sDim.Render(trunc(fmt.Sprintf("%s · %s · %s · opened %s", s.Repo, s.Agent, s.URL, ago(s.LastOpened)), w-8-width(notes)))
			switch {
			case i == p.sel && p.mode == pmConfirmDelete:
				line2 = "    " + sErr.Render("Delete this session and its notes? y / n")
			case p.mode == pmConfirmTakeover && p.pending != nil && s.ID == p.pending.sess.ID:
				line2 = "    " + sYellow.Render("Open in another window. Open it here? That one stops saving.") + "  " + keyHint("y", "open here", "n", "cancel")
			}
			body = append(body, line1, line2, "")
		}
		cur := "  "
		if p.sel == len(p.sessions) {
			cur = sAccent.Render("▌ ")
		}
		body = append(body, cur+sAccentB.Render("+ New review session"), "")
	case pmForm:
		label := func(i int, s string) string {
			if p.field == i {
				return sAccentB.Render(fmt.Sprintf("%-11s", s))
			}
			return sDim.Render(fmt.Sprintf("%-11s", s))
		}
		p.pr.Width = w - 18
		p.review.Width = w - 18
		body = append(body, sSection.Render("NEW REVIEW SESSION"), "")
		body = append(body, label(fPR, "PR link")+" "+p.pr.View())
		body = append(body, label(fReview, "review.md")+" "+p.review.View())
		if len(p.completions) > 0 {
			c := strings.Join(p.completions[:min(len(p.completions), 8)], "  ")
			if len(p.completions) > 8 {
				c += fmt.Sprintf("  … +%d", len(p.completions)-8)
			}
			body = append(body, strings.Repeat(" ", 12)+sDim.Render(trunc(c, w-14)))
		}
		radio := func(on bool, s string) string {
			if on {
				return sAccent.Render("(•) " + s)
			}
			return sDim.Render("( ) " + s)
		}
		agentLine := radio(p.agentName == "codex", "Codex") + "   " + radio(p.agentName == "claude", "Claude Code")
		body = append(body, label(fAgent, "Agent")+" "+agentLine)
		access := radio(p.repoAccess, "agent may read this repo") + "   " + radio(!p.repoAccess, "diff only")
		body = append(body, label(fAccess, "Context")+" "+access)
		check := sDim.Render("[ ] AI Assist helps you review faster: Notes · Review · Suggestions")
		if p.opening {
			check = sAccent.Render("[x] AI Assist helps you review faster: Notes · Review · Suggestions")
		}
		body = append(body, label(fOpening, "Assist")+" "+check)
		body = append(body, "")
		btn := sChipDim.Render("Start review")
		if p.field == fStart {
			btn = sChip.Render("Start review")
		}
		body = append(body, strings.Repeat(" ", 12)+btn)
		if p.opening {
			body = append(body, "", sDim.Render("On start, the explorer and diffs open right away. Meanwhile Assist reads"),
				sDim.Render("the PR: what it does, an order to review it in, a note on each file, and"),
				sDim.Render("comments it suggests, checked against your review.md and the repo's docs."),
				sDim.Render("Press a on any file for its note and quick questions."))
		} else {
			body = append(body, "", sDim.Render("On start, the explorer and diffs open right away, and the chat starts empty:"),
				sDim.Render("ask the agent anything."))
		}
	}
	if p.err != "" {
		body = append(body, "", sErr.Render(trunc(p.err, w-4)))
	}
	footer := ""
	switch p.mode {
	case pmList:
		footer = keyHint("j/k", "move", "enter", "open", "n", "new", "d", "delete", "q", "quit")
	case pmForm:
		footer = keyHint("↑/↓", "field", "tab", "complete path", "←/→", "toggle", "enter", "next", "ctrl+s", "start", "esc", "back")
	}
	lines := []string{""}
	for _, l := range body {
		lines = append(lines, " "+l)
	}
	if footer != "" {
		lines = append(lines, "", " "+footer)
	}
	lines = append(lines, "")
	b := box("peak · PR review", lines, w, len(lines)+2, true)
	// Center.
	var out []string
	top := max((p.height-len(b))/3, 0)
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	left := strings.Repeat(" ", max((p.width-w)/2, 0))
	for _, l := range b {
		out = append(out, left+l)
	}
	return out
}
