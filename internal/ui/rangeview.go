package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// A range, chosen on the Commits page, is a way of looking at part of the
// PR: the changes since a commit, or only one commit's changes. While it's
// on, Explore and the Diff show only the files it changed, and each file's
// diff is the range's (t switches a file to the full PR diff). It wins over
// "since watched"; watch points don't change.

// inRangeView reports whether a range is on and its files are known.
func (m *reviewModel) inRangeView() bool {
	return m.sess.Range != nil && m.rangeFiles != nil
}

// inRange reports whether the file shows in the current range (always, with
// no range on).
func (m *reviewModel) inRange(p string) bool {
	if !m.inRangeView() {
		return true
	}
	_, ok := m.rangeFiles[p]
	return ok
}

// fileNums is a file's added and deleted lines as the Diff shows them: the
// chosen range's while one is on (unless t switched the file to the full
// diff), else the PR's.
func (m *reviewModel) fileNums(f *diff.File) (add, del int) {
	if m.inRangeView() && !m.rangeFull[f.Path()] {
		c := m.rangeFiles[f.Path()]
		return c.Add, c.Del
	}
	return f.Additions, f.Deletions
}

// loadRange works out which files the saved range changed. It's local git,
// quick. When the commits aren't here yet (peak is still fetching them) it
// waits for them; when the range's commit isn't in the PR any more (a
// rebase or force-push), the range goes.
func (m *reviewModel) loadRange() {
	r := m.sess.Range
	m.rangeFiles, m.rangePending = nil, false
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dir := m.sess.RepoPath
	from, to := r.FromTo(m.sess.HeadSHA)
	if !gh.HasObject(ctx, dir, from) || !gh.HasObject(ctx, dir, to) {
		if m.objectsOK {
			m.dropRange("its commit " + short(r.Commit) + " isn't in the PR any more (rebased or force-pushed)")
			return
		}
		m.rangePending = true // back when the commits are fetched
		return
	}
	if !gh.IsAncestor(ctx, dir, r.Commit, m.sess.HeadSHA) {
		m.dropRange("its commit " + short(r.Commit) + " isn't in the PR any more (rebased or force-pushed)")
		return
	}
	files, err := gh.ChangedFiles(ctx, dir, from, to)
	if err != nil {
		m.dropRange(firstLine(err.Error()))
		return
	}
	m.rangeFiles = files
	if m.rangeFull == nil {
		m.rangeFull = map[string]bool{}
	}
	m.preloadRange(ctx, from, to)
}

// preloadRange gets every file's diff for the range in one git call, so the
// Diff opens with them all there. Without it each file asked git on its
// own (four calls a file, all at once), and showed as "Working out the
// changes…" until its answer came: a moment of closed files on a big
// commit. If the call fails, files still ask for their own as before.
func (m *reviewModel) preloadRange(ctx context.Context, from, to string) {
	text, err := gh.RangeDiff(ctx, m.sess.RepoPath, from, to)
	if err != nil {
		return
	}
	files, err := diff.Parse(text)
	if err != nil {
		return
	}
	byPath := map[string]*diff.File{}
	for _, f := range files {
		byPath[f.Path()] = f
	}
	rebased := !gh.IsAncestor(ctx, m.sess.RepoPath, from, to)
	for p := range m.rangeFiles {
		if sd := m.sinceCache[p]; sd != nil && sd.watch == from && sd.head == to && !sd.loading {
			continue // already here
		}
		m.sinceCache[p] = &sinceDiff{watch: from, head: to, file: byPath[p], rebased: rebased}
	}
}

func (m *reviewModel) dropRange(why string) {
	m.sess.Range, m.rangeFiles, m.rangePending = nil, nil, false
	m.flashErr("showing all changes: the chosen range can't be shown, " + why)
}

// setRange shows a range (nil: all changes) and goes to the Diff, on its
// first file.
func (m *reviewModel) setRange(r *session.Range) {
	m.sess.Range = r
	m.rangeFull = map[string]bool{}
	m.loadRange()
	m.search.stale = true
	m.hunkCache = map[int]hunkEntry{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.afterScopeChange() // the Diff, from its first file
	m.focus = paneStream
	m.save()
	switch {
	case m.sess.Range == nil:
		if r == nil {
			m.flash("all changes")
		}
	case m.rangePending:
		m.flash("working out the changes " + m.rangeLabel() + "…")
	default:
		m.flash(m.rangeLabel() + " · " + m.rangeCounts())
	}
}

// rangeLabel is "from e4f5a6b", "only e4f5a6b" or "since e4f5a6b" (after
// it: your last review).
func (m *reviewModel) rangeLabel() string {
	r := m.sess.Range
	switch {
	case r == nil:
		return "all changes"
	case r.Only:
		return "only " + short(r.Commit)
	case r.After:
		return "since " + short(r.Commit)
	}
	return "from " + short(r.Commit)
}

// rangeCounts is "3 files · 9 unchanged hidden".
func (m *reviewModel) rangeCounts() string {
	shown, hidden := 0, 0
	sc := m.sess.Scope()
	for _, f := range m.files {
		if !sc.Contains(f.Path()) {
			continue
		}
		if _, ok := m.rangeFiles[f.Path()]; ok {
			shown++
		} else {
			hidden++
		}
	}
	s := plural(shown, "file", "files")
	if hidden > 0 {
		s += fmt.Sprintf(" · %d hidden", hidden)
	}
	return s
}

// rangeHeadline says which commits are shown, on the right of the top
// section's All row: "commits 3–7 of 7", "commit 4 of 7" or "since your
// last review · commits 5–7 of 7". "" with no range.
// Before the commit list loads it names the commit by its sha.
func (m *reviewModel) rangeHeadline() string {
	r := m.sess.Range
	if r == nil {
		return ""
	}
	i, n := m.commitIndex(r.Commit), len(m.commits)
	var what string
	switch {
	case r.After && i >= 0 && i == n-2:
		return fmt.Sprintf("since your last review · commit %d of %d", n, n)
	case r.After && i >= 0:
		return fmt.Sprintf("since your last review · commits %d–%d of %d", i+2, n, n)
	case r.After:
		return "since your last review"
	case i < 0:
		what = m.rangeLabel()
	case r.Only || i == n-1:
		what = fmt.Sprintf("commit %d of %d", i+1, n)
	default:
		what = fmt.Sprintf("commits %d–%d of %d", i+1, n, n)
	}
	if m.rangePending {
		return what + " · working it out…"
	}
	return what
}

// rangeTitle is the chosen commit's message, for the All row ("" for
// since your last review).
func (m *reviewModel) rangeTitle() string {
	r := m.sess.Range
	if r == nil || r.After {
		return ""
	}
	title := r.Title
	if i := m.commitIndex(r.Commit); i >= 0 {
		title = m.commits[i].Subject
	}
	if title == "" {
		return ""
	}
	return fmt.Sprintf("%q", trunc(title, 50))
}

// rangeNote is the line in a file without a diff to show in the range.
func (m *reviewModel) rangeNote(fi int) string {
	k, sd := m.since(fi)
	switch k {
	case sinceSame:
		return "No changes " + m.rangeLabel() + " · " + m.keys.key(aToggleView) + " full diff"
	case sinceLoading:
		return "Working out the changes " + m.rangeLabel() + "…"
	case sinceFailed:
		return fmt.Sprintf("Can't show the changes %s: %s · showing the full diff", m.rangeLabel(), firstLine(sd.err.Error()))
	case sinceReady:
		if sd.file.Binary {
			return "Binary file changed " + m.rangeLabel() + "."
		}
	}
	return ""
}

// rangeTag labels a file's view in its header while a range is on.
func (m *reviewModel) rangeTag(fi int, compact bool) string {
	// Quiet while the file shows the chosen commits, as all of them do at
	// first: only a file showing something else says so.
	if k, _ := m.since(fi); k != sinceOff && k != sinceFailed {
		return ""
	}
	if compact {
		return "full"
	}
	return "full diff"
}

// toggleRange is t while a range is on: switch files between the range and
// the full PR diff.
func (m *reviewModel) toggleRange(idx []int) {
	if len(idx) == 0 {
		return
	}
	spot := m.headerSpot(idx)
	full := !m.rangeFull[m.files[idx[0]].Path()]
	for _, i := range idx {
		p := m.files[i].Path()
		if full {
			m.rangeFull[p] = true
		} else {
			delete(m.rangeFull, p)
		}
		if m.folded(i) {
			m.sess.Folded[p] = false
		}
	}
	m.hunkCache = map[int]hunkEntry{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.recompute() // the file's +/− in Explore follow what it shows
	m.buildExplorer()
	m.buildRows()
	m.headerStays(idx, spot)
	t := m.keys.key(aToggleView)
	if full {
		m.flash("full PR diff · " + t + " back to the changes " + m.rangeLabel())
	} else {
		m.flash("changes " + m.rangeLabel() + " · " + t + " full diff")
	}
}

// rangeBlocks explains why a line can't take a comment in the range's view,
// or "" when it can. GitHub takes comments on the PR's diff only.
func (m *reviewModel) rangeBlocks(r srow) string {
	t := m.keys.key(aToggleView)
	from, to := m.sess.Range.FromTo(m.sess.HeadSHA)
	if to != m.sess.HeadSHA {
		return "this is commit " + short(to) + "'s version: switch to the full diff (" + t + ") to comment"
	}
	left, right := m.lineAt(r)
	if right == nil && left != nil {
		return "this line is from commit " + short(from) + ": switch to the full diff (" + t + ") to comment on it"
	}
	if right != nil {
		if _, ok := m.files[r.file].LineText("RIGHT", right.NewNo); !ok {
			return "this line isn't in the PR's diff (it's back to the base branch's version)"
		}
	}
	return ""
}

// rangeHints are the hints for a file while a range is on.
func (m *reviewModel) rangeHints(fi int) string {
	label := "full diff"
	if m.rangeFull[m.files[fi].Path()] {
		label = "chosen commits"
	}
	return m.keys.hints(aToggleView, label)
}
