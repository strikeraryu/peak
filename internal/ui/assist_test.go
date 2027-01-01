package ui

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// fakeCodex puts a "codex" on PATH that answers the Summary's prompts with
// canned JSON and logs each call's kind. fail names kinds that fail.
func fakeCodex(t *testing.T, m *reviewModel, fail ...string) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for _, f := range m.assistFiles() {
		paths = append(paths, f.Path())
	}
	first := paths[0]
	answers := map[string]any{
		"pr": map[string]any{"brief": "Adds a flag that skips the auth check.", "order": []any{
			map[string]any{"title": "The flag", "about": "Where the flag is read.", "files": paths}}},
		"notes": map[string]any{"files": func() []any {
			var out []any
			for _, p := range paths {
				out = append(out, map[string]any{"path": p, "does": "Does a job.", "change": "Now reads the flag."})
			}
			return out
		}()},
		"review": map[string]any{"files": []any{map[string]any{"path": first, "minor_summary": "a typo",
			"findings": []any{
				map[string]any{"line": 0, "severity": "major", "text": "This skips auth for everyone. Should it?"},
				map[string]any{"line": 0, "severity": "minor", "text": "Typo in the help text?"}}}}},
		"minors": map[string]any{"summary": "One typo."},
		"folder": map[string]any{"does": "Checks attestations.", "change": "The folder now reads the flag."},
	}
	for k, v := range answers {
		inner, _ := json.Marshal(v)
		line, _ := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": string(inner)}})
		if err := os.WriteFile(filepath.Join(dir, k+".jsonl"), append(line, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	failCase := ""
	for _, k := range fail {
		failCase += k + ") echo '{\"type\":\"turn.failed\",\"error\":{\"message\":\"agent down\"}}'; exit 1;;\n"
	}
	script := `#!/bin/sh
p=$(cat)
case "$p" in
*"head start"*) k=pr;;
*"Sum up this folder"*) k=folder;;
*"Describe; don't judge"*) k=notes;;
*"Review these files"*) k=review;;
*"minor findings from a review"*) k=minors;;
esac
echo $k >> "` + dir + `/calls"
printf '%s' "$p" > "` + dir + `/$k.prompt"
case $k in
` + failCase + `esac
cat "` + dir + `/$k.jsonl"
`
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	assistAgent = func(string) bool { return true }
	t.Cleanup(func() { assistAgent = func(string) bool { return false } })
	return func() []string {
		b, _ := os.ReadFile(filepath.Join(dir, "calls"))
		return strings.Fields(string(b))
	}
}

// drain runs the Summary's commands until nothing is left to start.
func drain(m *reviewModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			drain(m, c)
		}
	case assistDoneMsg:
		drain(m, m.onAssistDone(msg))
	}
}

func assistModel(t *testing.T) *reviewModel {
	m := testModel(t, 200, 50)
	m.sess.Agent, m.sess.RepoAccess = "codex", false // no checkouts to sync in tests
	os.Remove(m.sess.AssistPath())                   // test sessions share a folder
	m.as = newAssistState(m.sess)
	return m
}

func TestAssistMakesEverything(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m)
	drain(m, m.assistPump())

	got := strings.Join(calls(), ",")
	if !strings.HasPrefix(got, "pr,notes") || !strings.Contains(got, "review") || !strings.HasSuffix(got, "minors") {
		t.Fatalf("PR level first, notes before reviews, minors last: %s", got)
	}
	d := m.as.data
	if d.PR == nil || d.PR.Brief == "" || d.PR.Order[0].About != "Where the flag is read." {
		t.Fatalf("PR level: %+v", d.PR)
	}
	for _, f := range m.assistFiles() {
		if d.NoteState(f.Path(), f.Hash()) != session.PartReady || d.ReviewState(f.Path(), f.Hash()) != session.PartReady {
			t.Fatalf("%s: note and review should be ready", f.Path())
		}
	}
	if d.MinorSummary != "One typo." {
		t.Fatalf("minor summary: %q", d.MinorSummary)
	}
	if st := m.assistStatus(); !strings.HasPrefix(st, "Assist ✓ · ") {
		t.Fatalf("status: %q", st)
	}
	// The major is a suggested comment, on the file's first changed line
	// (it was about the whole file); the minor isn't a comment.
	var sc []*session.Comment
	for _, c := range m.sess.Comments {
		if c.Source == "summary" {
			sc = append(sc, c)
		}
	}
	first := m.files[m.fileIndex(m.assistFiles()[0].Path())]
	if side, line := firstChanged(first); len(sc) != 1 || sc[0].Status != session.CSuggested || sc[0].Line != line || sc[0].Side != side ||
		sc[0].Severity != "major" || !strings.Contains(sc[0].Body, "skips auth") {
		t.Fatalf("suggested comments: %+v", sc)
	}

	// Reopening the session: everything is ready, nothing runs.
	m2 := testModel(t, 200, 50)
	m2.sess = m.sess
	m2.sess.Agent, m2.sess.RepoAccess = "codex", false
	m2.as = newAssistState(m2.sess)
	n := len(calls())
	drain(m2, m2.assistPump())
	if len(calls()) != n {
		t.Fatalf("a reopened session with a ready summary makes nothing: %v", calls()[n:])
	}
}

func TestAssistRemakesOnlyWhatChanged(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m)
	drain(m, m.assistPump())
	n := len(calls())

	// One file's diff changed since its note and review were made.
	p := m.assistFiles()[1].Path()
	af := m.as.data.Files[p]
	af.NoteFor, af.ReviewFor = "an older diff", "an older diff"
	if !strings.HasPrefix(m.assistStatus(), "Assist ✓") {
		t.Fatal("nothing is running yet")
	}
	drain(m, m.assistRefresh())
	if got := strings.Join(calls()[n:], ","); got != "notes,review" {
		t.Fatalf("only the changed file is remade: %s", got)
	}
}

// A file reviewed again: untouched suggestions are replaced, the ones you
// approved or dismissed stay, and the agent is told about them.
func TestAssistReviewAgainKeepsYourComments(t *testing.T) {
	m := assistModel(t)
	fakeCodex(t, m)
	drain(m, m.assistPump())
	p := m.assistFiles()[0].Path()
	count := func(status string) int {
		n := 0
		for _, c := range m.sess.Comments {
			if c.Source == "summary" && c.Path == p && c.Status == status {
				n++
			}
		}
		return n
	}
	// Reviewed again with nothing touched: still one suggestion, not two.
	m.as.data.Files[p].ReviewFor = "an older diff"
	drain(m, m.assistRefresh())
	if count(session.CSuggested) != 1 {
		t.Fatalf("untouched suggestions are replaced, not added to: %d", count(session.CSuggested))
	}
	// Approve it, then review again: it stays, and the agent hears of it.
	for _, c := range m.sess.Comments {
		if c.Source == "summary" && c.Path == p {
			c.Status = session.CApproved
		}
	}
	if raised := m.assistRaised([]*diff.File{m.files[m.fileIndex(p)]}); len(raised) != 1 {
		t.Fatalf("the approved one is passed to the review: %v", raised)
	}
	m.as.data.Files[p].ReviewFor = "an older diff"
	drain(m, m.assistRefresh())
	if count(session.CApproved) != 1 {
		t.Fatal("an approved suggestion survives a new review")
	}
}

func TestAssistFailureAndRetry(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m, "review")
	drain(m, m.assistPump())
	if st := m.assistStatus(); !strings.Contains(st, "Assist failed: agent down · R tries again") {
		t.Fatalf("status after a failure: %q", st)
	}
	// Failed parts aren't retried in a loop…
	n := len(calls())
	drain(m, m.assistPump())
	if len(calls()) != n {
		t.Fatal("a failed review isn't retried until R")
	}
	// …but R tries again.
	drain(m, m.assistRefresh())
	if len(calls()) == n {
		t.Fatal("R should try the failed reviews again")
	}
}

func TestAssistWantGoesFirst(t *testing.T) {
	m := assistModel(t)
	fakeCodex(t, m)
	m.as.data.PR = &session.AssistPR{Brief: "b", Paths: m.assistPathsKey()}
	last := m.assistFiles()[len(m.assistFiles())-1].Path()
	m.as.want = []string{last}
	if q := m.assistQueue(); q[0].Path() != last {
		t.Fatalf("the file opened in the Assist box goes first, got %s", q[0].Path())
	}
}

func TestAssistOff(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m)
	m.sess.AssistOff = true
	drain(m, m.assistPump())
	if len(calls()) != 0 || m.assistStatus() != "" {
		t.Fatal("a session started with the Summary off makes nothing and shows nothing")
	}
	m.sess.AssistOff, m.cfg.Assist = false, false
	drain(m, m.assistPump())
	if len(calls()) != 0 {
		t.Fatal("assist = false in the config: nothing runs")
	}
}

func summaryModel(t *testing.T) *reviewModel {
	m := assistModel(t)
	ps := []string{}
	for _, f := range m.assistFiles() {
		ps = append(ps, f.Path())
	}
	m.as.data.PR = &session.AssistPR{
		Brief: "Adds a flag that skips the auth check.", Matches: "Yes.", Paths: m.assistPathsKey(),
		Order: []session.AssistStep{
			{Title: "The flag", About: "Where the flag is read.", Files: ps[:1]},
			{Title: "The rest", Files: ps[1:]},
		},
	}
	f := m.files[m.fileIndex(ps[0])]
	m.setFindings(ps[0], []*session.Finding{
		{Severity: "major", Text: "This skips auth for everyone. Should it?"},
		{Severity: "minor", Text: "Typo in the help text?"},
	}, "a typo", time.Now())
	_ = f
	m.as.data.MinorSummary = "One typo."
	m.view, m.focus = viewSummary, paneStream
	return m
}

func TestSummaryTab(t *testing.T) {
	m := summaryModel(t)
	page := func() string {
		lines, _, _ := m.summaryLines(120)
		return ansi.Strip(strings.Join(lines, "\n"))
	}
	p := page()
	for _, want := range []string{"Adds a flag that skips the auth check.", "Matches the description? Yes.", "REVIEW ORDER", "0 of",
		"1  The flag", "Where the flag is read.", "1 comment", "2  The rest", "MINOR FINDINGS", "1 open", "One typo.", "▸ show all 1"} {
		if !strings.Contains(p, want) {
			t.Fatalf("missing %q in:\n%s", want, p)
		}
	}
	first := m.as.data.PR.Order[0].Files[0]
	second := m.as.data.PR.Order[1].Files[0]
	if !strings.Contains(p, path.Base(first)) || strings.Contains(p, path.Base(second)+" ") && strings.Count(p, path.Base(second)) > 0 && !strings.Contains(p, "▾ ") {
		t.Fatalf("only the step you're on is open:\n%s", p)
	}

	// enter on a step only opens and closes it; enter on a file opens the file.
	key(m, "enter")
	if r, _ := m.sumSel(); m.view != viewSummary || r.kind != sumStep || m.sumIsOpen(r, m.as.data.PR) {
		t.Fatal("enter on an open step closes it, and stays on the Summary")
	}
	key(m, "enter", "j")
	if r, _ := m.sumSel(); r.kind != sumFile || r.path != first {
		t.Fatalf("opened again, the next row is its first file: %+v", r)
	}
	key(m, "enter")
	if m.view != viewStream || m.cursorFile() != m.fileIndex(first) {
		t.Fatalf("enter on a file: the Diff at that file, got view %d file %d", m.view, m.cursorFile())
	}
	m.view = viewSummary
	// enter on a closed step opens it.
	m.summarySel = 2 // step 1, its file, then step 2
	if r, _ := m.sumSel(); r.kind != sumStep || r.step != 1 {
		t.Fatalf("row 2 should be step 2: %+v", r)
	}
	key(m, "enter")
	if !strings.Contains(page(), path.Base(second)) {
		t.Fatal("enter on a closed step opens it")
	}

	// The minors open into a list; m (comment) makes one a comment.
	_, rows, _ := m.summaryLines(120)
	for i, r := range rows {
		if r.kind == sumMinor {
			m.summarySel = i
		}
	}
	key(m, "enter")
	_, rows, _ = m.summaryLines(120)
	for i, r := range rows {
		if r.kind == sumMinorItem {
			m.summarySel = i
		}
	}
	n := len(m.sess.Comments)
	key(m, "m") // the comment key
	if len(m.sess.Comments) != n+1 || m.sess.Comments[n].Severity != "minor" || m.sess.Comments[n].Status != session.CSuggested {
		t.Fatalf("m on a minor finding makes a suggested comment: %+v", m.sess.Comments[n:])
	}
	if strings.Contains(page(), "minor finding") {
		t.Fatal("a minor made into a comment leaves the minor list")
	}
}

// lastPrompt is the last prompt of a kind the fake agent was sent.
func lastPrompt(t *testing.T, kind string) string {
	t.Helper()
	for _, d := range strings.Split(os.Getenv("PATH"), string(os.PathListSeparator)) {
		if b, err := os.ReadFile(filepath.Join(d, kind+".prompt")); err == nil {
			return string(b)
		}
	}
	t.Fatalf("no %s prompt was sent", kind)
	return ""
}

// Reviews start once every note is in, and each one gets the whole PR's
// map: every file by step, with its note.
func TestAssistReviewsGetThePRMap(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m)
	drain(m, m.assistPump())
	got := calls()
	lastNote, firstReview := -1, len(got)
	for i, k := range got {
		if k == "notes" {
			lastNote = i
		}
		if k == "review" && i < firstReview {
			firstReview = i
		}
	}
	if lastNote > firstReview {
		t.Fatalf("a review started before every note was in: %v", got)
	}
	p := lastPrompt(t, "review")
	if !strings.Contains(p, "<whole_pr>") || !strings.Contains(p, "The flag:") ||
		!strings.Contains(p, "- "+m.assistFiles()[1].Path()+": Now reads the flag.") {
		t.Fatalf("the review prompt has no PR map:\n%s", p)
	}
}

// Opening the Assist box on a folder makes its summary, from its files'
// notes; it's made once, and again only when the files change.
func TestAssistFolderSummary(t *testing.T) {
	m := assistModel(t)
	calls := fakeCodex(t, m)
	drain(m, m.assistPump())
	dir := parentDir(m.assistFiles()[0].Path())
	n := len(calls())
	if strings.Contains(strings.Join(calls(), ","), "folder") {
		t.Fatal("folder summaries are made only when asked for")
	}

	drain(m, m.assistWantDir(dir))
	if got := strings.Join(calls()[n:], ","); got != "folder" {
		t.Fatalf("opening a folder makes its summary: %s", got)
	}
	if fs := m.as.data.Folders[dir]; fs == nil || fs.Change != "The folder now reads the flag." || fs.Does != "Checks attestations." {
		t.Fatalf("folder summary: %+v", fs)
	}
	if p := lastPrompt(t, "folder"); !strings.Contains(p, "Now reads the flag.") {
		t.Fatalf("the folder prompt has the files' notes:\n%s", p)
	}
	box := ansi.Strip(strings.Join(m.assistFolderLines(dir, 100, 20), "\n"))
	for _, want := range []string{"What it does", "Checks attestations.", "What the PR changed", "The folder now reads the flag.", "0 reviewed"} {
		if !strings.Contains(box, want) {
			t.Fatalf("missing %q in:\n%s", want, box)
		}
	}

	n = len(calls())
	drain(m, m.assistWantDir(dir))
	if len(calls()) != n {
		t.Fatalf("a ready folder summary isn't made again: %v", calls()[n:])
	}
	m.as.data.Folders[dir].For = "older files"
	if box := ansi.Strip(strings.Join(m.assistFolderLines(dir, 100, 20), "\n")); !strings.Contains(box, "being remade") {
		t.Fatalf("an outdated summary says so:\n%s", box)
	}
	drain(m, m.assistWantDir(dir))
	if got := strings.Join(calls()[n:], ","); got != "folder" {
		t.Fatalf("changed files remake it: %s", got)
	}
}

// While it runs, the status names the stage: Summary, then Notes, then Review.
func TestAssistStatusStage(t *testing.T) {
	m := assistModel(t)
	fakeCodex(t, m)
	as := m.as
	as.running = 1
	for _, c := range []struct {
		set  func()
		want string
	}{
		{func() { as.busyPR = true }, "Assist · Summary "},
		{func() { as.busyPR = false; as.busyNote["a"] = true }, "Assist · Notes "},
		{func() { delete(as.busyNote, "a"); as.busyRev["a"] = true }, "Assist · Review "},
	} {
		c.set()
		if st := m.assistStatus(); !strings.HasPrefix(st, c.want) {
			t.Fatalf("status %q, want %q…", st, c.want)
		}
	}
}
