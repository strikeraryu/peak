package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/agent"
	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// The Summary is made in the background by fresh agent runs that peak
// starts itself, up to assistParallel at a time, separate from the chat:
//
//  1. the PR level: brief, review order, skim list, the repo's standards;
//  2. per batch of files, in review order: a quick note (what it does, what
//     the change does), then a review (findings) with review.md;
//  3. one line summing up the minor findings.
//
// Each answer is saved as it arrives, against the fingerprint of each
// file's diff, so a push or a restart only redoes what's missing or out of
// date. The file you open the Assist box on goes to the front.

// assistAgent reports whether the agent can run; tests swap it out so no
// real agent is ever started.
var assistAgent = agent.Available

const (
	assistParallel = 8
	assistBatchMax = 8     // files per batch
	assistBatchRaw = 40000 // diff characters per batch
)

type assistKind int

const (
	ajPR assistKind = iota
	ajNotes
	ajReview
	ajMinors
	ajFolder
)

// assistJob is one agent run of the Summary.
type assistJob struct {
	kind  assistKind
	step  string
	files []*diff.File
	key   string // what the minor summary sums up, or the folder's files
	dir   string // the folder a folder summary is for
	head  string // the head it's for: an answer for an older head is dropped
}

type assistDoneMsg struct {
	job  *assistJob
	text string
	err  error
}

// assistState is the scheduler's state for this run of peak.
type assistState struct {
	data      *session.Assist
	busyNote  map[string]bool
	busyRev   map[string]bool
	busyPR    bool
	busyMinor bool
	running   int
	// failed parts aren't tried again until R (or a restart), so a broken
	// agent doesn't loop.
	failNote, failRev map[string]bool
	failPR, failMinor bool
	busyDir, failDir  map[string]bool
	want              []string // files asked about in the Assist box, newest first
	wantDirs          []string // folders opened in the Assist box: their summaries are made
	cancel            []context.CancelFunc
}

func newAssistState(s *session.Session) *assistState {
	return &assistState{
		data:     s.LoadAssist(),
		busyNote: map[string]bool{}, busyRev: map[string]bool{},
		failNote: map[string]bool{}, failRev: map[string]bool{},
		busyDir: map[string]bool{}, failDir: map[string]bool{},
	}
}

// assistOn: the Summary is made for this review.
func (m *reviewModel) assistOn() bool {
	return m.cfg.Assist && !m.sess.AssistOff && m.as != nil && m.gone == ""
}

// assistFiles are the files the agent writes about: shown (not hidden by a
// filter) and with a diff to read. Deleted, binary and rename-only files
// get a note from peak itself.
func (m *reviewModel) assistFiles() []*diff.File {
	var out []*diff.File
	for _, f := range m.files {
		if m.assistOwnNote(f) == "" && m.hiddenReason(f) == "" {
			out = append(out, f)
		}
	}
	return out
}

// assistOwnNote is the note peak writes itself, without the agent ("" when
// the agent should write it).
func (m *reviewModel) assistOwnNote(f *diff.File) string {
	switch {
	case f.Status == diff.Deleted:
		return "Removed in this PR."
	case f.Binary:
		return "A binary file: there's no diff to read."
	case f.Status == diff.Renamed && f.Additions+f.Deletions == 0:
		return "Renamed from " + f.OldPath + ", with no other change."
	}
	return ""
}

func (m *reviewModel) assistPathsKey() string {
	ps := make([]string, 0, len(m.files))
	for _, f := range m.files {
		ps = append(ps, f.Path())
	}
	sort.Strings(ps)
	return session.PathsKey(ps)
}

// assistHidden names the files the filters hide, with why.
func (m *reviewModel) assistHidden() map[string]string {
	h := map[string]string{}
	for _, f := range m.files {
		if r := m.hiddenReason(f); r != "" {
			h[f.Path()] = r
		}
	}
	return h
}

// assistWant puts a file at the front of the queue (the Assist box opened on it).
func (m *reviewModel) assistWant(path string) tea.Cmd {
	if !m.assistOn() || path == "" {
		return nil
	}
	w := []string{path}
	for _, p := range m.as.want {
		if p != path {
			w = append(w, p)
		}
	}
	m.as.want = w
	return m.assistPump()
}

// assistWantDir: the Assist box opened on a folder. Its files go to the
// front of the queue, and its summary is made once their notes are in.
func (m *reviewModel) assistWantDir(dir string) tea.Cmd {
	if !m.assistOn() || dir == "" {
		return nil
	}
	files := m.folderFiles(dir)
	w := make([]string, 0, len(files)+len(m.as.want))
	in := map[string]bool{}
	for _, f := range files {
		w, in[f.Path()] = append(w, f.Path()), true
	}
	for _, p := range m.as.want {
		if !in[p] {
			w = append(w, p)
		}
	}
	m.as.want = w
	dirs := []string{dir}
	for _, d := range m.as.wantDirs {
		if d != dir {
			dirs = append(dirs, d)
		}
	}
	m.as.wantDirs = dirs
	return m.assistPump()
}

// folderFiles are the shown files under a folder.
func (m *reviewModel) folderFiles(dir string) []*diff.File {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	var out []*diff.File
	for _, f := range m.files {
		if strings.HasPrefix(f.Path(), prefix) && m.hiddenReason(f) == "" {
			out = append(out, f)
		}
	}
	return out
}

// folderKey fingerprints a folder's files and their diffs.
func folderKey(files []*diff.File) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.Path() + " " + f.Hash() + "\n")
	}
	return b.String()
}

// folderNotes lists a folder's files with their notes, for its summary;
// ok is false while a note is still to come.
func (m *reviewModel) folderNotes(dir string, files []*diff.File) ([]string, bool) {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	var out []string
	for _, f := range files {
		p := f.Path()
		name := strings.TrimPrefix(p, prefix)
		if own := m.assistOwnNote(f); own != "" {
			out = append(out, "- "+name+": "+own)
			continue
		}
		af := m.as.data.Files[p]
		switch {
		case af != nil && af.Change != "" && m.as.data.NoteState(p, f.Hash()) == session.PartReady:
			n := "- " + name + ": "
			if af.Does != "" {
				n += af.Does + " "
			}
			out = append(out, n+"Changed: "+af.Change)
		case m.as.failNote[p]:
			out = append(out, "- "+name) // its note failed: summed up without it
		default:
			return nil, false
		}
	}
	return out, true
}

// assistPump starts what's needed, up to assistParallel runs at a time.
func (m *reviewModel) assistPump() tea.Cmd {
	if !m.assistOn() || !assistAgent(m.sess.Agent) {
		return nil
	}
	as := m.as
	var cmds []tea.Cmd
	start := func(j *assistJob) {
		j.head = m.sess.HeadSHA
		as.running++
		cmds = append(cmds, m.runAssist(j))
	}
	// 1. The PR level, first: the batches follow its review order.
	if m.assistNeedsPR() {
		if !as.busyPR && !as.failPR && as.running < assistParallel {
			as.busyPR = true
			start(&assistJob{kind: ajPR})
		}
		if !as.failPR {
			return tea.Batch(cmds...)
		}
	}
	// 2. Summaries of folders opened in the Assist box, once their notes are in.
	for _, dir := range as.wantDirs {
		if as.running >= assistParallel {
			return tea.Batch(cmds...)
		}
		files := m.folderFiles(dir)
		key := folderKey(files)
		if len(files) == 0 || as.busyDir[dir] || as.failDir[dir] {
			continue
		}
		if fs := as.data.Folders[dir]; fs != nil && fs.For == key {
			continue
		}
		if _, ok := m.folderNotes(dir, files); ok {
			as.busyDir[dir] = true
			start(&assistJob{kind: ajFolder, dir: dir, key: key})
		}
	}
	// 3. Notes, then reviews, a batch at a time in review order.
	files := m.assistQueue()
	for _, kind := range []assistKind{ajNotes, ajReview} {
		var todo []*diff.File
		for _, f := range files {
			p, h := f.Path(), f.Hash()
			if kind == ajNotes && !as.busyNote[p] && !as.failNote[p] && as.data.NoteState(p, h) != session.PartReady {
				todo = append(todo, f)
			}
			if kind == ajReview && !as.busyRev[p] && !as.failRev[p] && as.data.ReviewState(p, h) != session.PartReady {
				todo = append(todo, f)
			}
		}
		for _, b := range m.assistBatches(todo) {
			if as.running >= assistParallel {
				return tea.Batch(cmds...)
			}
			for _, f := range b.files {
				if kind == ajNotes {
					as.busyNote[f.Path()] = true
				} else {
					as.busyRev[f.Path()] = true
				}
			}
			b.kind = kind
			start(b)
		}
		if kind == ajNotes && len(as.busyNote) > 0 {
			return tea.Batch(cmds...) // reviews wait for every note: they get the whole PR's map
		}
	}
	// 4. The minor summary, once every review is in.
	if len(as.busyRev) == 0 && !as.busyMinor && !as.failMinor && as.running < assistParallel {
		if minors, key := m.assistMinors(); key != as.data.MinorFor {
			if len(minors) == 0 {
				as.data.MinorSummary, as.data.MinorFor = "", key
				m.saveAssist()
			} else {
				as.busyMinor = true
				start(&assistJob{kind: ajMinors, key: key})
			}
		}
	}
	return tea.Batch(cmds...)
}

func (m *reviewModel) assistNeedsPR() bool {
	pr := m.as.data.PR
	return pr == nil || pr.Paths != m.assistPathsKey()
}

// assistQueue is the agent's files in the order to make them: the ones
// asked about first, then the review order, skim files last.
func (m *reviewModel) assistQueue() []*diff.File {
	files := m.assistFiles()
	by := map[string]*diff.File{}
	for _, f := range files {
		by[f.Path()] = f
	}
	var out []*diff.File
	seen := map[string]bool{}
	add := func(p string) {
		if f := by[p]; f != nil && !seen[p] {
			seen[p] = true
			out = append(out, f)
		}
	}
	for _, p := range m.as.want {
		add(p)
	}
	if pr := m.as.data.PR; pr != nil {
		for _, st := range pr.Order {
			for _, p := range st.Files {
				add(p)
			}
		}
	}
	var skim []string
	if pr := m.as.data.PR; pr != nil {
		for _, s := range pr.Skim {
			skim = append(skim, s.Path)
		}
	}
	skimSet := map[string]bool{}
	for _, p := range skim {
		skimSet[p] = true
	}
	for _, f := range files { // not in the order (or no order): folder order
		if !skimSet[f.Path()] {
			add(f.Path())
		}
	}
	for _, p := range skim {
		add(p)
	}
	return out
}

// assistMap lists every changed file by step, with its note, for the
// reviews: a batch is reviewed knowing what the rest of the PR does.
func (m *reviewModel) assistMap() string {
	pr := m.as.data.PR
	if pr == nil {
		return ""
	}
	note := func(p string) string {
		if fi := m.fileIndex(p); fi >= 0 {
			if own := m.assistOwnNote(m.files[fi]); own != "" {
				return own
			}
		}
		if af := m.as.data.Files[p]; af != nil && af.Change != "" {
			return firstSentence(af.Change)
		}
		return ""
	}
	var b strings.Builder
	line := func(p, extra string) {
		b.WriteString("- " + p)
		if n := note(p); n != "" {
			b.WriteString(": " + n)
		}
		b.WriteString(extra + "\n")
	}
	for _, st := range pr.Order {
		b.WriteString(st.Title + ":\n")
		for _, p := range st.Files {
			line(p, "")
		}
	}
	if len(pr.Skim) > 0 {
		b.WriteString("Quick look (no reading needed):\n")
		for _, s := range pr.Skim {
			line(s.Path, " ("+s.Why+")")
		}
	}
	return b.String()
}

// assistStep names the part of the flow a file is in.
func (m *reviewModel) assistStep(path string) string {
	if pr := m.as.data.PR; pr != nil {
		for _, st := range pr.Order {
			for _, p := range st.Files {
				if p == path {
					return st.Title
				}
			}
		}
	}
	return "the rest of the PR"
}

// assistBatches groups files in their order into batches; neighbouring
// small steps share one.
func (m *reviewModel) assistBatches(files []*diff.File) []*assistJob {
	var out []*assistJob
	var cur *assistJob
	size := 0
	for _, f := range files {
		if cur != nil && (len(cur.files) >= assistBatchMax || size+len(f.Raw) > assistBatchRaw) {
			out = append(out, cur)
			cur = nil
		}
		if cur == nil {
			cur, size = &assistJob{}, 0
		}
		if st := m.assistStep(f.Path()); !strings.Contains(cur.step, st) {
			if cur.step != "" {
				cur.step += " + "
			}
			cur.step += st
		}
		cur.files = append(cur.files, f)
		size += len(f.Raw)
	}
	if cur != nil {
		out = append(out, cur)
	}
	return out
}

// assistMinors lists the open minor findings and fingerprints them.
func (m *reviewModel) assistMinors() ([]string, string) {
	var out []string
	for _, f := range m.files {
		af := m.as.data.Files[f.Path()]
		if af == nil {
			continue
		}
		for _, x := range af.Findings {
			if x.Severity == "minor" && x.Status != "dismissed" {
				out = append(out, fmt.Sprintf("- %s:%d %s", f.Path(), x.Line, x.Text))
			}
		}
	}
	return out, strings.Join(out, "\n")
}

func (m *reviewModel) runAssist(j *assistJob) tea.Cmd {
	in := m.input()
	var prompt, effort string
	model, eff := m.cfg.Agent(m.sess.Agent)
	effort = eff
	brief, standards := m.sess.Title, []session.AssistStandard(nil)
	if pr := m.as.data.PR; pr != nil {
		brief, standards = pr.Brief, pr.Standards
	}
	switch j.kind {
	case ajPR:
		prompt = in.AssistPR(m.assistHidden())
	case ajNotes:
		prompt, effort = in.AssistNotes(j.step, j.files, brief), "low" // describing is quick
	case ajReview:
		prompt = in.AssistReview(j.step, j.files, brief, standards, m.assistRaised(j.files), m.assistMap())
	case ajMinors:
		minors, _ := m.assistMinors()
		prompt, effort = in.AssistMinors(minors), "low"
	case ajFolder:
		notes, _ := m.folderNotes(j.dir, m.folderFiles(j.dir))
		prompt, effort = in.AssistFolder(j.dir, brief, notes), "low"
	}
	if m.sess.Agent != "codex" && effort == "low" {
		effort = "" // Claude: its own default; it has no "low" worth the risk
	}
	extra := m.cfg.ClaudeArgs
	if m.sess.Agent == "codex" {
		extra = m.cfg.CodexArgs
	}
	req := agent.Request{
		Agent: m.sess.Agent, Dir: m.sess.RepoPath, Prompt: prompt, RepoAccess: m.sess.RepoAccess,
		Model: model, Effort: effort, ExtraArgs: extra, AllowTools: m.cfg.AllowTools,
	}
	co := m.checkouts()
	ctx, cancel := context.WithCancel(context.Background())
	m.as.cancel = append(m.as.cancel, cancel)
	return func() tea.Msg {
		if req.RepoAccess {
			if err := co.sync(ctx); err == nil {
				req.Dir, req.AddDirs = co.head, []string{co.base}
			}
		}
		res, err := agent.Run(ctx, req, func(agent.Event) {})
		return assistDoneMsg{job: j, text: res.Text, err: err}
	}
}

// onAssistDone saves an answer and starts what's next.
func (m *reviewModel) onAssistDone(msg assistDoneMsg) tea.Cmd {
	as, j := m.as, msg.job
	as.running--
	switch j.kind {
	case ajPR:
		as.busyPR = false
	case ajMinors:
		as.busyMinor = false
	case ajFolder:
		delete(as.busyDir, j.dir)
	}
	for _, f := range j.files {
		if j.kind == ajNotes {
			delete(as.busyNote, f.Path())
		} else {
			delete(as.busyRev, f.Path())
		}
	}
	if j.head != m.sess.HeadSHA {
		return m.assistPump() // made for an older push: remade for the new one
	}
	err := msg.err
	if err == nil {
		err = m.applyAssist(j, msg.text)
	}
	if err != nil {
		as.data.Error = firstLine(err.Error())
		switch j.kind {
		case ajPR:
			as.failPR = true
		case ajMinors:
			as.failMinor = true
		case ajFolder:
			as.failDir[j.dir] = true
		}
		for _, f := range j.files {
			if j.kind == ajNotes {
				as.failNote[f.Path()] = true
			} else {
				as.failRev[f.Path()] = true
			}
		}
	} else {
		as.data.Error = ""
	}
	m.saveAssist()
	return m.assistPump()
}

// applyAssist reads an answer into the Summary.
func (m *reviewModel) applyAssist(j *assistJob, text string) error {
	d := m.as.data
	now := time.Now()
	switch j.kind {
	case ajPR:
		pr, err := agent.ParseAssistPR(text, m.files)
		if err != nil {
			return err
		}
		pr.Head, pr.Paths, pr.Made = m.sess.HeadSHA, m.assistPathsKey(), now
		d.PR = pr
		if m.expOrder { // the Review order tab fills in
			m.invalidate()
		}
	case ajNotes:
		notes, err := agent.ParseAssistNotes(text, j.files)
		if err != nil {
			return err
		}
		got := map[string]bool{}
		for _, n := range notes {
			af := d.File(n.Path)
			af.Does, af.Change = strings.TrimSpace(n.Does), strings.TrimSpace(n.Change)
			af.NoteFor, af.NoteAt = m.fileHash(n.Path), now
			got[n.Path] = true
		}
		for _, f := range j.files {
			if !got[f.Path()] {
				m.as.failNote[f.Path()] = true // left out of the answer
			}
		}
	case ajReview:
		res, err := agent.ParseAssistReview(text, j.files)
		if err != nil {
			return err
		}
		got := map[string]bool{}
		for _, r := range res {
			m.setFindings(r.Path, r.Findings, r.MinorSummary, now)
			got[r.Path] = true
		}
		for _, f := range j.files {
			if !got[f.Path()] { // a file with nothing to report may be left out
				m.setFindings(f.Path(), nil, "", now)
			}
		}
		m.boxCache = map[string][]string{}
		m.buildRows()
		m.buildExplorer()
	case ajMinors:
		s, err := agent.ParseAssistMinors(text)
		if err != nil {
			return err
		}
		d.MinorSummary, d.MinorFor = s, j.key
	case ajFolder:
		does, change, err := agent.ParseAssistFolder(text)
		if err != nil {
			return err
		}
		if d.Folders == nil {
			d.Folders = map[string]*session.AssistFolder{}
		}
		d.Folders[j.dir] = &session.AssistFolder{Does: does, Change: change, For: j.key, At: now}
	}
	return nil
}

// setFindings stores a file's review. Blockers and majors become suggested
// comments in the Diff and Staged Comments, handled like any other. The
// file's earlier suggestions you haven't touched are replaced; the ones you
// approved, edited or dismissed stay.
func (m *reviewModel) setFindings(path string, fs []*session.Finding, minor string, now time.Time) {
	af := m.as.data.File(path)
	old := af.Findings
	kept := m.sess.Comments[:0]
	for _, c := range m.sess.Comments {
		if c.Source == "summary" && c.Path == path && c.Status == session.CSuggested && c.Body == c.Original {
			continue // untouched: the new review replaces it
		}
		kept = append(kept, c)
	}
	m.sess.Comments = kept
	fi := m.fileIndex(path)
	for _, x := range fs {
		x.ID = m.sess.NewID("f")
		x.Status = carriedStatus(old, x)
		if !x.Major() || fi < 0 {
			continue
		}
		side, line := x.Side, x.Line
		if line == 0 { // about the whole file: on its first changed line
			side, line = firstChanged(m.files[fi])
		}
		if line == 0 {
			continue
		}
		c := &session.Comment{
			ID: m.sess.NewID("c"), Path: path, Line: line, Side: side,
			Body: x.Text, Original: x.Text, Severity: x.Severity, Status: session.CSuggested,
			Source: "summary", CreatedAt: now, UpdatedAt: now,
		}
		m.sess.Comments = append(m.sess.Comments, c)
		x.CommentID = c.ID
	}
	af.Findings, af.MinorSummary = fs, minor
	af.ReviewFor, af.ReviewAt = m.fileHash(path), now
	m.save()
}

// firstChanged is a file's first added line, or its first removed one.
func firstChanged(f *diff.File) (string, int) {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case diff.Add:
				return "RIGHT", l.NewNo
			case diff.Del:
				return "LEFT", l.OldNo
			}
		}
	}
	return "", 0
}

// assistRaised lists the comments already on these files that a new review
// shouldn't repeat: yours, and suggestions you kept, edited or dismissed.
func (m *reviewModel) assistRaised(files []*diff.File) []string {
	in := map[string]bool{}
	for _, f := range files {
		in[f.Path()] = true
	}
	var out []string
	for _, c := range m.sess.Comments {
		if !in[c.Path] || (c.Source == "summary" && c.Status == session.CSuggested && c.Body == c.Original) {
			continue
		}
		note := ""
		if c.Status == session.CDismissed {
			note = " (I dismissed this)"
		}
		out = append(out, fmt.Sprintf("- %s:%d %s%s", c.Path, c.Line, firstLine(c.Body), note))
	}
	return out
}

// carriedStatus keeps a dismissal or comment across a remake when the same
// finding comes back.
func carriedStatus(old []*session.Finding, x *session.Finding) string {
	for _, o := range old {
		if o.Status != "" && o.Text == x.Text {
			return o.Status
		}
	}
	return ""
}

func (m *reviewModel) fileHash(path string) string {
	if i, ok := m.byPath[path]; ok {
		return m.files[i].Hash()
	}
	return ""
}

func (m *reviewModel) saveAssist() {
	if m.as == nil {
		return
	}
	if err := m.sess.SaveAssist(m.as.data); err != nil && !m.lostSession(err) {
		m.flashErr("couldn't save Assist's work: " + err.Error())
	}
}

// assistRefresh is R: the PR changed (or not). Files no longer in it are
// dropped, failures are tried again, and what's out of date is remade.
func (m *reviewModel) assistRefresh() tea.Cmd {
	if m.as == nil {
		return nil
	}
	keep := map[string]bool{}
	for _, f := range m.files {
		keep[f.Path()] = true
	}
	m.as.data.Keep(keep)
	m.as.failNote, m.as.failRev = map[string]bool{}, map[string]bool{}
	m.as.failPR, m.as.failMinor = false, false
	m.as.failDir = map[string]bool{}
	m.saveAssist()
	return m.assistPump()
}

// assistStop ends the runs when peak closes; what's done is saved.
func (m *reviewModel) assistStop() {
	if m.as == nil {
		return
	}
	for _, c := range m.as.cancel {
		c()
	}
	m.as.cancel = nil
}

// assistStatus is the Summary's state for the top section ("" when off).
func (m *reviewModel) assistStatus() string {
	if !m.assistOn() {
		return ""
	}
	as := m.as
	switch {
	case !assistAgent(m.sess.Agent):
		return "Assist off: " + m.sess.Agent + " isn't installed"
	case as.running > 0:
		// the stage it's at: the PR's summary, then the notes, then the review
		stage := "Review"
		switch {
		case as.busyPR:
			stage = "Summary"
		case len(as.busyNote) > 0 || len(as.busyDir) > 0:
			stage = "Notes"
		}
		return "Assist · " + stage + " " + m.spinner()
	case as.data.Error != "":
		return "Assist failed: " + as.data.Error + " · R tries again"
	}
	st := "Assist ✓"
	if pr := as.data.PR; pr != nil {
		st += " · " + ago(pr.Made)
		if pr.Head != "" {
			st += " (" + short(pr.Head) + ")"
		}
	}
	return st
}

// quickQs are the quick asks: the config's [[quick_question]] list when it
// has any usable entries, else the built-in three.
func (m *reviewModel) quickQs() []agent.QuickQ {
	var out []agent.QuickQ
	for _, q := range m.cfg.QuickQuestions {
		if strings.TrimSpace(q.Name) != "" && strings.TrimSpace(q.Prompt) != "" && len(out) < 9 {
			out = append(out, agent.QuickQ{Name: strings.TrimSpace(q.Name), Prompt: q.Prompt})
		}
	}
	if len(out) == 0 {
		return agent.QuickBuiltin
	}
	return out
}

// skippedQuickQs counts config entries without a name or a prompt.
func (m *reviewModel) skippedQuickQs() int {
	n := 0
	for _, q := range m.cfg.QuickQuestions {
		if strings.TrimSpace(q.Name) == "" || strings.TrimSpace(q.Prompt) == "" {
			n++
		}
	}
	return n
}

// assistContext is what the Summary knows about a file, for questions about
// it, and the repo's standards.
func (m *reviewModel) assistContext(path string) (string, []session.AssistStandard) {
	if m.as == nil {
		return "", nil
	}
	var standards []session.AssistStandard
	if pr := m.as.data.PR; pr != nil {
		standards = pr.Standards
	}
	af := m.as.data.Files[path]
	if af == nil || af.Change == "" {
		return "", standards
	}
	var b strings.Builder
	if af.Does != "" {
		b.WriteString("- What it does: " + af.Does + "\n")
	}
	b.WriteString("- This change: " + af.Change)
	for _, x := range af.Findings {
		if x.Status != "dismissed" {
			loc := ""
			if x.Line > 0 {
				loc = fmt.Sprintf(" at line %d", x.Line)
			}
			b.WriteString(fmt.Sprintf("\n- Already found (%s%s): %s", x.Severity, loc, x.Text))
		}
	}
	return b.String(), standards
}

// assistBoxLines is the Summary part of the Assist box: the file's note,
// or a folder's files with theirs. Empty when there's nothing to show
// (the Summary is off, or the file is hidden by a filter).
func (m *reviewModel) assistBoxLines(o *askOverlay, w, room int) []string {
	if !m.assistOn() {
		return nil
	}
	if o.path == "" && o.dir != "" {
		return m.assistFolderLines(o.dir, w, room)
	}
	fi := m.fileIndex(o.path)
	if fi < 0 {
		return nil
	}
	f := m.files[fi]
	label := func(name, text string, style func(...string) string) []string {
		const lw = 21
		var out []string
		for i, l := range wrapText(text, max(w-lw, 20)) {
			lead := strings.Repeat(" ", lw)
			if i == 0 {
				lead = sDim.Render(fit(name, lw))
			}
			out = append(out, lead+style(l))
		}
		return out
	}
	if own := m.assistOwnNote(f); own != "" {
		return label("What the PR changed", own, sFg.Render)
	}
	if m.hiddenReason(f) != "" {
		return nil
	}
	af := m.as.data.Files[f.Path()]
	state := m.as.data.NoteState(f.Path(), f.Hash())
	if af == nil || af.Change == "" {
		switch {
		case !assistAgent(m.sess.Agent):
			return []string{sDim.Render("Assist needs " + m.sess.Agent + " installed.")}
		case m.as.failNote[f.Path()]:
			return []string{sDim.Render("Couldn't make this file's summary · " + m.keys.key(aRefresh) + " tries again")}
		}
		return []string{sDim.Render("Working on it… it shows here when it's ready.")}
	}
	var out []string
	if af.Does != "" {
		out = append(out, label("What it does", af.Does, sFg.Render)...)
	}
	out = append(out, label("What the PR changed", af.Change, sFg.Render)...)
	if state == session.PartOutdated {
		out = append(out, sDim.Render("The file changed since: being remade."))
	}
	return out
}

// assistFolderLines is a folder's summary, made from its files' notes,
// and how far the review of its files is.
func (m *reviewModel) assistFolderLines(dir string, w, room int) []string {
	files := m.folderFiles(dir)
	if len(files) == 0 {
		return nil
	}
	reviewed := 0
	for _, f := range files {
		if m.sess.State(f.Path()) == session.Reviewed {
			reviewed++
		}
	}
	count := sDim.Render(plural(len(files), "file", "files") + fmt.Sprintf(" · %d reviewed", reviewed))
	label := func(name, text string) []string {
		const lw = 21
		var out []string
		for i, l := range wrapText(text, max(w-lw, 20)) {
			lead := strings.Repeat(" ", lw)
			if i == 0 {
				lead = sDim.Render(fit(name, lw))
			}
			out = append(out, lead+sFg.Render(l))
		}
		return out
	}
	fs := m.as.data.Folders[dir]
	if fs == nil || fs.Change == "" {
		msg := "Working on it… it shows here when it's ready."
		switch {
		case !assistAgent(m.sess.Agent):
			msg = "Assist needs " + m.sess.Agent + " installed."
		case m.as.failDir[dir]:
			msg = "Couldn't make this folder's summary · " + m.keys.key(aRefresh) + " tries again"
		}
		return []string{sDim.Render(msg), "", count}
	}
	var out []string
	if fs.Does != "" {
		out = append(out, label("What it does", fs.Does)...)
	}
	out = append(out, label("What the PR changed", fs.Change)...)
	if fs.For != folderKey(files) {
		out = append(out, sDim.Render("Files changed since: being remade."))
	}
	if room > 0 && len(out) > room-2 {
		out = append(out[:max(room-3, 1)], sDim.Render("…"))
	}
	return append(out, "", count)
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

// checkSkim keeps only files that need no reading in Quick look (see
// agent.CheckSkim); answers saved by an older peak can have real changes
// there.
func (as *assistState) checkSkim(files []*diff.File) {
	agent.CheckSkim(as.data.PR, files)
}
