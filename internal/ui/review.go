package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

type pane int

const (
	paneExplorer pane = iota
	paneStream
	paneAgent
)

type rightTab int

const (
	tabChat rightTab = iota
	tabComments
)

type viewKind int

const (
	viewStream viewKind = iota
	viewSummary
)

// reviewModel is the main review screen.
type reviewModel struct {
	cfg  *config.Config
	keys *keymap
	sess *session.Session
	ref  gh.PRRef

	files  []*diff.File
	byPath map[string]int
	data   layoutData

	width, height int
	focus         pane
	showExplorer  bool
	uiRestored    bool // panels came from the session, not the defaults
	showAgent     bool
	maximized     bool
	tab           rightTab
	view          viewKind

	// stream
	rows      []srow
	rowsWidth int
	placed    bool
	rowCache  map[rowKey]string
	rowCacheW int
	sized     bool
	cursor    int
	top       int
	visual    int
	hunkCache map[int][]diff.Hunk
	pairCache map[[2]int][]diff.Pair
	boxCache  map[string][]string
	expand    map[string]map[int]int
	content   map[string][]string
	loading   map[string]bool
	objectsOK bool

	// explorer
	erows     []erow
	expCursor int
	expTop    int
	collapsed map[string]bool

	// right panel
	chatSel          int
	chatScroll       int
	chatFollow       bool
	chatJump         bool
	typing           bool
	chatInput        textinput.Model
	mention          mentionState // @ suggestions while typing in the chat
	hist             chatHistory  // up/down through messages you sent
	repoFiles        []string     // every file in the PR checkout, for @
	repoFilesLoading bool
	refSet           map[string]bool // known paths, for colouring @refs
	commentSel       int
	detailScroll     int
	summarySel       int
	summaryTop       int

	// the agent conversation: at most one message runs at a time
	run *running

	overlay  overlay
	toast    string
	toastErr bool
	toastAt  time.Time
	// agentNote is a message about the agent, shown in the Agent panel's
	// bottom border instead of the general one.
	agentNote     string
	agentNoteAt   time.Time
	agentNoteKind noteKind
	// reviewUndo holds recent presses of r, newest last, for u.
	reviewUndo []reviewStep
	// escArmedAt is the first esc to stop the agent, waiting for the second.
	escArmedAt time.Time
	// toastPending asks for a redraw once the message has had its time.
	toastPending bool
	newHead      string
	prStatus     *session.PRStatus // PR state and CI, from GitHub every few minutes
	refreshing   bool
	submitting   bool
	hl           *highlighter
	md           *mdRenderer
	spin         int
	ticking      bool

	// chat geometry from the last frame, for mouse selection
	chatPlain      []string
	chatStarts     []int
	chatBodyX      int
	chatBodyY      int
	chatAreaH      int
	chatRunLine    int  // line of the running message's spinner, -1 if none
	chatRunVisible bool // that line is on screen
	csel           chatSelection

	notice        string
	noticeAt      time.Time
	noticePending bool

	blurred bool // the terminal (or tmux pane) isn't focused

	exit exitKind
}

type exitKind int

const (
	exitNone exitKind = iota
	exitQuit
	exitPicker
)

func newReviewModel(cfg *config.Config, s *session.Session, files []*diff.File, isNew bool) *reviewModel {
	ref := gh.PRRef{Number: s.Number}
	if parts := strings.SplitN(s.Repo, "/", 2); len(parts) == 2 {
		ref.Owner, ref.Name = parts[0], parts[1]
	}
	m := &reviewModel{
		cfg: cfg, keys: newKeymap(cfg.Keys), sess: s, ref: ref, files: files,
		byPath:       map[string]int{},
		focus:        paneStream,
		showExplorer: true, showAgent: true,
		visual:    -1,
		hunkCache: map[int][]diff.Hunk{}, pairCache: map[[2]int][]diff.Pair{}, boxCache: map[string][]string{},
		expand: map[string]map[int]int{}, content: map[string][]string{}, loading: map[string]bool{},
		collapsed:  map[string]bool{},
		chatInput:  newChatInput(),
		mention:    mentionState{closed: -1},
		chatFollow: true,
		hl:         newHighlighter(cfg.Theme),
		md:         newMDRenderer(),
	}
	for i, f := range files {
		m.byPath[f.Path()] = i
	}
	if s.Layout == "" && cfg.Layout != "auto" {
		s.Layout = cfg.Layout
	}
	s.LastOpened = time.Now()
	m.recompute()
	m.buildExplorer()
	if isNew {
		m.view = viewStream
	}
	m.restoreUI()
	return m
}

// uiState is the screen as it is now, to store in the session.
func (m *reviewModel) uiState() session.UI {
	u := session.UI{Saved: true, Explorer: m.showExplorer, Agent: m.showAgent, Maximized: m.maximized}
	u.Tab = map[rightTab]string{tabChat: "agent", tabComments: "comments"}[m.tab]
	u.Focus = map[pane]string{paneExplorer: "explore", paneStream: "diff", paneAgent: "agent"}[m.focus]
	u.View = map[viewKind]string{viewSummary: "summary", viewStream: "diff"}[m.view]
	for k, v := range m.collapsed {
		if v {
			u.Collapsed = append(u.Collapsed, k)
		}
	}
	sort.Strings(u.Collapsed)
	return u
}

// saveUIIfChanged stores panel and focus changes right away, so they
// survive even if peak is closed without q.
func (m *reviewModel) saveUIIfChanged() {
	if m.exit != exitNone {
		return
	}
	if u := m.uiState(); !reflect.DeepEqual(u, m.sess.UI) {
		m.save()
	}
}

// restoreUI puts the screen back the way the session was left.
func (m *reviewModel) restoreUI() {
	u := m.sess.UI
	if !u.Saved {
		return
	}
	m.uiRestored = true
	m.showExplorer, m.showAgent, m.maximized = u.Explorer, u.Agent, u.Maximized
	if u.Tab == "comments" {
		m.tab = tabComments
	}
	switch u.View {
	case "summary":
		m.view = viewSummary
	case "diff":
		m.view = viewStream
	}
	switch u.Focus {
	case "explore":
		if m.showExplorer {
			m.focus = paneExplorer
		}
	case "agent":
		if m.showAgent {
			m.focus = paneAgent
		}
	}
	for _, k := range u.Collapsed {
		m.collapsed[oldFoldKey(k)] = true
	}
	m.buildExplorer()
}

func (m *reviewModel) init(isNew bool) tea.Cmd {
	m.prStatus = m.sess.LoadStatus() // the last known status, until GitHub answers
	cmds := []tea.Cmd{m.fetchObjects(), m.checkHead(), headTicker()}
	if isNew && m.sess.OpeningReview {
		m.startOpening()
	} else if n := m.interruptedCount(); n > 0 {
		m.flash(fmt.Sprintf("picking up %s left unfinished when peak closed", plural(n, "message", "messages")))
	}
	m.save()
	cmds = append(cmds, m.pump(), m.ensureTick(), m.toastCmd())
	return tea.Batch(cmds...)
}

// --- persistence ---

func (m *reviewModel) save() {
	m.updateProgress()
	m.sess.UI = m.uiState()
	if err := m.sess.Save(); err != nil {
		m.flashErr("save failed: " + err.Error())
	}
}

func (m *reviewModel) flash(s string) {
	m.toast, m.toastErr, m.toastAt, m.toastPending = s, false, time.Now(), true
}

func (m *reviewModel) flashErr(s string) {
	m.toast, m.toastErr, m.toastAt, m.toastPending = s, true, time.Now(), true
}

// invalidate rebuilds every derived structure.
func (m *reviewModel) invalidate() {
	m.hunkCache = map[int][]diff.Hunk{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.recompute()
	m.buildExplorer()
	m.buildRows()
}

// --- geometry ---

func (m *reviewModel) headerH() int {
	h := 5
	if m.newHead != "" {
		h++
	}
	return h
}

func (m *reviewModel) bodyH() int { return max(m.height-m.headerH()-2, 3) }

func (m *reviewModel) explorerW() int {
	if !m.showExplorer || (m.maximized && m.focus != paneExplorer) {
		return 0
	}
	if m.maximized {
		return m.width
	}
	w := m.cfg.ExplorerWidth
	limit := m.width / 3
	if m.width < 120 {
		limit = m.width / 4
	}
	if w > limit {
		w = limit
	}
	return max(w, 18)
}

func (m *reviewModel) agentW() int {
	if !m.showAgent || (m.maximized && m.focus != paneAgent) {
		return 0
	}
	if m.maximized {
		return m.width
	}
	return max(m.width*m.cfg.AgentPanelWidth/100, 30)
}

func (m *reviewModel) streamW() int {
	if m.maximized {
		if m.focus == paneStream {
			return m.width
		}
		return 0
	}
	return max(m.width-m.explorerW()-m.agentW(), 20)
}

func (m *reviewModel) resize(w, h int) {
	if !m.sized && w > 0 {
		// Narrow terminals start with the agent panel tucked away; A shows
		// it. A session that was left with it open or closed keeps that.
		if !m.uiRestored {
			m.showAgent = w >= 110
		}
		m.sized = true
	}
	m.width, m.height = w, h
	m.boxCache = map[string][]string{}
	m.buildRows()
}

// --- focus and scope ---

func (m *reviewModel) panes() []pane {
	var ps []pane
	if m.showExplorer {
		ps = append(ps, paneExplorer)
	}
	ps = append(ps, paneStream)
	if m.showAgent {
		ps = append(ps, paneAgent)
	}
	return ps
}

func (m *reviewModel) panelShown(p pane) bool {
	for _, x := range m.panes() {
		if x == p {
			return true
		}
	}
	return false
}

// movePane moves focus to the next panel; tab wraps around, h/l stop at the
// edges.
func (m *reviewModel) movePane(d int, wrap bool) {
	ps := m.panes()
	cur := 0
	for i, p := range ps {
		if p == m.focus {
			cur = i
		}
	}
	next := cur + d
	if wrap {
		next = (next + len(ps)) % len(ps)
	}
	m.focus = ps[clamp(next, 0, len(ps)-1)]
	if m.maximized {
		m.buildRows()
	}
}

func (m *reviewModel) pushScope(sc session.Scope) {
	if sc == m.sess.Scope() {
		return
	}
	m.sess.Scopes = append(m.sess.Scopes, sc)
	m.afterScopeChange()
}

func (m *reviewModel) widenScope() bool {
	if len(m.sess.Scopes) == 0 {
		return false
	}
	m.sess.Scopes = m.sess.Scopes[:len(m.sess.Scopes)-1]
	m.afterScopeChange()
	return true
}

func (m *reviewModel) afterScopeChange() {
	m.view = viewStream
	m.cursor, m.top = 0, 0
	m.visual = -1
	m.recompute()
	m.buildExplorer()
	m.buildRows()
	// Land on the first file.
	for i, r := range m.rows {
		if r.kind == rFile {
			m.cursor = i
			break
		}
	}
	m.ensureVisible()
	m.syncExplorer()
	m.save()
}

// --- file states ---

// setStates applies a state to files and keeps the cursor on the next file
// to review.
func (m *reviewModel) setStates(idx []int, state string) {
	if len(idx) == 0 {
		return
	}
	affected := map[int]bool{}
	for _, i := range idx {
		affected[i] = true
	}
	// If the diff cursor's file moves to another section (e.g. To review →
	// Reviewed), the cursor doesn't follow it: it goes on to the next file
	// that stays where you are reading.
	cf := m.cursorFile()
	nextFile := -1
	if cf >= 0 && affected[cf] {
		order := m.data.sections[m.sectionOf(cf)]
		pos := -1
		for k, i := range order {
			if i == cf {
				pos = k
			}
		}
		for k := pos + 1; pos >= 0 && k < len(order); k++ {
			if !affected[order[k]] {
				nextFile = order[k]
				break
			}
		}
		for k := pos - 1; pos >= 0 && nextFile < 0 && k >= 0; k-- {
			if !affected[order[k]] {
				nextFile = order[k]
				break
			}
		}
	}
	oldSec := -1
	if cf >= 0 {
		oldSec = m.sectionOf(cf)
	}
	expRow := m.expCursor
	off, screenOff := 0, m.cursor-m.top
	if cf >= 0 {
		off = m.cursor - m.rowOfFile(cf)
	}
	for _, i := range idx {
		f := m.files[i]
		m.sess.SetState(f.Path(), state, f.Hash())
	}
	m.recompute()
	m.buildExplorer()
	m.buildRows()
	target := cf
	if cf >= 0 && m.sectionOf(cf) != oldSec && nextFile >= 0 {
		target = nextFile
	}
	if target >= 0 {
		if r := m.rowOfFile(target); r >= 0 {
			if target != cf {
				m.cursor, m.top = r, r
			} else {
				// Same file: keep the same line at the same place on screen.
				m.cursor = clamp(r+off, 0, len(m.rows)-1)
				m.top = max(m.cursor-screenOff, 0)
			}
			m.ensureVisible()
		}
	}
	if m.focus == paneExplorer {
		// Stay on the same explorer row: it now shows the next item.
		m.expCursor = clamp(expRow, 0, max(len(m.erows)-1, 0))
	} else {
		m.syncExplorer()
	}
	m.save()
}

// reviewStep is one press of r, so u can put it back.
type reviewStep struct {
	prev                   map[string]string // path → state before
	updated                map[string]bool   // paths that had the ↻ updated tag
	cursor, top, expCursor int
}

const maxUndo = 50

// undoReview puts back the files the last r changed, and the cursor where
// it was when you pressed it.
func (m *reviewModel) undoReview() {
	if len(m.reviewUndo) == 0 {
		m.flash("nothing to undo")
		return
	}
	st := m.reviewUndo[len(m.reviewUndo)-1]
	m.reviewUndo = m.reviewUndo[:len(m.reviewUndo)-1]
	n := 0
	for _, f := range m.files {
		if prev, ok := st.prev[f.Path()]; ok {
			m.sess.SetState(f.Path(), prev, f.Hash())
			if st.updated[f.Path()] {
				if m.sess.Updated == nil {
					m.sess.Updated = map[string]bool{}
				}
				m.sess.Updated[f.Path()] = true
			}
			n++
		}
	}
	m.recompute()
	m.buildExplorer()
	m.buildRows()
	m.cursor = clamp(st.cursor, 0, max(len(m.rows)-1, 0))
	m.top = clamp(st.top, 0, max(len(m.rows)-1, 0))
	m.ensureVisible()
	if m.focus == paneExplorer {
		m.expCursor = clamp(st.expCursor, 0, max(len(m.erows)-1, 0))
	} else {
		m.syncExplorer()
	}
	m.save()
	m.flash(fmt.Sprintf("undone · %s back as they were", plural(n, "file", "files")))
}

// toggleState sets state on files, or clears it when all already have it.
func (m *reviewModel) toggleState(idx []int, state string) {
	if len(idx) > 0 {
		st := reviewStep{prev: map[string]string{}, updated: map[string]bool{}, cursor: m.cursor, top: m.top, expCursor: m.expCursor}
		for _, i := range idx {
			p := m.files[i].Path()
			st.prev[p] = m.sess.State(p)
			if m.sess.Updated[p] {
				st.updated[p] = true
			}
		}
		m.reviewUndo = append(m.reviewUndo, st)
		if len(m.reviewUndo) > maxUndo {
			m.reviewUndo = m.reviewUndo[1:]
		}
	}
	all := len(idx) > 0
	for _, i := range idx {
		if m.sess.State(m.files[i].Path()) != state {
			all = false
		}
	}
	if all {
		m.setStates(idx, session.Unreviewed)
		m.flash(fmt.Sprintf("cleared %s", plural(len(idx), "file", "files")))
		return
	}
	m.setStates(idx, state)
	m.flash(fmt.Sprintf("%s → %s", plural(len(idx), "file", "files"), state))
}

// targetFiles returns the files the current pane points at: a folder's files
// in the explorer, or the cursor file in the stream.
func (m *reviewModel) targetFiles() ([]int, string) {
	if m.focus == paneExplorer && m.expCursor < len(m.erows) {
		r := m.erows[m.expCursor]
		switch r.kind {
		case eFile:
			return []int{r.node.file}, m.files[r.node.file].Path()
		case eDir:
			var out []int
			walkFiles(r.node, func(n *treeNode) { out = append(out, n.file) })
			return out, r.node.path + "/"
		}
		// Section headers are deliberately not a target: one stray key
		// shouldn't mark a whole section.
		return nil, ""
	}
	if fi := m.cursorFile(); fi >= 0 {
		return []int{fi}, m.files[fi].Path()
	}
	return nil, ""
}

// --- stream movement ---

func (m *reviewModel) moveCursor(d int) {
	// One step per line: the extra rows of a wrapped line are skipped.
	step := 1
	if d < 0 {
		step, d = -1, -d
	}
	for ; d > 0; d-- {
		i := m.cursor + step
		for i > 0 && i < len(m.rows) && m.rows[i].wrap > 0 {
			i += step
		}
		if i < 0 || i >= len(m.rows) {
			break
		}
		m.cursor = i
	}
	m.cursor = clamp(m.cursor, 0, len(m.rows)-1)
	m.ensureVisible()
	m.syncExplorer()
}

func (m *reviewModel) jumpFile(d int) {
	i := m.cursor + d
	for i >= 0 && i < len(m.rows) {
		if m.rows[i].kind == rFile {
			m.cursor = i
			m.top = i
			m.ensureVisible()
			m.syncExplorer()
			return
		}
		i += d
	}
}

func (m *reviewModel) jumpHunk(d int) {
	i := m.cursor + d
	for i >= 0 && i < len(m.rows) {
		if m.rows[i].kind == rHunk {
			m.cursor = i
			if i < m.top || i >= m.top+m.streamH() {
				m.top = i - 2
			}
			m.ensureVisible()
			m.syncExplorer()
			return
		}
		i += d
	}
}

func (m *reviewModel) gotoFile(fi int, focusStream bool) {
	if fi < 0 {
		return
	}
	if m.folded(fi) && m.sectionOf(fi) != secHidden {
		m.sess.Folded[m.files[fi].Path()] = false
	}
	if !m.sectionVisible(m.sectionOf(fi)) {
		if m.sectionOf(fi) == secReviewed {
			m.sess.HideReviewed = false
		} else {
			m.sess.Filters.ShowHidden = true
		}
		m.recompute()
		m.buildExplorer()
	}
	m.buildRows()
	if r := m.rowOfFile(fi); r >= 0 {
		m.cursor = r
		m.top = r
		m.ensureVisible()
	}
	m.view = viewStream
	if focusStream {
		m.focus = paneStream
	}
	m.syncExplorer()
}

// gotoLine moves the stream cursor to a file line (used by comments and
// chat refs). Focus stays where it was, so you can keep going through the
// list and watch the diff follow.
func (m *reviewModel) gotoLine(path, side string, line int) {
	keep := m.focus
	defer func() {
		if m.panelShown(keep) {
			m.focus = keep
		}
	}()
	fi := m.fileIndex(path)
	if fi < 0 {
		m.flashErr(path + " is not in this PR")
		return
	}
	if !m.sess.Scope().Contains(path) {
		m.sess.Scopes = nil
		m.recompute()
		m.buildExplorer()
	}
	if _, hidden := m.data.hidden[fi]; hidden && !m.sess.Filters.ShowHidden {
		m.sess.Filters.ShowHidden = true
		m.recompute()
		m.buildExplorer()
	}
	m.gotoFile(fi, true)
	for i := m.cursor; i < len(m.rows) && m.rows[i].file == fi; i++ {
		r := m.rows[i]
		if r.kind != rLine && r.kind != rPair {
			continue
		}
		left, right := m.lineAt(r)
		if (side == "LEFT" && left != nil && left.OldNo == line && left.Kind != diff.Add) ||
			(side != "LEFT" && right != nil && right.NewNo == line) {
			m.cursor = i
			m.top = i - m.streamH()/3
			m.ensureVisible()
			return
		}
	}
}

// --- browser ---

func (m *reviewModel) prURL() string {
	if m.sess.URL != "" {
		return m.sess.URL
	}
	return fmt.Sprintf("https://github.com/%s/pull/%d", m.sess.Repo, m.sess.Number)
}

func (m *reviewModel) openPR() {
	if err := openInBrowser(m.prURL()); err != nil {
		m.flashErr("could not open the browser: " + err.Error() + " · " + m.prURL())
		return
	}
	m.notify(fmt.Sprintf("Opened #%d in the browser", m.sess.Number))
}

// --- copy ---

func (m *reviewModel) copy(text, what string) {
	if err := copyToClipboard(text, m.cfg.ClipboardCmd); err != nil {
		m.flashErr("copy failed: " + err.Error())
		return
	}
	m.notify("Copied " + what)
}

// --- expand context ---

func contentKey(sha, path string) string { return sha + ":" + path }

// contentFor returns the new-side file lines (or old side for deletions).
func (m *reviewModel) contentFor(f *diff.File) ([]string, bool) {
	sha, p := m.sess.HeadSHA, f.NewPath
	if f.Status == diff.Deleted {
		sha, p = m.sess.BaseSHA, f.OldPath
	}
	lines, ok := m.content[contentKey(sha, p)]
	return lines, ok
}

type contentMsg struct {
	key   string
	lines []string
	err   error
}

func (m *reviewModel) loadContent(f *diff.File) tea.Cmd {
	sha, p := m.sess.HeadSHA, f.NewPath
	if f.Status == diff.Deleted {
		sha, p = m.sess.BaseSHA, f.OldPath
	}
	key := contentKey(sha, p)
	if _, ok := m.content[key]; ok || m.loading[key] {
		return nil
	}
	m.loading[key] = true
	dir := m.sess.RepoPath
	ref := m.ref
	sess := m.sess
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		pr := &gh.PR{BaseRefOid: sess.BaseSHA, HeadRefOid: sess.HeadSHA, BaseRefName: sess.BaseRef}
		if !gh.HasObject(ctx, dir, sha) {
			if err := gh.FetchObjects(ctx, dir, ref, pr); err != nil {
				return contentMsg{key: key, err: err}
			}
		}
		text, err := gh.ShowFile(ctx, dir, sha, p)
		if err != nil {
			return contentMsg{key: key, err: err}
		}
		return contentMsg{key: key, lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n")}
	}
}

func (m *reviewModel) expandHunk() tea.Cmd {
	if m.cursor >= len(m.rows) {
		return nil
	}
	r := m.rows[m.cursor]
	if r.file < 0 || (r.kind != rHunk && r.kind != rLine && r.kind != rPair) {
		m.flash("move onto a hunk to expand its context")
		return nil
	}
	f := m.files[r.file]
	if m.expand[f.Path()] == nil {
		m.expand[f.Path()] = map[int]int{}
	}
	m.expand[f.Path()][r.hunk] += 10
	delete(m.hunkCache, r.file)
	for k := range m.pairCache {
		if k[0] == r.file {
			delete(m.pairCache, k)
		}
	}
	if _, ok := m.contentFor(f); !ok {
		m.flash("loading file…")
		return m.loadContent(f)
	}
	m.buildRows()
	return nil
}

// --- background git / GitHub work ---

type objectsMsg struct{ err error }

// fetchObjects downloads the PR's commits and, when the agent may read the
// repo, moves peak's head and base checkouts to them.
func (m *reviewModel) fetchObjects() tea.Cmd {
	co := m.checkouts()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		return objectsMsg{err: co.sync(ctx)}
	}
}

// checkouts captures what syncing needs, so it can run off the UI thread.
func (m *reviewModel) checkouts() checkouts {
	s := m.sess
	return checkouts{
		repo: s.RepoPath, ref: m.ref, on: s.RepoAccess,
		pr:   &gh.PR{BaseRefOid: s.BaseSHA, HeadRefOid: s.HeadSHA, BaseRefName: s.BaseRef},
		head: s.HeadDir(), base: s.BaseDir(),
	}
}

type checkouts struct {
	repo       string
	ref        gh.PRRef
	pr         *gh.PR
	on         bool
	head, base string
}

func (c checkouts) sync(ctx context.Context) error {
	if err := gh.FetchObjects(ctx, c.repo, c.ref, c.pr); err != nil {
		return err
	}
	if !c.on {
		return nil
	}
	if err := gh.SyncWorktree(ctx, c.repo, c.head, c.pr.HeadRefOid); err != nil {
		return fmt.Errorf("checkout of the PR branch: %w", err)
	}
	if err := gh.SyncWorktree(ctx, c.repo, c.base, c.pr.BaseRefOid); err != nil {
		return fmt.Errorf("checkout of %s: %w", c.pr.BaseRefName, err)
	}
	return nil
}

// checkoutPath is where a PR file lives in peak's checkout of the PR branch
// (the base checkout for a deleted file), so a pasted path opens the PR's
// version in an editor. Without the checkout it stays repo-relative.
func (m *reviewModel) checkoutPath(rel string, deleted bool) string {
	dir := m.sess.HeadDir()
	if deleted {
		dir = m.sess.BaseDir()
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return rel
	}
	return filepath.Join(dir, rel)
}

// deleteSession removes a review and peak's checkouts for it.
func deleteSession(s *session.Session) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	gh.RemoveWorktree(ctx, s.RepoPath, s.HeadDir())
	gh.RemoveWorktree(ctx, s.RepoPath, s.BaseDir())
	return session.Delete(s)
}

type headTickMsg struct{}
type headMsg struct {
	sha string
	st  *session.PRStatus
	err error
}

func headTicker() tea.Cmd {
	return tea.Tick(3*time.Minute, func(time.Time) tea.Msg { return headTickMsg{} })
}

func (m *reviewModel) checkHead() tea.Cmd {
	ref := m.ref
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// One call gets the head commit, the PR's state and its CI.
		st, err := gh.FetchStatus(ctx, ref.Repo(), ref.Number)
		if err != nil {
			return headMsg{err: err}
		}
		ps := toPRStatus(st)
		return headMsg{sha: st.HeadRefOid, st: &ps}
	}
}

type refreshMsg struct {
	pr   *gh.PR
	diff string
	err  error
}

func (m *reviewModel) refresh() tea.Cmd {
	if m.refreshing {
		return nil
	}
	m.refreshing = true
	m.flash("refreshing PR…")
	ref, dir := m.ref, m.sess.RepoPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		pr, err := gh.FetchPR(ctx, ref)
		if err != nil {
			return refreshMsg{err: err}
		}
		d, err := gh.FetchDiff(ctx, ref, dir, pr)
		return refreshMsg{pr: pr, diff: d, err: err}
	}
}

func (m *reviewModel) applyRefresh(msg refreshMsg) tea.Cmd {
	m.refreshing = false
	if msg.err != nil {
		m.flashErr("refresh failed: " + msg.err.Error())
		return nil
	}
	files, err := diff.Parse(msg.diff)
	if err != nil {
		m.flashErr("could not parse diff: " + err.Error())
		return nil
	}
	s := m.sess
	oldHead := s.HeadSHA
	oldByPath := map[string]*diff.File{}
	for _, f := range m.files {
		oldByPath[f.Path()] = f
	}
	byPath := map[string]*diff.File{}
	for _, f := range files {
		byPath[f.Path()] = f
	}

	// Files that changed, were added or were removed.
	var changed []string
	for p, nf := range byPath {
		if of := oldByPath[p]; of == nil || of.Hash() != nf.Hash() {
			changed = append(changed, p)
		}
	}
	for p := range oldByPath {
		if byPath[p] == nil {
			changed = append(changed, p)
		}
	}
	sortStrings(changed)

	// Reviewed and Watch files that changed go back to To review, tagged
	// ↻ updated until marked again.
	reset := 0
	for p := range s.Updated {
		if byPath[p] == nil {
			delete(s.Updated, p)
		}
	}
	for p, fs := range s.Files {
		nf := byPath[p]
		if nf == nil {
			delete(s.Files, p)
			continue
		}
		if fs.PatchHash != "" && fs.PatchHash != nf.Hash() {
			delete(s.Files, p)
			if s.Updated == nil {
				s.Updated = map[string]bool{}
			}
			s.Updated[p] = true
			reset++
		}
	}

	// Keep unposted comments on the same code: find their line's text in
	// the new diff, nearest to where it was.
	moved, lost := 0, 0
	for _, c := range s.Comments {
		if c.Status == session.CPosted || c.Status == session.CPosting || c.Status == session.CDismissed {
			continue
		}
		nf, of := byPath[c.Path], oldByPath[c.Path]
		if nf == nil {
			c.Error = "file is no longer in the PR"
			lost++
			continue
		}
		text, had := "", false
		if of != nil {
			text, had = of.LineText(c.Side, c.Line)
		}
		if t, ok := nf.LineText(c.Side, c.Line); ok && (!had || t == text) {
			c.Error = clearLineError(c.Error)
			continue // same line, same code
		}
		if had {
			if n, ok := nf.FindLine(c.Side, text, c.Line); ok {
				if c.StartLine > 0 {
					c.StartLine += n - c.Line
				}
				c.Line = n
				c.Error = clearLineError(c.Error)
				moved++
				continue
			}
		}
		c.Error = "its line changed or is gone; press " + m.keys.key(aRelocate) + " to move it"
		lost++
	}

	s.Title, s.Body, s.URL = msg.pr.Title, msg.pr.Body, msg.pr.URL
	s.BaseSHA, s.HeadSHA = msg.pr.BaseRefOid, msg.pr.HeadRefOid
	_ = s.SaveDiff(msg.diff)
	m.files, m.refSet = files, nil
	m.byPath = map[string]int{}
	for i, f := range files {
		m.byPath[f.Path()] = i
	}

	// The agent gets the changes with the next message.
	if len(changed) > 0 && len(s.Chat.Turns) > 0 {
		if s.Chat.KnownHead == "" {
			s.Chat.KnownHead = oldHead
		}
		seen := map[string]bool{}
		for _, p := range s.Chat.StalePaths {
			seen[p] = true
		}
		for _, p := range changed {
			if !seen[p] {
				s.Chat.StalePaths = append(s.Chat.StalePaths, p)
			}
		}
	}

	m.newHead = ""
	m.expand = map[string]map[int]int{}
	m.boxCache = map[string][]string{}
	m.content = map[string][]string{}
	m.invalidate()
	m.save()

	parts := []string{fmt.Sprintf("refreshed · %s changed", plural(len(changed), "file", "files"))}
	if reset > 0 {
		parts = append(parts, fmt.Sprintf("%d back to To review (↻ updated)", reset))
	}
	if moved > 0 {
		parts = append(parts, fmt.Sprintf("%s moved with its code", plural(moved, "comment", "comments")))
	}
	if lost > 0 {
		parts = append(parts, fmt.Sprintf("%s need a new line (%s)", plural(lost, "comment", "comments"), m.keys.key(aComments)))
	}
	if len(s.Chat.StalePaths) > 0 {
		parts = append(parts, "the agent gets the changes with your next message")
	}
	if lost > 0 {
		m.flashErr(strings.Join(parts, " · "))
	} else {
		m.flash(strings.Join(parts, " · "))
	}
	// Download the new commits so expanding context and git show work.
	return m.fetchObjects()
}

func clearLineError(e string) string {
	if strings.HasPrefix(e, "line is no longer") || strings.HasPrefix(e, "its line changed") || strings.HasPrefix(e, "file is no longer") {
		return ""
	}
	return e
}

// --- tick for spinners ---

type tickMsg struct{}

func (m *reviewModel) busy() bool {
	return m.run != nil || m.refreshing || m.submitting
}

func (m *reviewModel) ensureTick() tea.Cmd {
	if m.ticking || !m.busy() {
		return nil
	}
	m.ticking = true
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *reviewModel) spinner() string { return spinFrames[m.spin%len(spinFrames)] }

// --- update ---

func (m *reviewModel) update(msg tea.Msg) tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case tickMsg:
		m.ticking = false
		m.spin++
		cmds = append(cmds, m.ensureTick())
	case turnEventMsg:
		m.onTurnEvent(msg)
	case turnDoneMsg:
		cmds = append(cmds, m.onTurnDone(msg))
	case contentMsg:
		delete(m.loading, msg.key)
		if msg.err != nil {
			m.flashErr("could not load file: " + firstLine(msg.err.Error()))
			break
		}
		m.content[msg.key] = msg.lines
		m.hunkCache = map[int][]diff.Hunk{}
		m.pairCache = map[[2]int][]diff.Pair{}
		m.buildRows()
	case objectsMsg:
		m.objectsOK = msg.err == nil
		if msg.err != nil {
			m.flashErr("could not prepare the PR's code (agent can still use the diff): " + firstLine(msg.err.Error()))
		}
	case headTickMsg:
		cmds = append(cmds, m.checkHead(), headTicker())
	case headMsg:
		if msg.st != nil {
			m.prStatus = msg.st
			_ = m.sess.SaveStatus(*msg.st) // the session list shows it too
		}
		if msg.err == nil && msg.sha != "" && msg.sha != m.sess.HeadSHA {
			m.newHead = msg.sha
			m.buildRows()
		}
	case refreshMsg:
		cmds = append(cmds, m.applyRefresh(msg), m.checkHead())
	case submitMsg:
		m.onSubmitted(msg)
		cmds = append(cmds, m.checkHead()) // an approval changes the review decision
	case tea.KeyMsg:
		// Keys only reach the focused pane, so a key means we have focus
		// even if the terminal never sent a focus event.
		m.blurred = false
		cmds = append(cmds, m.handleKey(msg))
		m.saveUIIfChanged()
	case tea.MouseMsg:
		defer m.saveUIIfChanged()
		// A click focuses the pane (tmux and most terminals); the wheel
		// can scroll an unfocused pane, so it doesn't count.
		if msg.Action == tea.MouseActionPress && msg.Button != tea.MouseButtonWheelUp && msg.Button != tea.MouseButtonWheelDown {
			m.blurred = false
		}
		cmds = append(cmds, m.handleMouse(msg))
	case repoFilesMsg:
		m.repoFiles, m.repoFilesLoading, m.refSet = msg.files, false, nil
		if m.typing {
			m.mention.items = nil
			m.updateMention()
		}
	case noticeDoneMsg:
	case tea.FocusMsg:
		m.blurred = false
	case tea.BlurMsg:
		m.blurred = true
	}
	cmds = append(cmds, m.pump(), m.ensureTick(), m.noticeCmd(), m.toastCmd())
	return tea.Batch(cmds...)
}

func (m *reviewModel) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.overlay != nil {
		return nil
	}
	if m.chatMouse(msg) {
		return nil
	}
	x := msg.X
	inExplorer := x < m.explorerW()
	inAgent := m.agentW() > 0 && x >= m.width-m.agentW()
	switch msg.Button {
	case tea.MouseButtonWheelDown, tea.MouseButtonWheelUp:
		d := m.cfg.ScrollLines
		if msg.Button == tea.MouseButtonWheelUp {
			d = -d
		}
		switch {
		case inExplorer:
			m.expCursor = clamp(m.expCursor+d, 0, len(m.erows)-1)
		case inAgent:
			if m.tab == tabChat {
				m.chatFollow = false
				m.chatScroll = max(m.chatScroll+d, 0)
			}
			m.detailScroll = max(m.detailScroll+d, 0)
		default:
			if m.view == viewSummary {
				m.summaryTop = max(m.summaryTop+d, 0)
			} else {
				m.top = clamp(m.top+d, 0, max(len(m.rows)-m.streamH(), 0))
				m.cursor = clamp(m.cursor, m.top, m.top+m.streamH()-1)
				m.syncExplorer()
			}
		}
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		row := msg.Y - m.headerH() - 1
		switch {
		case inExplorer:
			m.focus = paneExplorer
			i := m.expTop + row - 2
			if i >= 0 && i < len(m.erows) {
				m.expCursor = i
				return m.explorerSelect()
			}
		case inAgent:
			m.focus = paneAgent
			if row == -1 { // the panel's top border holds the tab titles
				rel := x - (m.width - m.agentW()) - 3
				chatW := width(strings.SplitN(ansi.Strip(m.agentTitle(false)), " Staged", 2)[0])
				if rel <= chatW {
					m.tab = tabChat
				} else {
					m.tab = tabComments
				}
				m.detailScroll = 0
				m.buildRows()
			}
		default:
			m.focus = paneStream
			if m.view == viewStream {
				i := m.top + row
				if i >= 0 && i < len(m.rows) {
					m.cursor = i
					m.syncExplorer()
				}
			}
		}
	}
	return nil
}

// handleKey routes a key: overlay, then the focused panel, then global keys.
func (m *reviewModel) handleKey(msg tea.KeyMsg) tea.Cmd {
	if m.overlay != nil {
		closed, cmd := m.overlay.update(m, msg)
		if closed {
			m.overlay = nil
		}
		return cmd
	}
	m.csel.on = false
	if m.typing {
		return m.typingKey(msg)
	}
	k := msg.String()
	if cmd, ok := m.escToStop(k); ok {
		return cmd
	}
	if m.view == viewSummary && m.focus == paneStream {
		if cmd, ok := m.summaryKey(k); ok {
			return cmd
		}
	} else {
		switch m.focus {
		case paneExplorer:
			if cmd, ok := m.explorerKey(k); ok {
				return cmd
			}
		case paneStream:
			if cmd, ok := m.streamKey(k); ok {
				return cmd
			}
		}
	}
	if m.focus == paneAgent {
		if cmd, ok := m.agentKey(k); ok {
			return cmd
		}
		// esc leaves Staged Comments (after un-maximizing). In the Agent
		// chat it's only for stopping the agent, so idle it does nothing.
		if m.keys.is(k, aWiden) && !m.maximized {
			if m.tab != tabChat {
				m.focus = paneStream
			}
			return nil
		}
	}
	return m.globalKey(k)
}

// escStopFor is how long the first esc waits for the second one.
const escStopFor = 3 * time.Second

// escToStop: in the Agent chat (not typing), while the agent is answering,
// the first esc asks and a second esc stops it. Any other key forgets.
func (m *reviewModel) escToStop(k string) (tea.Cmd, bool) {
	t := m.runningTurn()
	if !m.keys.is(k, aWiden) || t == nil || m.focus != paneAgent || m.tab != tabChat {
		m.escArmedAt = time.Time{}
		return nil, false
	}
	if !m.escArmedAt.IsZero() && time.Since(m.escArmedAt) < escStopFor {
		m.escArmedAt = time.Time{}
		m.cancelTurn(t)
		return nil, true
	}
	m.escArmedAt = time.Now()
	m.promptAgent("press esc again to stop the agent")
	return nil, true
}

func (m *reviewModel) globalKey(k string) tea.Cmd {
	km := m.keys
	switch {
	case km.is(k, aQuit):
		m.save()
		m.exit = exitQuit
		return nil
	case km.is(k, aOpenPR):
		m.openPR()
		return nil
	case km.is(k, aSessions):
		m.save()
		m.exit = exitPicker
		return nil
	case km.is(k, aHelp):
		m.overlay = &helpOverlay{}
	case km.is(k, aSummary):
		m.view = viewSummary
		m.focus = paneStream
	case km.is(k, aStream):
		m.view = viewStream
		m.focus = paneStream
	case km.is(k, aWiden):
		switch {
		case m.visual >= 0:
			m.visual = -1
		case m.maximized:
			m.maximized = false
			m.buildRows()
		case m.view == viewSummary:
			m.view = viewStream
		case m.widenScope():
		}
	case km.is(k, aLayout):
		if m.split() {
			m.sess.Layout = "unified"
		} else {
			m.sess.Layout = "split"
		}
		m.cfg.Layout = m.sess.Layout
		_ = m.cfg.Save()
		m.buildRows()
		m.save()
		m.flash("layout: " + map[bool]string{true: "side by side", false: "unified"}[m.split()])
	case km.is(k, aWrap):
		m.sess.NoWrap = !m.sess.NoWrap
		m.buildRows()
		m.save()
		m.flash("long lines: " + map[bool]string{true: "cut at the edge", false: "wrapped"}[m.sess.NoWrap])
	case km.is(k, aHideReviewed):
		m.sess.HideReviewed = !m.sess.HideReviewed
		m.buildExplorer()
		m.buildRows()
		m.save()
	case km.is(k, aFilters):
		m.overlay = newFilterOverlay(m)
	case km.is(k, aFiltersOff):
		m.sess.Filters.Off = !m.sess.Filters.Off
		m.invalidate()
		m.save()
		if m.sess.Filters.Off {
			m.flash("filters off · every file is shown · " + m.keys.key(aFiltersOff) + " turns them back on")
		} else {
			m.flash(fmt.Sprintf("filters on · %d hidden", m.data.stats.all.files-m.data.stats.filtered.files))
		}
	case km.is(k, aToggleExpl):
		// Like A: go to Explore (showing it if hidden); if you're already
		// in it, hide it.
		if m.focus == paneExplorer && m.panelShown(paneExplorer) {
			m.showExplorer = false
			m.focus = paneStream
		} else {
			m.showExplorer = true
			m.focus = paneExplorer
			m.syncExplorer()
		}
		m.maximized = false
		m.buildRows()
	case km.is(k, aToggleAgent):
		// Open the chat and focus it; if you're already in it, hide the panel.
		if m.showAgent && m.tab == tabChat && m.focus == paneAgent {
			m.showAgent = false
			m.focus = paneStream
		} else {
			m.showAgent, m.tab, m.focus = true, tabChat, paneAgent
		}
		m.maximized = false
		m.buildRows()
	case km.is(k, aComments):
		m.openTab(tabComments)
	case km.is(k, aMaximize):
		m.maximized = !m.maximized
		m.buildRows()
	case km.is(k, aFocusDiff):
		// Go to the Diff; if you're already in it, maximize it (or restore).
		if m.focus == paneStream {
			m.maximized = !m.maximized
		} else {
			m.focus, m.maximized = paneStream, false
		}
		m.buildRows()
	case km.is(k, aNextPane):
		m.movePane(1, true)
	case km.is(k, aPrevPane):
		m.movePane(-1, true)
	case km.is(k, aRight):
		m.movePane(1, false)
	case km.is(k, aLeft):
		m.movePane(-1, false)
	case km.is(k, aAsk):
		m.overlay = newAskOverlay(m)
	case km.is(k, aChatInput):
		return m.startTyping()
	case km.is(k, aToComment):
		m.answerToComments()
	case km.is(k, aCopyMessage):
		m.copyLastMessage()
	case km.is(k, aCancel):
		m.cancelLast()
	case km.is(k, aRefresh):
		return m.refresh()
	case km.is(k, aSubmit):
		m.confirmSubmit()
	case km.is(k, aRepoAccess):
		m.sess.RepoAccess = !m.sess.RepoAccess
		m.save()
		m.flash("agent repo access: " + map[bool]string{true: "on", false: "off"}[m.sess.RepoAccess])
	}
	return nil
}

func (m *reviewModel) openTab(t rightTab) {
	if m.showAgent && m.tab == t && m.focus == paneAgent {
		m.focus = paneStream
		return
	}
	m.showAgent = true
	m.tab = t
	m.focus = paneAgent
	m.detailScroll = 0
	m.buildRows()
}

func (m *reviewModel) streamKey(k string) (tea.Cmd, bool) {
	km := m.keys
	half := max(m.streamH()/2, 1)
	// On a comment in the diff, y approves it and d dismisses it, as in
	// Staged Comments (elsewhere y copies the path and d switches layout).
	if m.cursor < len(m.rows) && m.rows[m.cursor].kind == rComment && (km.is(k, aApprove) || km.is(k, aDismiss)) {
		if c := m.sess.Comment(m.rows[m.cursor].cid); c != nil {
			if km.is(k, aApprove) {
				m.approveComment(c)
			} else {
				m.dismissComment(c)
			}
			return nil, true
		}
	}
	switch {
	case km.is(k, aDown):
		m.moveCursor(1)
	case km.is(k, aUp):
		m.moveCursor(-1)
	case km.is(k, aPageDown):
		m.top = clamp(m.top+half, 0, max(len(m.rows)-m.streamH(), 0))
		m.moveCursor(half)
	case km.is(k, aPageUp):
		m.top = clamp(m.top-half, 0, max(len(m.rows)-m.streamH(), 0))
		m.moveCursor(-half)
	case km.is(k, aTop):
		m.cursor, m.top = 0, 0
		m.syncExplorer()
	case km.is(k, aBottom):
		m.cursor = len(m.rows) - 1
		m.ensureVisible()
		m.syncExplorer()
	case km.is(k, aNextFile):
		m.jumpFile(1)
	case km.is(k, aPrevFile):
		m.jumpFile(-1)
	case km.is(k, aNextHunk):
		m.jumpHunk(1)
	case km.is(k, aPrevHunk):
		m.jumpHunk(-1)
	case km.is(k, aFold), km.is(k, aSelect):
		if m.cursor < len(m.rows) {
			r := m.rows[m.cursor]
			if r.kind == rSection {
				if r.sec == secReviewed {
					m.sess.HideReviewed = !m.sess.HideReviewed
				} else if r.sec == secHidden {
					m.sess.Filters.ShowHidden = !m.sess.Filters.ShowHidden
				}
				m.recompute()
				m.buildExplorer()
				m.buildRows()
				m.save()
			} else if r.file >= 0 && (km.is(k, aFold) || r.kind == rFile) {
				fi := r.file
				m.sess.Folded[m.files[fi].Path()] = !m.folded(fi)
				m.buildRows()
				if rr := m.rowOfFile(fi); rr >= 0 {
					m.cursor = rr
					m.ensureVisible()
				}
				m.save()
			} else if r.kind == rComment {
				m.openTab(tabComments)
				m.selectComment(r.cid)
			}
		}
	case km.is(k, aReviewed):
		idx, _ := m.targetFiles()
		m.toggleState(idx, session.Reviewed)
	case km.is(k, aWatch):
		idx, _ := m.targetFiles()
		m.toggleState(idx, session.Watch)
	case km.is(k, aUndoReview):
		m.undoReview()
	case km.is(k, aFocus):
		if fi := m.cursorFile(); fi >= 0 {
			m.pushScope(session.Scope{Kind: "file", Path: m.files[fi].Path()})
		}
	case km.is(k, aExpand):
		// On a comment in the diff, e edits it; elsewhere it expands context.
		if m.cursor < len(m.rows) && m.rows[m.cursor].kind == rComment {
			if c := m.sess.Comment(m.rows[m.cursor].cid); c != nil {
				m.editComment(c)
				return nil, true
			}
		}
		return m.expandHunk(), true
	case km.is(k, aCopyPath):
		if fi := m.cursorFile(); fi >= 0 {
			f := m.files[fi]
			m.copy(m.checkoutPath(f.Path(), f.Status == diff.Deleted), f.Path())
		}
	case km.is(k, aCopyPathLine):
		if fi := m.cursorFile(); fi >= 0 {
			f := m.files[fi]
			p, label := m.checkoutPath(f.Path(), f.Status == diff.Deleted), f.Path()
			if _, line, ok := m.target(m.rows[m.cursor]); ok {
				p, label = fmt.Sprintf("%s:%d", p, line), fmt.Sprintf("%s:%d", label, line)
			}
			m.copy(p, label)
		}
	case km.is(k, aVisual):
		if m.visual >= 0 {
			m.visual = -1
		} else {
			m.visual = m.cursor
		}
	case km.is(k, aComment):
		m.newComment()
	default:
		return nil, false
	}
	return nil, true
}

// newComment opens the editor for a manual comment at the cursor (or the
// visual selection).
func (m *reviewModel) newComment() {
	if m.cursor >= len(m.rows) {
		return
	}
	r := m.rows[m.cursor]
	side, line, ok := m.target(r)
	if !ok {
		m.flashErr("move onto a changed or context line to comment")
		return
	}
	start := 0
	if m.visual >= 0 && m.visual != m.cursor {
		a, b := m.visual, m.cursor
		if a > b {
			a, b = b, a
		}
		ra, rb := m.rows[a], m.rows[b]
		if ra.file != r.file || rb.file != r.file {
			m.flashErr("a comment range must stay inside one file")
			return
		}
		s1, l1, ok1 := m.target(ra)
		s2, l2, ok2 := m.target(rb)
		if !ok1 || !ok2 || s1 != s2 {
			m.flashErr("a comment range must be on one side of the diff")
			return
		}
		side, start, line = s2, l1, l2
		if start > line {
			start, line = line, start
		}
		if start == line {
			start = 0
		}
	}
	m.visual = -1
	path := m.files[r.file].Path()
	loc := fmt.Sprintf("%s:%d", path, line)
	if start > 0 {
		loc = fmt.Sprintf("%s:%d-%d", path, start, line)
	}
	m.overlay = newEditOverlay("New comment · "+loc, "", func(m *reviewModel, body string) {
		if strings.TrimSpace(body) == "" {
			return
		}
		now := time.Now()
		c := &session.Comment{
			ID: m.sess.NewID("c"), Path: path, Line: line, StartLine: start, Side: side,
			Body: strings.TrimSpace(body), Status: session.CEdited, Source: "manual",
			CreatedAt: now, UpdatedAt: now,
		}
		m.sess.Comments = append(m.sess.Comments, c)
		m.afterCommentsChanged()
		m.flash("comment added · approve it in Staged Comments (" + m.keys.key(aComments) + ")")
	})
}

func (m *reviewModel) afterCommentsChanged() {
	m.boxCache = map[string][]string{}
	m.buildRows()
	m.save()
}

func (m *reviewModel) explorerSelect() tea.Cmd {
	if m.expCursor >= len(m.erows) {
		return nil
	}
	r := m.erows[m.expCursor]
	switch r.kind {
	case eFile:
		m.gotoFile(r.node.file, false)
	case eDir:
		key := collapseKey(r.sec, r.node.path)
		m.collapsed[key] = !m.collapsed[key]
		m.buildExplorer()
	case eSection:
		switch r.sec {
		case secReviewed:
			m.sess.HideReviewed = !m.sess.HideReviewed
		case secHidden:
			m.sess.Filters.ShowHidden = !m.sess.Filters.ShowHidden
		}
		m.recompute()
		m.buildExplorer()
		m.buildRows()
		m.save()
	}
	return nil
}

func (m *reviewModel) explorerKey(k string) (tea.Cmd, bool) {
	km := m.keys
	switch {
	case km.is(k, aDown):
		m.expCursor = clamp(m.expCursor+1, 0, len(m.erows)-1)
	case km.is(k, aUp):
		m.expCursor = clamp(m.expCursor-1, 0, len(m.erows)-1)
	case km.is(k, aPageDown):
		m.expCursor = clamp(m.expCursor+m.bodyH()/2, 0, len(m.erows)-1)
	case km.is(k, aPageUp):
		m.expCursor = clamp(m.expCursor-m.bodyH()/2, 0, len(m.erows)-1)
	case km.is(k, aTop):
		m.expCursor = 0
	case km.is(k, aBottom):
		m.expCursor = len(m.erows) - 1
	case km.is(k, aSelect), km.is(k, aFold):
		return m.explorerSelect(), true
	case km.is(k, aFoldDir):
		m.toggleDirFold()
	case km.is(k, aFoldAll):
		m.toggleAllFolds()
	case km.is(k, aReviewed):
		idx, _ := m.targetFiles()
		m.toggleState(idx, session.Reviewed)
	case km.is(k, aWatch):
		idx, _ := m.targetFiles()
		m.toggleState(idx, session.Watch)
	case km.is(k, aUndoReview):
		m.undoReview()
	case km.is(k, aFocus):
		if m.expCursor < len(m.erows) {
			r := m.erows[m.expCursor]
			switch r.kind {
			case eDir:
				m.pushScope(session.Scope{Kind: "dir", Path: r.node.path})
			case eFile:
				m.pushScope(session.Scope{Kind: "file", Path: m.files[r.node.file].Path()})
			}
			m.focus = paneExplorer
		}
	case km.is(k, aCopyPath), km.is(k, aCopyPathLine):
		_, label := m.targetFiles()
		if label != "" {
			rel := strings.TrimSuffix(label, "/")
			m.copy(m.checkoutPath(rel, false), rel)
		}
	default:
		return nil, false
	}
	return nil, true
}

// --- view ---

func (m *reviewModel) viewLines() []string {
	if m.width < 40 || m.height < 12 {
		return []string{"Terminal too small for peak (need 40×12)."}
	}
	var out []string
	out = append(out, m.renderHeader()...)
	if m.newHead != "" {
		msg := fmt.Sprintf(" New commits were pushed (%s). Press %s to refresh — files changed since you marked them go back to To review. ", short(m.newHead), m.keys.key(aRefresh))
		out = append(out, sBanner.Render(fit(msg, m.width)))
	}
	bh := m.bodyH()
	var cols [][]string
	if w := m.explorerW(); w > 0 {
		focused := m.focus == paneExplorer && !m.blurred
		title := keyTitle("Explore", m.keys.key(aToggleExpl), focused)
		if sc := m.sess.Scope(); sc.Kind != "pr" {
			title += keyTitle(" · "+sc.Label(), "", focused)
		}
		cols = append(cols, box(title, m.renderExplorer(w-2, bh-2), w, bh, focused))
	}
	if w := m.streamW(); w > 0 && (!m.maximized || m.focus == paneStream) {
		focused := m.focus == paneStream && !m.blurred
		var title string
		var lines []string
		if m.view == viewSummary {
			title = m.diffTitle("Summary", focused)
			lines = m.renderSummary(w-2, bh-2)
		} else {
			title = m.streamTitle(focused)
			lines = m.renderStream(w-2, bh-2)
		}
		cols = append(cols, box(title, lines, w, bh, focused))
	}
	m.chatAreaH, m.chatRunVisible = 0, false
	if w := m.agentW(); w > 0 {
		m.chatBodyX = m.width - w + 1
		m.chatBodyY = len(out) + 1
		lines := m.renderAgentPanel(w-2, bh-2) // before the title: it decides where the spinner goes
		focused := m.focus == paneAgent && !m.blurred
		cols = append(cols, box(m.agentTitle(focused), lines, w, bh, focused))
	}
	for i := 0; i < bh; i++ {
		var b strings.Builder
		for _, c := range cols {
			if i < len(c) {
				b.WriteString(c[i])
			}
		}
		out = append(out, b.String())
	}
	out = m.placeToast(out)
	out = append(out, m.renderHints(), m.renderStatus())
	if m.overlay != nil {
		ol := m.overlay.view(m, m.width, m.height)
		ow := 0
		for _, l := range ol {
			ow = max(ow, width(l))
		}
		x := max((m.width-ow)/2, 0)
		y := max((m.height-len(ol))/2, 0)
		out = placeOver(out, ol, x, y)
	}
	return m.placeNotice(out)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func (m *reviewModel) streamTitle(focused bool) string {
	mode := "unified"
	if m.split() {
		mode = "side by side"
	}
	return m.diffTitle(mode, focused)
}

// diffTitle is the center panel's title: "Diff" with its key (D)
// highlighted, then what it shows.
func (m *reviewModel) diffTitle(what string, focused bool) string {
	return keyTitle("Diff", m.keys.key(aFocusDiff), focused) + keyTitle(" · "+what, "", focused)
}

func (m *reviewModel) breadcrumb() string {
	parts := []string{sAccentB.Render("PR")}
	for _, sc := range m.sess.Scopes {
		p := sc.Path
		if sc.Kind == "dir" {
			p += "/"
		}
		parts = append(parts, sFg.Render(p))
	}
	if m.view == viewSummary {
		parts = append(parts, sAccent2.Render("summary"))
	}
	return strings.Join(parts, sDim.Render(" › "))
}

func (m *reviewModel) renderHeader() []string {
	s := m.data.stats
	// repo #N is a terminal hyperlink (cmd/ctrl-click) to the PR; o opens it too.
	title := ansi.SetHyperlink(m.prURL()) + sBold.Render(fmt.Sprintf("%s #%d", m.sess.Repo, m.sess.Number)) + ansi.ResetHyperlink()
	if st := m.prStatus; st != nil {
		title += "  " + strings.TrimSpace(statusTag(st))
		if ci := ciTag(st); ci != "" {
			title += sDim.Render(" · ") + ci
		}
		switch st.Decision {
		case "APPROVED":
			title += sDim.Render(" · ") + sGreen.Render("approved")
		case "CHANGES_REQUESTED":
			title += sDim.Render(" · ") + sRed.Render("changes requested")
		}
	}
	title += "  " + sKey.Render(m.keys.key(aOpenPR)) + sDim.Render(" open in browser ↗")
	right := m.breadcrumb()
	gap := m.width - width(title) - width(right) - 2
	line1 := " " + title
	if gap > 1 {
		line1 += strings.Repeat(" ", gap) + right + " "
	} else {
		line1 = " " + trunc(title, m.width-width(right)-4) + "  " + right
	}
	row := func(label string, st stat, extra string) string {
		l := fmt.Sprintf(" %-10s %5s files  ", label, num(st.files))
		add := sGreen.Render(fmt.Sprintf("%8s", "+"+num(st.add)))
		del := sRed.Render(fmt.Sprintf("%8s", "−"+num(st.del)))
		return fit(sDim.Render(l)+add+del+"   "+extra, m.width)
	}
	hiddenN := s.all.files - s.filtered.files
	filterNote := sDim.Render("no filters hiding files")
	if hiddenN > 0 {
		var names []string
		for r := range s.hiddenBy {
			names = append(names, r)
		}
		sortStrings(names)
		filterNote = sYellow.Render(fmt.Sprintf("%d hidden", hiddenN)) + sDim.Render(" ("+strings.Join(names, ", ")+")")
	}
	if m.sess.Filters.Off {
		filterNote = sYellow.Render("filters off")
	}
	filterNote += sDim.Render("  ·  ") + sKey.Render(m.keys.key(aFilters)) + sDim.Render(" filters  ") + sKey.Render(m.keys.key(aFiltersOff)) + sDim.Render(" on/off")
	pct := 0
	if s.filtered.files > 0 {
		pct = s.reviewed.files * 100 / s.filtered.files
	}
	progress := bar(s.reviewed.files, s.filtered.files, 16) + sDim.Render(fmt.Sprintf(" %d%% reviewed", pct))
	scopeNote := ""
	if sc := m.sess.Scope(); sc.Kind != "pr" {
		scopeNote = sDim.Render("in " + sc.Label())
	}
	return []string{
		fit(line1, m.width),
		row("All", s.all, scopeNote),
		row("Filtered", s.filtered, filterNote),
		row("To review", s.toReview, ""),
		row("Reviewed", s.reviewed, progress),
	}
}

func (m *reviewModel) renderStatus() string {
	s := m.sess
	// A clear marker of whether keys reach peak (useful in tmux splits).
	left := sStatusHi.Render(" ● peak ")
	if m.blurred {
		left = sStatus.Render(" ○ peak ")
	}
	agentState := s.Agent + " idle"
	if m.runningTurn() != nil {
		// The spinner lives in the chat panel; only show it here when the
		// panel is hidden.
		agentState = s.Agent + " answering"
		if m.agentW() == 0 {
			agentState = fmt.Sprintf("%s %s answering", s.Agent, m.spinner())
		}
		if q := m.queuedCount(); q > 0 {
			agentState += fmt.Sprintf(" · %d waiting", q)
		}
	}
	nc, na := 0, 0
	for _, c := range s.Comments {
		if c.Active() && c.Status != session.CPosted {
			nc++
		}
		if c.Status == session.CApproved {
			na++
		}
	}
	parts := []string{
		fmt.Sprintf("%d/%d reviewed", s.ProgressDone, s.ProgressTotal),
		agentState,
		fmt.Sprintf("✎ %d open · %d approved", nc, na),
	}
	if !s.RepoAccess {
		parts = append(parts, "repo access off")
	}
	right := sStatus.Render(" " + strings.Join(parts, " │ ") + " ")
	gap := m.width - width(left) - width(right)
	if gap < 0 {
		return fit(left+right, m.width)
	}
	return left + sStatus.Render(strings.Repeat(" ", gap)) + right
}

const toastFor = 5 * time.Second

// placeToast writes the latest message into the panels' bottom border, just
// above the key hints, so the hints stay visible and nothing moves.
type noteKind int

const (
	noteOK     noteKind = iota // green ✓
	noteErr                    // red ✗
	notePrompt                 // yellow, waiting for you (esc again…)
)

// flashAgent shows a message about the agent or the comments in the right
// panel's bottom border (or the general message line when it's hidden).
func (m *reviewModel) flashAgent(s string)    { m.agentMsg(s, noteOK) }
func (m *reviewModel) flashAgentErr(s string) { m.agentMsg(s, noteErr) }
func (m *reviewModel) promptAgent(s string)   { m.agentMsg(s, notePrompt) }

func (m *reviewModel) agentMsg(s string, k noteKind) {
	if m.agentW() == 0 {
		if k == noteErr {
			m.flashErr(s)
		} else {
			m.flash(s)
		}
		return
	}
	m.agentNote, m.agentNoteAt, m.agentNoteKind, m.toastPending = s, time.Now(), k, true
}

func (m *reviewModel) placeToast(out []string) []string {
	if len(out) == 0 {
		return out
	}
	if m.toast != "" && time.Since(m.toastAt) <= toastFor {
		mark, st := "✓ ", sGreen
		if m.toastErr {
			mark, st = "✗ ", sErr
		}
		text := " " + st.Render(mark+trunc(m.toast, max(m.width-8, 10))) + " "
		out = placeOver(out, []string{text}, 2, len(out)-1)
	}
	// The Agent's own messages go in its panel, drawn last so they win.
	if w := m.agentW(); w > 0 && m.agentNote != "" && time.Since(m.agentNoteAt) <= toastFor {
		var text string
		switch m.agentNoteKind {
		case noteErr:
			text = sErr.Render("✗ " + trunc(m.agentNote, max(w-8, 4)))
		case notePrompt:
			text = sYellow.Render(trunc(m.agentNote, max(w-6, 4)))
		default:
			text = sGreen.Render("✓ " + trunc(m.agentNote, max(w-8, 4)))
		}
		text = " " + text + " "
		out = placeOver(out, []string{text}, m.width-w+2, len(out)-1)
	}
	return out
}

func (m *reviewModel) toastCmd() tea.Cmd {
	if !m.toastPending {
		return nil
	}
	m.toastPending = false
	return tea.Tick(toastFor+50*time.Millisecond, func(time.Time) tea.Msg { return noticeDoneMsg{} })
}

func (m *reviewModel) renderHints() string {
	km := m.keys
	var h string
	switch {
	case m.overlay != nil:
		h = ""
	case m.view == viewSummary && m.focus == paneStream:
		h = km.hints(km.pair(aDown, aUp), "folder", aSelect, "focus folder", km.pair(aScrollDown, aScrollUp), "scroll",
			aToComment, "findings → comments", aStream, "files", aNextPane, "panel", aHelp, "help")
	case m.focus == paneExplorer:
		h = km.hints(km.pair(aDown, aUp), "move", aSelect, "open", aFoldDir, "fold", aFoldAll, "fold all",
			aFocus, "focus", aReviewed, "reviewed", aWatch, "watch", aUndoReview, "undo", aCopyPath, "copy path", aHideReviewed, "reviewed section", aFiltersOff, "filters on/off", aNextPane, "panel", aHelp, "help")
	case m.focus == paneStream:
		if m.visual >= 0 {
			h = km.hints(km.pair(aDown, aUp), "extend", aComment, "comment on range", aAsk, "ask about range", aWiden, "cancel")
		} else if m.cursor < len(m.rows) && m.rows[m.cursor].kind == rComment {
			h = km.hints(aApprove, "approve", aExpand, "edit", aDismiss, "dismiss", aSelect, "open in Staged Comments", km.pair(aDown, aUp), "move", aNextPane, "panel", aHelp, "help")
		} else {
			h = km.hints(km.pair(aNextFile, aPrevFile), "file", km.pair(aNextHunk, aPrevHunk), "hunk", aReviewed, "reviewed", aWatch, "watch", aUndoReview, "undo", aFold, "fold",
				aFocus, "focus", aAsk, "ask", aComment, "comment", aVisual, "select", aCopyPath, "copy path", aLayout, "layout", aNextPane, "panel", aHelp, "help")
		}
	case m.focus == paneAgent:
		switch m.tab {
		case tabChat:
			if m.typing {
				h = sKey.Render("enter") + sDim.Render(" send  ") + sKey.Render("@") + sDim.Render(" file  ") + sKey.Render("↑↓") + sDim.Render(" earlier messages  ") + sKey.Render("esc") + sDim.Render(" stop typing")
				break
			}
			pairs := []any{km.pair(aDown, aUp), "message", km.pair(aScrollDown, aScrollUp), "scroll", aChatInput, "type", aAsk, "ask with @ref"}
			if t := m.selectedTurn(); t != nil && t.Ref != nil && t.Ref.Kind == "file" {
				pairs = append(pairs, aSelect, "show ref in diff")
			}
			pairs = append(pairs, aToComment, "→ comments", aCopyMessage, "copy")
			if m.canRetry(m.selectedTurn()) {
				pairs = append(pairs, aRetry, "retry")
			}
			if m.runningTurn() != nil {
				pairs = append(pairs, aWiden, "×2 stop agent")
			}
			pairs = append(pairs, aHelp, "help")
			h = km.hints(pairs...)
		case tabComments:
			pairs := []any{km.pair(aDown, aUp), "comment", aSelect, "show in diff", aApprove, "approve", aEdit, "edit", aRewrite, "rewrite"}
			if c := m.selectedComment(); c != nil && c.Proposed != "" {
				pairs = []any{km.pair(aDown, aUp), "comment", aApprove, "accept rewrite", aReject, "reject rewrite"}
			} else if c != nil && c.Status == session.CDismissed {
				pairs = append(pairs[:4], aRestore, "restore")
			} else {
				pairs = append(pairs, aDismiss, "dismiss", aRelocate, "move to cursor")
			}
			pairs = append(pairs, aSubmit, "submit review", aWiden, "back")
			h = km.hints(pairs...)
		}
	}
	return fit(" "+h, m.width)
}
