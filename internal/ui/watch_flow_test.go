package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// watchedAndPushed: a.go watched at h1, then a push (h2) changed it.
func watchedAndPushed(t *testing.T) (m *reviewModel, h1, h2 string) {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	base := commitFile(t, repo, "one\ntwo\nthree\n")
	h1 = commitFile(t, repo, "one\ntwo CHANGED\nthree\n")
	h2 = commitFile(t, repo, "one\ntwo CHANGED\nthree\nfour NEW\n")
	m = testModel(t, 200, 50)
	files, _ := diff.Parse(git(t, repo, "diff", base, h1) + "\n")
	m.files, m.byPath = files, map[string]int{"a.go": 0}
	m.sess.Files, m.sess.Comments, m.sess.Filters.Presets = map[string]*session.FileState{}, nil, map[string]bool{}
	m.sess.RepoPath, m.sess.HeadSHA, m.sess.BaseSHA = repo, h1, base
	m.focus, m.view = paneStream, viewStream
	m.invalidate()
	m.cursor = m.rowOfFile(0)
	key(m, "w")
	m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: h2, BaseRefOid: base}, diff: git(t, repo, "diff", base, h2) + "\n"})
	m.buildRows()
	run(m, m.sinceCmds())
	m.cursor = m.rowOfFile(0)
	return m, h1, h2
}

// view says what a.go shows: "since:new" (only the change since
// watched), "same" (no changes since watched), or "full" (the whole PR
// diff), checking the rows, the note and the header agree.
func view(t *testing.T, m *reviewModel) string {
	t.Helper()
	m.buildRows()
	run(m, m.sinceCmds())
	var code []string
	note := ""
	for _, r := range m.rows {
		if r.file != 0 {
			continue
		}
		switch r.kind {
		case rLine, rPair:
			l, rt := m.lineAt(r)
			if rt != nil && rt.Kind == diff.Add {
				code = append(code, "+"+rt.Text)
			} else if l != nil && l.Kind == diff.Del {
				code = append(code, "-"+l.Text)
			}
		case rNote:
			note = r.text
		}
	}
	got := strings.Join(code, ",")
	switch {
	case got == "+four NEW" && note == "":
		return "since:new"
	case got == "" && strings.Contains(note, "No changes since you watched"):
		return "same"
	case got == "-two,+two CHANGED,+four NEW" && note == "":
		return "full"
	}
	return "WRONG rows=" + got + " note=" + note
}

func TestWatchFlows(t *testing.T) {
	t.Run("W then u", func(t *testing.T) {
		m, h1, _ := watchedAndPushed(t)
		if v := view(t, m); v != "since:new" {
			t.Fatalf("after the push: %s", v)
		}
		key(m, "W")
		if v := view(t, m); v != "same" {
			t.Fatalf("after W: %s", v)
		}
		if m.folded(0) {
			t.Fatal("W shouldn't fold the file you're looking at")
		}
		key(m, "u")
		if v := view(t, m); v != "since:new" || m.sess.Files["a.go"].WatchSHA != h1 || !m.sess.Updated["a.go"] {
			t.Fatalf("after u: %s", v)
		}
	})
	t.Run("unwatch, watch again", func(t *testing.T) {
		m, _, h2 := watchedAndPushed(t)
		key(m, "w") // unwatch
		if m.sess.State("a.go") != session.Unreviewed {
			t.Fatal("w should unwatch")
		}
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "full" {
			t.Fatalf("unwatched: the full diff, got %s", v)
		}
		m.cursor = m.rowOfFile(0)
		key(m, "w") // watch again: from now
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "same" || m.sess.Files["a.go"].WatchSHA != h2 {
			t.Fatalf("watched again: from now, nothing new, got %s", v)
		}
	})
	t.Run("unwatch then u", func(t *testing.T) {
		m, h1, _ := watchedAndPushed(t)
		key(m, "w")
		key(m, "u")
		if v := view(t, m); v != "since:new" || m.sess.Files["a.go"].WatchSHA != h1 {
			t.Fatalf("u after unwatching: back to since watched from %s, got %s", h1[:7], v)
		}
	})
	t.Run("full diff, unwatch, watch again", func(t *testing.T) {
		m, _, _ := watchedAndPushed(t)
		key(m, "t")
		if v := view(t, m); v != "full" {
			t.Fatalf("t: %s", v)
		}
		m.cursor = m.rowOfFile(0)
		key(m, "w")
		m.cursor = m.rowOfFile(0)
		key(m, "w")
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "same" {
			t.Fatalf("a new watch starts in since watched, got %s", v)
		}
	})
	t.Run("reviewed then u", func(t *testing.T) {
		m, _, _ := watchedAndPushed(t)
		key(m, "r")
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "full" {
			t.Fatalf("reviewed: the full diff, got %s", v)
		}
		key(m, "u")
		if v := view(t, m); v != "since:new" {
			t.Fatalf("u: back to since watched, got %s", v)
		}
	})
	t.Run("W, push again, u", func(t *testing.T) {
		m, _, _ := watchedAndPushed(t)
		key(m, "W")
		key(m, "u")
		key(m, "t")
		key(m, "t")
		if v := view(t, m); v != "since:new" {
			t.Fatalf("t twice after u: %s", v)
		}
	})
}

func TestWatchFlowsMore(t *testing.T) {
	t.Run("second push: since the watch point, both pushes", func(t *testing.T) {
		m, h1, _ := watchedAndPushed(t)
		repo, base := m.sess.RepoPath, m.sess.BaseSHA
		h3 := commitFile(t, repo, "one\ntwo CHANGED\nthree\nfour NEW\nfive NEWER\n")
		m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: h3, BaseRefOid: base}, diff: git(t, repo, "diff", base, h3) + "\n"})
		m.buildRows()
		run(m, m.sinceCmds())
		var adds []string
		for _, h := range m.hunksFor(0) {
			for _, l := range h.Lines {
				if l.Kind == diff.Add {
					adds = append(adds, l.Text)
				}
			}
		}
		if strings.Join(adds, ",") != "four NEW,five NEWER" || m.sess.Files["a.go"].WatchSHA != h1 {
			t.Fatalf("since %s: want both pushes' changes, got %v", h1[:7], adds)
		}
	})
	t.Run("a push that undoes the change: nothing new again", func(t *testing.T) {
		m, _, _ := watchedAndPushed(t)
		repo, base := m.sess.RepoPath, m.sess.BaseSHA
		h3 := commitFile(t, repo, "one\ntwo CHANGED\nthree\n") // back to the watched version
		m.applyRefresh(refreshMsg{pr: &gh.PR{HeadRefOid: h3, BaseRefOid: base}, diff: git(t, repo, "diff", base, h3) + "\n"})
		if m.sess.Updated["a.go"] {
			t.Fatal("same as when watched: no ↻")
		}
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "same" {
			t.Fatalf("got %s", v)
		}
	})
	t.Run("u after watching a ↻ file from To review", func(t *testing.T) {
		m, _, _ := watchedAndPushed(t)
		m.sess.SetState("a.go", session.Unreviewed, "")
		m.sess.Updated["a.go"] = true // e.g. a Reviewed file a push changed
		m.invalidate()
		m.cursor = m.rowOfFile(0)
		key(m, "w")
		if m.sess.Updated["a.go"] {
			t.Fatal("watching clears ↻")
		}
		key(m, "u")
		if m.sess.State("a.go") != session.Unreviewed || !m.sess.Updated["a.go"] {
			t.Fatal("u: back to To review with ↻")
		}
		m.sess.Folded["a.go"] = false
		if v := view(t, m); v != "full" {
			t.Fatalf("got %s", v)
		}
	})
	t.Run("folder watch keeps existing watch points", func(t *testing.T) {
		m, h1, _ := watchedAndPushed(t)
		idx := []int{0}
		m.setStates(idx, session.Watch)
		if m.sess.Files["a.go"].WatchSHA != h1 || !m.sess.Updated["a.go"] {
			t.Fatal("watching an already watched file (e.g. its folder) keeps its watch point and ↻")
		}
	})
	t.Run("reopening the review", func(t *testing.T) {
		m, h1, _ := watchedAndPushed(t)
		b, _ := json.Marshal(m.sess)
		var s session.Session
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		r := newReviewModel(m.cfg, &s, m.files, false)
		r.resize(200, 50)
		r.focus, r.view = paneStream, viewStream
		if r.sess.Files["a.go"].WatchSHA != h1 {
			t.Fatal("the watch point is saved")
		}
		if v := view(t, r); v != "since:new" {
			t.Fatalf("reopened: %s", v)
		}
	})
}
