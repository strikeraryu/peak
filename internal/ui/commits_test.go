package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// commitRepo is a PR of three commits over a.go and b.go:
//
//	c1  a.go: two → TWO
//	c2  b.go: x → X
//	c3  a.go: adds "four"
type commitRepo struct {
	dir, base, c1, c2, c3 string
}

func writeCommit(t *testing.T, dir, msg string, files map[string]string) string {
	t.Helper()
	for p, text := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

func newCommitRepo(t *testing.T) commitRepo {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	r := commitRepo{dir: dir}
	r.base = writeCommit(t, dir, "base", map[string]string{"a.go": "one\ntwo\nthree\n", "b.go": "x\n"})
	r.c1 = writeCommit(t, dir, "shout two\n\nbody line", map[string]string{"a.go": "one\nTWO\nthree\n"})
	r.c2 = writeCommit(t, dir, "shout x", map[string]string{"b.go": "X\n"})
	r.c3 = writeCommit(t, dir, "add four", map[string]string{"a.go": "one\nTWO\nthree\nfour\n"})
	return r
}

func commitsModel(t *testing.T, r commitRepo) *reviewModel {
	t.Helper()
	files, err := diff.Parse(git(t, r.dir, "diff", r.base, r.c3) + "\n")
	if err != nil {
		t.Fatal(err)
	}
	m := testModel(t, 200, 50)
	m.files, m.byPath = files, map[string]int{}
	for i, f := range files {
		m.byPath[f.Path()] = i
	}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.RepoPath, m.sess.HeadSHA, m.sess.BaseSHA = r.dir, r.c3, r.base
	m.sess.Range, m.rangeFiles = nil, nil
	m.objectsOK = true
	m.focus, m.view = paneStream, viewStream
	m.invalidate()
	if msg, ok := m.loadCommits()().(commitsMsg); ok {
		m.onCommits(msg)
	}
	return m
}

// shownPaths are the files in the Diff, in order.
func shownPaths(m *reviewModel) []string {
	var out []string
	for _, r := range m.rows {
		if r.kind == rFile {
			out = append(out, m.files[r.file].Path())
		}
	}
	return out
}

// added is the text of a file's added lines as shown.
func added(m *reviewModel, path string) string {
	m.hunksFor(m.byPath[path]) // asks for it if it's not here yet
	run(m, m.sinceCmds())
	var b strings.Builder
	for _, h := range m.hunksFor(m.byPath[path]) {
		for _, l := range h.Lines {
			if l.Kind == diff.Add {
				b.WriteString(l.Text + ";")
			}
		}
	}
	return b.String()
}

func TestCommitsList(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	if len(m.commits) != 3 {
		t.Fatalf("want 3 commits, got %d (%v)", len(m.commits), m.commitsErr)
	}
	c := m.commits[0]
	if c.SHA != r.c1 || c.Subject != "shout two" || c.Body != "body line" || c.Add != 1 || c.Del != 1 {
		t.Fatalf("first commit: %+v", c)
	}
	if len(c.Files) != 1 || c.Files[0].Path != "a.go" || c.Files[0].Status != "M" {
		t.Fatalf("files: %+v", c.Files)
	}
	if m.commits[2].SHA != r.c3 {
		t.Fatal("oldest first")
	}
	// The page shows them, and the selected commit's details.
	key(m, "2")
	if m.view != viewCommits {
		t.Fatal("2 opens the Commits page")
	}
	key(m, "j")
	page := ansi.Strip(strings.Join(m.renderCommits(150, 40), "\n"))
	for _, want := range []string{"All changes", short(r.c1), "shout two", "shout x", "add four", "body line", "FILES · 1"} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q:\n%s", want, page)
		}
	}
}

func TestPageKeys(t *testing.T) {
	m := commitsModel(t, newCommitRepo(t))
	for k, v := range map[string]viewKind{"3": viewSummary, "2": viewCommits, "1": viewStream} {
		key(m, k)
		if m.view != v {
			t.Errorf("%s: view %d, want %d", k, m.view, v)
		}
	}
}

func TestRangeFrom(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "j")
	key(m, "j") // c2
	key(m, "enter")
	if m.view != viewStream || m.sess.Range == nil || m.sess.Range.Commit != r.c2 || m.sess.Range.Only {
		t.Fatalf("enter on c2: from c2 in the Diff, got %+v view %d", m.sess.Range, m.view)
	}
	// From c2 on: c2 (b.go) and c3 (a.go's "four"), not c1's TWO.
	if got := strings.Join(shownPaths(m), ","); got != "a.go,b.go" {
		t.Fatalf("files from c2: %s", got)
	}
	if got := added(m, "a.go"); got != "four;" {
		t.Fatalf("a.go from c2: %q", got)
	}
	if got := added(m, "b.go"); got != "X;" {
		t.Fatalf("b.go from c2 (its own change): %q", got)
	}
	if got := m.rangeHeadline(); got != "commits 2–3 of 3" {
		t.Fatalf("headline: %q", got)
	}
	// File headers stay quiet while they show the chosen commits.
	if tag := m.watchTag(m.byPath["a.go"], false); tag != "" {
		t.Fatalf("a.go's header tag: %q", tag)
	}

	// From c3 on: only a.go.
	key(m, "2")
	key(m, "j")
	key(m, "enter")
	if m.sess.Range == nil || m.sess.Range.Commit != r.c3 {
		t.Fatalf("enter on c3: %+v", m.sess.Range)
	}
	if got := strings.Join(shownPaths(m), ","); got != "a.go" {
		t.Fatalf("files from c3: %s", got)
	}
	// The top section's All row says which commits; the title stays the
	// tabs, and the Diff has no extra line.
	if all := ansi.Strip(m.renderHeader()[1]); !strings.Contains(all, `◆ commit 3 of 3  ·  esc all changes  ·  "add four"`) {
		t.Fatalf("All row: %q", all)
	}
	if got := ansi.Strip(m.streamTitle(true)); got != "Diff 1 │ Commits 2 │ Assist Summary 3" {
		t.Fatalf("title: %q", got)
	}
	if out := m.renderStream(80, 10); !strings.Contains(ansi.Strip(out[0]), "a.go") {
		t.Fatalf("the Diff starts with the file, got %q", ansi.Strip(out[0]))
	}
	if h := ansi.Strip(m.renderHints()); strings.Contains(h, "esc all changes") || !strings.Contains(h, "t full diff") {
		t.Fatalf("hints: %q", h)
	}
	// "four" is the head's line and in the PR's diff: it takes comments.
	for i, row := range m.rows {
		if _, right := m.lineAt(row); right != nil && right.Text == "four" {
			if why := m.sinceBlocks(m.rows[i]); why != "" {
				t.Fatalf("comment on four: %s", why)
			}
		}
	}
	// t: the full PR diff for the file, and back.
	m.cursor = m.rowOfFile(m.byPath["a.go"])
	key(m, "t")
	if got := added(m, "a.go"); got != "TWO;four;" {
		t.Fatalf("t should show the full diff: %q", got)
	}
	if tag := m.watchTag(m.byPath["a.go"], false); tag != "full diff" {
		t.Fatalf("after t, a.go's header: %q", tag)
	}
	key(m, "t")
	if got := added(m, "a.go"); got != "four;" {
		t.Fatalf("t again: back to the range: %q", got)
	}
	// esc: all changes again.
	key(m, "esc")
	if m.sess.Range != nil || strings.Join(shownPaths(m), ",") != "a.go,b.go" {
		t.Fatalf("esc should show all changes: %v %v", m.sess.Range, shownPaths(m))
	}
}

func TestRangeOnlyCommit(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "j") // c1
	key(m, "s")
	if m.sess.Range == nil || !m.sess.Range.Only || m.sess.Range.Parent != r.base {
		t.Fatalf("s on c1: only c1, got %+v", m.sess.Range)
	}
	if got := strings.Join(shownPaths(m), ","); got != "a.go" {
		t.Fatalf("files in c1: %s", got)
	}
	if got := added(m, "a.go"); got != "TWO;" {
		t.Fatalf("a.go in c1: %q", got)
	}
	// An older commit's lines aren't the head's: no comments.
	for _, row := range m.rows {
		if row.kind == rLine || row.kind == rPair {
			if why := m.sinceBlocks(row); !strings.Contains(why, "full diff") {
				t.Fatalf("a line of an older commit should point to the full diff: %q", why)
			}
			break
		}
	}
}

func TestRangeWinsOverWatch(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	m.cursor = m.rowOfFile(m.byPath["a.go"])
	key(m, "w") // watched at the head: "no changes since watched"
	if k, _ := m.since(m.byPath["a.go"]); k != sinceSame {
		t.Fatalf("just watched: %d", k)
	}
	key(m, "2")
	key(m, "G") // c3
	key(m, "enter")
	if got := added(m, "a.go"); got != "four;" {
		t.Fatalf("the range wins over Watch: %q", got)
	}
	if m.sess.Files["a.go"].WatchSHA != r.c3 {
		t.Fatal("the watch point doesn't change")
	}
	key(m, "esc")
	if k, _ := m.since(m.byPath["a.go"]); k != sinceSame {
		t.Fatalf("all changes again: Watch shows since watched: %d", k)
	}
}

func TestRangeFromLastCommit(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "G")
	key(m, "enter")
	if m.sess.Range == nil || m.sess.Range.Commit != r.c3 || added(m, "a.go") != "four;" {
		t.Fatalf("from the last commit: just its changes, got %+v", m.sess.Range)
	}
}

func TestRangeGoneAfterRebase(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "j")
	key(m, "j") // c2
	key(m, "enter")
	// Force-push: a new history without c2.
	git(t, r.dir, "checkout", "-q", "-b", "other", r.base)
	n1 := writeCommit(t, r.dir, "redo", map[string]string{"a.go": "one\nTWO\nthree\nfour\n"})
	prDiff := git(t, r.dir, "diff", r.base, n1) + "\n"
	m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: n1, BaseRefOid: r.base}, diff: prDiff})
	m.objectsOK = true
	m.loadRange()
	if m.sess.Range != nil {
		t.Fatal("a range whose commit left the PR goes")
	}
}

func TestRangeSavedWithSession(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "G") // from c3: only a.go
	key(m, "enter")
	// A new model on the same session: the range is still on.
	m2 := newReviewModel(m.cfg, m.sess, m.files, false)
	m2.width, m2.height = m.width, m.height
	m2.buildRows()
	if !m2.inRangeView() || strings.Join(shownPaths(m2), ",") != "a.go" {
		t.Fatalf("reopened: %v %v", m2.sess.Range, shownPaths(m2))
	}
}

func TestSinceLastReview(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	m.lastReview = gh.LastReview{Commit: r.c1, At: time.Now()}
	key(m, "2")
	page := ansi.Strip(strings.Join(m.renderCommits(150, 40), "\n"))
	if !strings.Contains(page, "Since your last review") || !strings.Contains(page, "2 new commits") {
		t.Fatalf("page:\n%s", page)
	}
	key(m, "j") // Since your last review
	key(m, "enter")
	if m.sess.Range == nil || m.sess.Range.Commit != r.c1 {
		t.Fatalf("since the last review: %+v", m.sess.Range)
	}
	if got := strings.Join(shownPaths(m), ","); got != "a.go,b.go" {
		t.Fatalf("files since c1: %s", got)
	}
	if got := m.rangeHeadline(); got != "since your last review · commits 2–3 of 3" {
		t.Fatalf("headline: %q", got)
	}

	// Reviewed at the head: nothing new.
	m.setRange(nil)
	m.lastReview.Commit = r.c3
	key(m, "2")
	m.commitSel = 1
	key(m, "enter")
	if m.sess.Range != nil {
		t.Fatal("no new commits: no range")
	}
	// Its commit gone (force-push): says so, no range.
	m.lastReview.Commit = "0123456789abcdef0123456789abcdef01234567"
	m.commitSel = 1
	key(m, "enter")
	if m.sess.Range != nil {
		t.Fatal("a review commit that left the PR: no range")
	}
}

func TestNewCommitMarks(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	m.prevSeen = r.c1 // last here when c1 was the head
	if m.isNewCommit(0) || !m.isNewCommit(1) || !m.isNewCommit(2) {
		t.Fatal("c2 and c3 came after the last visit")
	}
	page := ansi.Strip(strings.Join(m.renderCommits(150, 40), "\n"))
	if strings.Count(page, "◆ ") != 3 || !strings.Contains(page, "◆ new since you were last here") { // two commits and the legend
		t.Fatalf("two new commits marked, and the legend:\n%s", page)
	}
	m.prevSeen = ""
	if m.isNewCommit(2) {
		t.Fatal("first visit: nothing is new")
	}
	// Saving remembers the head for next time.
	m.save()
	if m.sess.SeenHead != r.c3 {
		t.Fatalf("seen head: %q", m.sess.SeenHead)
	}
}

func TestRangeNumbers(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	explore := func() string { return ansi.Strip(strings.Join(m.renderExplorer(60, 20), "\n")) }
	if !strings.Contains(explore(), "+2 −1") {
		t.Fatalf("all changes: a.go's whole PR +2 −1:\n%s", explore())
	}
	key(m, "2")
	key(m, "G") // from c3: a.go +1 −0
	key(m, "enter")
	if e := explore(); !strings.Contains(e, "+1 −0") || strings.Contains(e, "+2 −1") {
		t.Fatalf("from c3: Explore shows the range's +1 −0:\n%s", e)
	}
	if st := m.data.stats.all; st.files != 1 || st.add != 1 || st.del != 0 {
		t.Fatalf("top lines: %+v", st)
	}
	// t: the file shows the full diff, and its numbers follow.
	m.cursor = m.rowOfFile(m.byPath["a.go"])
	key(m, "t")
	if !strings.Contains(explore(), "+2 −1") {
		t.Fatalf("t: the full diff's numbers:\n%s", explore())
	}
}

// The list dims the commits that enter on the cursor's row wouldn't show
// (previewFrom is the first one it shows; tests render without colour).
func TestCommitsPreview(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	m.lastReview = gh.LastReview{Commit: r.c1, At: time.Now()}
	key(m, "2")
	if got := m.previewFrom(); got != 0 {
		t.Fatalf("All changes: every commit, got from %d", got)
	}
	key(m, "j") // Since your last review (c1): c2 on
	if got := m.previewFrom(); got != 1 {
		t.Fatalf("since the last review: from c2, got %d", got)
	}
	key(m, "j")
	key(m, "j")
	key(m, "j") // c3: just it
	if got := m.previewFrom(); got != 2 {
		t.Fatalf("on c3: from c3, got %d", got)
	}
	lines, _ := m.commitsLines(120)
	if page := ansi.Strip(strings.Join(lines, "\n")); !strings.Contains(page, "2 new commits (2–3 of 3)") {
		t.Fatalf("the last-review row names the commits:\n%s", page)
	}
}

// Pinning a commit shows its files' diffs straight away: no file waits on
// its own git call, showing as "Working out the changes…" first.
func TestRangeOpensWithDiffs(t *testing.T) {
	r := newCommitRepo(t)
	m := commitsModel(t, r)
	key(m, "2")
	key(m, "j") // c1
	key(m, "enter")
	if m.sess.Range == nil {
		t.Fatal("enter on c1 chose no range")
	}
	for _, p := range shownPaths(m) {
		if k, _ := m.since(m.byPath[p]); k != sinceReady {
			t.Errorf("%s: %v right after pinning, want its diff ready", p, k)
		}
	}
	if len(m.sinceWanted) != 0 {
		t.Fatalf("files still asked git one by one: %v", m.sinceWanted)
	}
	if got := added(m, "a.go"); got != "TWO;four;" {
		t.Fatalf("a.go from c1: %q", got)
	}
}
