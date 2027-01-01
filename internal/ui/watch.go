package ui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// Watch keeps a watch point per file: the PR's head commit when you watched
// it. In the Watch section a file's diff is what changed since then ("since
// watched"); t switches it to the full PR diff and back.

// sinceDiff is one file's diff between two commits: its watch point and
// the PR's head, or the range chosen on the Commits page.
type sinceDiff struct {
	watch, head string     // from, to
	file        *diff.File // nil: nothing changed between the two
	rebased     bool       // the watch point isn't an ancestor of head any more
	err         error
	loading     bool
}

type sinceMsg struct {
	path, watch, head string
	text              string
	rebased           bool
	err               error
}

// sinceKind is how a file's diff is shown.
type sinceKind int

const (
	sinceOff     sinceKind = iota // the full PR diff
	sinceSame                     // in "since watched", nothing changed
	sinceLoading                  // in "since watched", being worked out
	sinceReady                    // in "since watched", the diff is here
	sinceFailed                   // wanted "since watched" but can't: full diff
)

// watchPoint is the file's watch point ("" if it has none).
func (m *reviewModel) watchPoint(fi int) string {
	if fs, ok := m.sess.Files[m.files[fi].Path()]; ok && fs.State == session.Watch {
		return fs.WatchSHA
	}
	return ""
}

// wantsSince reports whether a file shows "since watched": a Watch file
// with a watch point that isn't switched to the full diff.
func (m *reviewModel) wantsSince(fi int) bool {
	return m.watchPoint(fi) != "" && !m.sess.FullDiff[m.files[fi].Path()]
}

// wantsLens reports whether a file shows less than the full PR diff: the
// chosen range (unless t switched the file to the full diff), else "since
// watched".
func (m *reviewModel) wantsLens(fi int) bool {
	if m.inRangeView() {
		return !m.rangeFull[m.files[fi].Path()]
	}
	return m.wantsSince(fi)
}

// lens is the two commits a file's diff is between when it isn't the full
// PR diff.
func (m *reviewModel) lens(fi int) (from, to string, ok bool) {
	if m.inRangeView() {
		if m.rangeFull[m.files[fi].Path()] {
			return "", "", false
		}
		from, to = m.sess.Range.FromTo(m.sess.HeadSHA)
		return from, to, true
	}
	if !m.wantsSince(fi) {
		return "", "", false
	}
	return m.watchPoint(fi), m.sess.HeadSHA, true
}

// since is the file's "since watched" (or chosen range) state, asking for
// its diff when it's needed and not here yet.
func (m *reviewModel) since(fi int) (sinceKind, *sinceDiff) {
	watch, head, ok := m.lens(fi)
	if !ok {
		return sinceOff, nil
	}
	p := m.files[fi].Path()
	if m.inRangeView() {
		if _, ok := m.rangeFiles[p]; !ok {
			return sinceSame, nil // not changed in the range
		}
	} else if !m.sess.Updated[p] || watch == head {
		return sinceSame, nil // unchanged since watched: no need to ask git
	}
	sd := m.sinceCache[p]
	if sd == nil || sd.watch != watch || sd.head != head {
		sd = &sinceDiff{watch: watch, head: head, loading: true}
		m.sinceCache[p] = sd
		m.sinceWanted = append(m.sinceWanted, p)
	}
	switch {
	case sd.loading:
		return sinceLoading, sd
	case sd.err != nil:
		return sinceFailed, sd
	case sd.file == nil:
		return sinceSame, sd
	}
	return sinceReady, sd
}

// sinceCmds starts git for the "since watched" diffs asked for.
func (m *reviewModel) sinceCmds() tea.Cmd {
	if len(m.sinceWanted) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	dir := m.sess.RepoPath
	for _, p := range m.sinceWanted {
		sd := m.sinceCache[p]
		if sd == nil {
			continue
		}
		p, watch, head := p, sd.watch, sd.head
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			text, rebased, err := gh.FileDiff(ctx, dir, watch, head, p)
			return sinceMsg{path: p, watch: watch, head: head, text: text, rebased: rebased, err: err}
		})
	}
	m.sinceWanted = nil
	return tea.Batch(cmds...)
}

func (m *reviewModel) onSince(msg sinceMsg) {
	sd := m.sinceCache[msg.path]
	if sd == nil || sd.watch != msg.watch || sd.head != msg.head {
		return // a newer watch point or push came in meanwhile
	}
	sd.loading, sd.err, sd.rebased = false, msg.err, msg.rebased
	if msg.err == nil {
		if files, err := diff.Parse(msg.text); err != nil {
			sd.err = err
		} else if len(files) > 0 {
			sd.file = files[0]
		}
	}
	m.hunkCache = map[int]hunkEntry{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.buildRows()
}

// sinceNote is the line shown in a "since watched" file without a diff to
// show, or "" when there's a diff.
func (m *reviewModel) sinceNote(fi int) string {
	if m.inRangeView() {
		return m.rangeNote(fi)
	}
	k, sd := m.since(fi)
	watch := short(m.watchPoint(fi))
	t := m.keys.key(aToggleView)
	switch k {
	case sinceSame:
		return fmt.Sprintf("No changes since you watched (%s) · %s full diff", watch, t)
	case sinceLoading:
		return "Working out what changed since you watched…"
	case sinceFailed:
		return fmt.Sprintf("Can't show changes since you watched (%s): %s · showing the full diff", watch, firstLine(sd.err.Error()))
	case sinceReady:
		if sd.file.Binary {
			return "Binary file changed since you watched."
		}
	}
	return ""
}

// watchTag labels a Watch file's view in its header.
func (m *reviewModel) watchTag(fi int, compact bool) string {
	if m.inRangeView() {
		return m.rangeTag(fi, compact)
	}
	watch := m.watchPoint(fi)
	if watch == "" {
		return ""
	}
	k, sd := m.since(fi)
	if k == sinceOff || k == sinceFailed {
		if compact {
			return "full"
		}
		return "full diff"
	}
	tag := "since " + short(watch)
	if !compact {
		tag = "since watched · " + short(watch)
		if k == sinceReady {
			tag += " → " + short(m.sess.HeadSHA)
		}
	}
	if sd != nil && sd.rebased {
		tag += " · rebased since"
	}
	return tag
}

// keepWatchPoints protects every watch point from git's cleanup.
func (m *reviewModel) keepWatchPoints() tea.Cmd {
	dir, n := m.sess.RepoPath, m.sess.Number
	shas := map[string]bool{}
	for _, fs := range m.sess.Files {
		if fs.State == session.Watch && fs.WatchSHA != "" {
			shas[fs.WatchSHA] = true
		}
	}
	if dir == "" || len(shas) == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for sha := range shas {
			_ = gh.KeepCommit(ctx, dir, n, sha) // best effort
		}
		return nil
	}
}

// adoptWatchPoints gives files watched before peak kept watch points one
// when it's safe: the file hasn't changed since, so the current head is
// where it was.
func (m *reviewModel) adoptWatchPoints() {
	if m.sess.HeadSHA == "" {
		return
	}
	for _, f := range m.files {
		if fs, ok := m.sess.Files[f.Path()]; ok && fs.State == session.Watch && fs.WatchSHA == "" && fs.PatchHash == f.Hash() {
			fs.WatchSHA = m.sess.HeadSHA
		}
	}
}

// toggleView is t: switch a Watch file between "since watched" and the
// full PR diff.
func (m *reviewModel) toggleView(idx []int) {
	if m.inRangeView() {
		m.toggleRange(idx)
		return
	}
	var watched []int
	for _, i := range idx {
		if m.sess.State(m.files[i].Path()) == session.Watch {
			watched = append(watched, i)
		}
	}
	if len(watched) == 0 {
		m.flash(m.keys.key(aToggleView) + " switches a Watch file between the changes since you watched and the full diff")
		return
	}
	var ok []int
	for _, i := range watched {
		if m.watchPoint(i) != "" {
			ok = append(ok, i)
		}
	}
	if len(ok) == 0 {
		m.flash("watched before peak kept watch points: only the full diff · " + m.keys.key(aRewatch) + " re-watches from now")
		return
	}
	if m.sess.FullDiff == nil {
		m.sess.FullDiff = map[string]bool{}
	}
	spot := m.headerSpot(ok)
	full := !m.sess.FullDiff[m.files[ok[0]].Path()]
	for _, i := range ok {
		p := m.files[i].Path()
		if full {
			m.sess.FullDiff[p] = true
		} else {
			delete(m.sess.FullDiff, p)
		}
		if m.folded(i) {
			m.sess.Folded[p] = false
		}
	}
	m.hunkCache = map[int]hunkEntry{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.buildRows()
	m.headerStays(ok, spot)
	m.save()
	if full {
		m.flash("full PR diff · " + m.keys.key(aToggleView) + " back to the changes since you watched")
	} else {
		m.flash("changes since you watched · " + m.keys.key(aToggleView) + " full diff")
	}
}

// rewatch is W: the watch point moves to the latest commit (files not in
// Watch are watched). The ↻ updated tag goes.
func (m *reviewModel) rewatch(idx []int) {
	if len(idx) == 0 {
		return
	}
	fresh := true // already watched from the latest commit, nothing to move
	for _, i := range idx {
		fs := m.sess.Files[m.files[i].Path()]
		if fs == nil || fs.State != session.Watch || fs.WatchSHA != m.sess.HeadSHA || m.sess.Updated[m.files[i].Path()] {
			fresh = false
		}
	}
	if fresh {
		m.flash("already watching from the latest commit (" + short(m.sess.HeadSHA) + ")")
		return
	}
	m.pushUndo(idx)
	spot := m.headerSpot(idx)
	for _, i := range idx {
		f := m.files[i]
		p := f.Path()
		if m.sectionOf(i) == secWatch {
			m.sess.Folded[p] = m.folded(i) // stays open (or folded) as you see it
		}
		delete(m.sess.FullDiff, p) // re-watched: show what's new from here
		m.sess.SetState(p, session.Watch, f.Hash())
		m.sess.Files[p].WatchSHA = m.sess.HeadSHA
	}
	m.keepWanted = true
	m.hunkCache = map[int]hunkEntry{}
	m.pairCache = map[[2]int][]diff.Pair{}
	m.recompute()
	m.buildExplorer()
	m.buildRows()
	m.headerStays(idx, spot)
	m.save()
	m.flash(fmt.Sprintf("%s watched from now (%s)", plural(len(idx), "file", "files"), short(m.sess.HeadSHA)))
}

// sinceBlocks explains why a line can't take a comment in "since watched",
// or "" when it can.
func (m *reviewModel) sinceBlocks(r srow) string {
	if r.file < 0 {
		return ""
	}
	if k, _ := m.since(r.file); k != sinceReady {
		return ""
	}
	if m.inRangeView() {
		return m.rangeBlocks(r)
	}
	t := m.keys.key(aToggleView)
	left, right := m.lineAt(r)
	if right == nil && left != nil {
		return "this line is from when you watched: switch to the full diff (" + t + ") to comment on it"
	}
	if right != nil {
		if _, ok := m.files[r.file].LineText("RIGHT", right.NewNo); !ok {
			return "this line isn't in the PR's diff any more (it's back to the base branch's version)"
		}
	}
	return ""
}

// watchedSide reports whether side's line numbers are the watched version's
// (the left side in "since watched"), which a @ref can't point at.
func (m *reviewModel) watchedSide(fi int, side string) bool {
	if side != "LEFT" || fi < 0 {
		return false
	}
	k, _ := m.since(fi)
	return k == sinceReady
}

// watchHints are the hints for a Watch file under the Diff cursor: how to
// switch its view and re-watch it. "" for other files.
func (m *reviewModel) watchHints() string {
	fi := m.cursorFile()
	if fi < 0 || m.sess.State(m.files[fi].Path()) != session.Watch {
		return ""
	}
	km := m.keys
	var pairs []any
	if m.watchPoint(fi) != "" {
		if m.wantsSince(fi) {
			pairs = append(pairs, aToggleView, "full diff")
		} else {
			pairs = append(pairs, aToggleView, "since watched")
		}
	}
	pairs = append(pairs, aRewatch, "re-watch from now")
	if len(pairs) == 0 {
		return ""
	}
	return km.hints(pairs...)
}

// exploreWatchHints are the Watch keys for a Watch file under the Explore
// cursor ("" otherwise).
func (m *reviewModel) exploreWatchHints() string {
	if m.expCursor >= len(m.erows) {
		return ""
	}
	r := m.erows[m.expCursor]
	if r.kind != eFile || m.sess.State(m.files[r.node.file].Path()) != session.Watch {
		return ""
	}
	pairs := []any{aRewatch, "re-watch from now"}
	if m.watchPoint(r.node.file) != "" {
		label := "full diff"
		if !m.wantsSince(r.node.file) {
			label = "since watched"
		}
		pairs = append([]any{aToggleView, label}, pairs...)
	}
	return m.keys.hints(pairs...)
}

// headerSpot is where the first of these files' header is on screen, for
// headerStays: its row from the top, 0 when it's above the screen (pinned
// there) or not on screen at all.
func (m *reviewModel) headerSpot(idx []int) int {
	first := -1
	for _, i := range idx {
		if r := m.rowOfFile(i); r >= 0 && (first < 0 || r < first) {
			first = r
		}
	}
	if off := first - m.top; first >= 0 && off > 0 && off < m.streamH() {
		return off
	}
	return 0
}

// headerStays is where the Diff goes when a file's lines change as a whole
// (t, W): its header stays where you saw it (spot, from headerSpot) and the
// cursor goes onto it; only the lines under it change. With several files
// (a folder in Explore), the first one in the Diff.
func (m *reviewModel) headerStays(idx []int, spot int) {
	first := -1
	for _, i := range idx {
		if r := m.rowOfFile(i); r >= 0 && (first < 0 || r < first) {
			first = r
		}
	}
	if first < 0 {
		return
	}
	m.cursor, m.top = first, first-spot
	m.keepInView()
	if m.focus != paneExplorer {
		m.syncExplorer()
	}
}
