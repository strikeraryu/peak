package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "c")
	return git(t, dir, "rev-parse", "HEAD")
}

// run feeds a command's messages (and a batch's) back into the model.
func run(m *reviewModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case sinceMsg:
		m.onSince(msg)
	}
}

func shownText(m *reviewModel, fi int) string {
	var b strings.Builder
	for _, h := range m.hunksFor(fi) {
		for _, l := range h.Lines {
			b.WriteString(l.Text + "\n")
		}
	}
	return b.String()
}

func TestWatchSinceWatched(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	base := commitFile(t, repo, "one\ntwo\nthree\n")
	h1 := commitFile(t, repo, "one\ntwo CHANGED\nthree\n")
	h2 := commitFile(t, repo, "one EDITED\ntwo CHANGED\nthree\nfour NEW\n")
	prDiff := func(head string) string { return git(t, repo, "diff", base, head) + "\n" }

	m := testModel(t, 200, 50)
	files, err := diff.Parse(prDiff(h1))
	if err != nil {
		t.Fatal(err)
	}
	m.files, m.byPath = files, map[string]int{"a.go": 0}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.RepoPath, m.sess.HeadSHA, m.sess.BaseSHA = repo, h1, base
	m.focus, m.view = paneStream, viewStream
	m.invalidate()
	m.buildRows()

	// 1. Watch it: the watch point is the PR's head now.
	m.cursor = m.rowOfFile(0)
	key(m, "w")
	if fs := m.sess.Files["a.go"]; fs == nil || fs.State != session.Watch || fs.WatchSHA != h1 {
		t.Fatalf("w should watch from %s: %+v", h1[:7], fs)
	}
	// Protected from git's cleanup.
	run(m, m.keepWatchPoints())
	if got := git(t, repo, "rev-parse", "refs/peak/9000/watch/"+h1); got != h1 {
		t.Fatalf("watch point ref: %q", got)
	}

	// 2. No changes yet: a note, no hunks, +0 −0.
	m.sess.Folded["a.go"] = false
	m.buildRows()
	if k, _ := m.since(0); k != sinceSame {
		t.Fatalf("nothing pushed: want sinceSame, got %d", k)
	}
	if !strings.Contains(m.sinceNote(0), "No changes since you watched") {
		t.Fatalf("note: %q", m.sinceNote(0))
	}
	if h := ansi.Strip(m.renderFileHeader(0, 160, false)); !strings.Contains(h, "+0 −0") || !strings.Contains(h, "since watched · "+h1[:7]) {
		t.Fatalf("header: %q", h)
	}

	// 3. A push changes it: still in Watch, tagged, open, only the new
	// changes.
	m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: h2, BaseRefOid: base}, diff: prDiff(h2)})
	if m.sess.State("a.go") != session.Watch || !m.sess.Updated["a.go"] {
		t.Fatal("changed Watch file: stays in Watch, tagged")
	}
	if m.folded(0) {
		t.Fatal("an updated Watch file should open")
	}
	m.buildRows()
	run(m, m.sinceCmds())
	if k, _ := m.since(0); k != sinceReady {
		t.Fatalf("want the since-watched diff, got %d", k)
	}
	got := shownText(m, 0)
	if !strings.Contains(got, "four NEW") || !strings.Contains(got, "one EDITED") {
		t.Fatalf("since watched should show the new changes:\n%s", got)
	}
	for _, h := range m.hunksFor(0) {
		for _, l := range h.Lines {
			if strings.Contains(l.Text, "two CHANGED") && l.Kind != diff.Context {
				t.Fatalf("the change from before watching isn't new: %+v", l)
			}
		}
	}
	if h := ansi.Strip(m.renderFileHeader(0, 160, false)); !strings.Contains(h, h1[:7]+" → "+h2[:7]) || !strings.Contains(h, "+2 −1") {
		t.Fatalf("header should show since watched and its counts: %q", h)
	}
	if hint := ansi.Strip(m.renderHints()); !strings.Contains(hint, "t full diff") || !strings.Contains(hint, "W re-watch from now") {
		t.Fatalf("hints: %q", hint)
	}

	// 4. A removed line here is the watched version: no comment on it.
	for i, r := range m.rows {
		if r.kind == rLine && r.file == 0 {
			if l, rt := m.lineAt(r); rt == nil && l != nil && l.Kind == diff.Del {
				m.cursor = i
				break
			}
		}
	}
	key(m, "m")
	if m.overlay != nil || !strings.Contains(m.toast, "from when you watched") {
		t.Fatalf("m on a watched-version line: %q", m.toast)
	}

	// 5. t: the full PR diff, and back.
	key(m, "t")
	if !strings.Contains(shownText(m, 0), "two CHANGED") || m.wantsSince(0) {
		t.Fatal("t should show the full PR diff")
	}
	key(m, "t")
	if !m.wantsSince(0) {
		t.Fatal("t again: back to since watched")
	}

	// 6. W: re-watch from now — nothing new, tag gone.
	m.cursor = m.rowOfFile(0)
	key(m, "W")
	if fs := m.sess.Files["a.go"]; fs.WatchSHA != h2 || m.sess.Updated["a.go"] || fs.State != session.Watch {
		t.Fatalf("W should move the watch point to %s and clear the tag: %+v", h2[:7], fs)
	}
	if k, _ := m.since(0); k != sinceSame {
		t.Fatal("after W, nothing has changed since watched")
	}

	// 7. u puts the old watch point and the tag back.
	key(m, "u")
	if fs := m.sess.Files["a.go"]; fs.WatchSHA != h1 || !m.sess.Updated["a.go"] {
		t.Fatalf("u should restore the watch point and tag: %+v", fs)
	}

	// 8. w on a Watch file un-watches it (to To review).
	m.cursor = m.rowOfFile(0)
	key(m, "w")
	if m.sess.State("a.go") != session.Unreviewed {
		t.Fatal("w on a Watch file un-watches it")
	}
}

func TestWatchPointMissing(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	base := commitFile(t, repo, "one\n")
	h := commitFile(t, repo, "one\ntwo\n")
	m := testModel(t, 200, 50)
	files, _ := diff.Parse(git(t, repo, "diff", base, h) + "\n")
	m.files, m.byPath = files, map[string]int{"a.go": 0}
	m.sess.Files, m.sess.Filters.Presets = map[string]*session.FileState{}, map[string]bool{}
	m.sess.RepoPath, m.sess.HeadSHA = repo, h
	m.sess.Files["a.go"] = &session.FileState{State: session.Watch, PatchHash: "old", WatchSHA: "1234567deadbeef1234567deadbeef1234567dea"}
	m.sess.Updated = map[string]bool{"a.go": true}
	m.invalidate()
	m.buildRows()
	run(m, m.sinceCmds())
	if k, _ := m.since(0); k != sinceFailed {
		t.Fatalf("missing watch point: want sinceFailed, got %d", k)
	}
	if !strings.Contains(m.sinceNote(0), "can't find commit 1234567") || !strings.Contains(shownText(m, 0), "two") {
		t.Fatalf("should say so and show the full diff: %q", m.sinceNote(0))
	}
}

func TestAdoptWatchPoint(t *testing.T) {
	m := testModel(t, 200, 50)
	f := m.files[0]
	m.sess.HeadSHA = "abc1234"
	m.sess.Files = map[string]*session.FileState{
		f.Path():          {State: session.Watch, PatchHash: f.Hash()}, // unchanged since: safe
		m.files[1].Path(): {State: session.Watch, PatchHash: "changed"},
	}
	m.adoptWatchPoints()
	if m.sess.Files[f.Path()].WatchSHA != "abc1234" {
		t.Fatal("unchanged old watch: adopts the head as its watch point")
	}
	if m.sess.Files[m.files[1].Path()].WatchSHA != "" {
		t.Fatal("changed old watch: no watch point to guess")
	}
}
