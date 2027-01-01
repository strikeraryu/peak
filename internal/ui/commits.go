package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/session"
)

// The Commits page lists the PR's commits, oldest first. enter shows the
// changes from one on (it and everything after) in the Diff, s only that
// commit's, "Since your last review" what came after the commit you last
// reviewed, and "All changes" the whole PR again.

type commitsMsg struct {
	head string
	list []gh.Commit
	err  error
}

// loadCommits reads the PR's commits from the local repo.
func (m *reviewModel) loadCommits() tea.Cmd {
	dir, base, head := m.sess.RepoPath, m.sess.BaseSHA, m.sess.HeadSHA
	if dir == "" || head == "" || m.commitsHead == head && m.commits != nil {
		return nil
	}
	m.commitsLoading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		list, err := gh.Commits(ctx, dir, base, head)
		return commitsMsg{head: head, list: list, err: err}
	}
}

func (m *reviewModel) onCommits(msg commitsMsg) {
	if msg.head != m.sess.HeadSHA {
		return // a newer push came in meanwhile
	}
	m.commitsLoading = false
	m.commitsErr = msg.err
	if msg.err != nil && !m.objectsOK {
		m.commitsErr = nil // the commits are still being fetched: tried again then
	}
	if msg.err == nil {
		m.commits, m.commitsHead = msg.list, msg.head
	}
	m.commitSel = clamp(m.commitSel, 0, len(m.commitRows())-1)
}

type lastReviewMsg struct {
	r   gh.LastReview
	err error
}

// loadLastReview asks GitHub which commit you last reviewed the PR at.
func (m *reviewModel) loadLastReview() tea.Cmd {
	repo, n := m.sess.Repo, m.sess.Number
	if repo == "" || n == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r, err := gh.MyLastReview(ctx, repo, n)
		return lastReviewMsg{r: r, err: err}
	}
}

// The page's rows: All changes, Since your last review (when you've
// reviewed), then the commits.
const (
	crAll = iota
	crLastReview
	crCommit
)

type commitRow struct {
	kind int
	c    *gh.Commit
}

func (m *reviewModel) commitRows() []commitRow {
	rows := []commitRow{{kind: crAll}}
	if m.lastReview.Commit != "" {
		rows = append(rows, commitRow{kind: crLastReview})
	}
	for i := range m.commits {
		rows = append(rows, commitRow{kind: crCommit, c: &m.commits[i]})
	}
	return rows
}

func (m *reviewModel) selRow() commitRow {
	rows := m.commitRows()
	return rows[clamp(m.commitSel, 0, len(rows)-1)]
}

// selCommit is the commit under the cursor (nil on the other rows).
func (m *reviewModel) selCommit() *gh.Commit { return m.selRow().c }

// commitIndex is a commit's place in the list (-1 if it isn't there).
func (m *reviewModel) commitIndex(sha string) int {
	for i, c := range m.commits {
		if c.SHA == sha {
			return i
		}
	}
	return -1
}

// isNewCommit: pushed since you last had the session open.
func (m *reviewModel) isNewCommit(i int) bool {
	seen := m.commitIndex(m.prevSeen)
	return m.prevSeen != "" && seen >= 0 && i > seen
}

// previewFrom is the first commit that enter on the cursor's row would
// show, so the list can dim the ones before it: all of them for All changes,
// those after your last review, or the commit itself and the ones after.
func (m *reviewModel) previewFrom() int {
	switch r := m.selRow(); r.kind {
	case crLastReview:
		if i := m.commitIndex(m.lastReview.Commit); i >= 0 {
			return i + 1
		}
	case crCommit:
		return m.commitIndex(r.c.SHA)
	}
	return 0
}

// commitsLines builds the page and returns the line of each selectable row.
func (m *reviewModel) commitsLines(w int) ([]string, []int) {
	var lines []string
	var idx []int
	add := func(l ...string) { lines = append(lines, l...) }
	row := func(i int, text string) {
		cur := i == m.commitSel && m.focus == paneStream
		prefix := "  "
		if cur {
			prefix = sAccent.Render("▌ ")
		}
		line := prefix + text
		if cur {
			line = lipglossBg(fit(line, w), cCursorBg)
		}
		idx = append(idx, len(lines))
		add(line)
	}
	add("")
	switch {
	case m.commits == nil && m.commitsErr != nil:
		add("  "+sErr.Render("Can't list the commits: "+firstLine(m.commitsErr.Error())), "  "+sDim.Render(m.keys.key(aRefresh)+" tries again"))
		return lines, nil
	case m.commits == nil && m.sess.RepoPath == "":
		add("  " + sDim.Render("The commit list needs the PR's repo on this machine: start peak inside it."))
		return lines, nil
	case m.commits == nil:
		add("  " + sDim.Render("Reading the PR's commits…"))
		return lines, nil
	}

	sel := 0
	rowAt := func() int { sel++; return sel - 1 }
	all := sFg.Render("All changes")
	if m.sess.Range == nil {
		all += sGreen.Render("  ● showing")
	}
	row(rowAt(), fit(all, max(w-30, 20))+sDim.Render(fmt.Sprintf("%3d files ", len(m.files)))+sGreen.Render(fmt.Sprintf("%7s", "+"+num(totalAdd(m))))+" "+sRed.Render(fmt.Sprintf("%7s", "−"+num(totalDel(m)))))
	if lr := m.lastReview; lr.Commit != "" {
		text := sFg.Render("Since your last review") + sDim.Render(" ("+lr.At.Local().Format("Jan 2")+" · "+short(lr.Commit)+")")
		switch i := m.commitIndex(lr.Commit); {
		case lr.Commit == m.sess.HeadSHA:
			text += sDim.Render(" · no new commits")
		case i < 0:
			text += sDim.Render(" · rebased since: its commit isn't in the PR any more")
		default:
			n := len(m.commits)
			nums := fmt.Sprintf("%d–%d of %d", i+2, n, n)
			if i == n-2 {
				nums = fmt.Sprintf("%d of %d", n, n)
			}
			text += sDim.Render(fmt.Sprintf(" · %s (%s)", plural(n-1-i, "new commit", "new commits"), nums))
		}
		if r := m.sess.Range; r != nil && r.After && r.Commit == lr.Commit {
			text += sGreen.Render("  ● showing")
		}
		row(rowAt(), text)
	}
	add("")

	numW := len(fmt.Sprint(len(m.commits)))
	first := m.previewFrom()
	for i, c := range m.commits {
		title := c.Subject
		style := sFg
		in := i >= first // what enter on the cursor's row would show
		size := sGreen.Render(fmt.Sprintf("%6s", "+"+num(c.Add))) + " " + sRed.Render(fmt.Sprintf("%6s", "−"+num(c.Del)))
		if c.Merge() {
			style = sDim
			size = sDim.Render(fmt.Sprintf("%13s", "merge"))
		}
		shaStyle := sAccent
		if !in {
			style, shaStyle = sFaint, sFaint
			size = sFaint.Render(ansi.Strip(size))
		}
		mark := "  "
		switch {
		case m.sess.Range != nil && !m.sess.Range.After && m.sess.Range.Commit == c.SHA:
			mark = sGreen.Render("● ") // what the Diff shows now
		case c.SHA == m.lastReview.Commit:
			mark = sGreen.Render("✓ ") // you last reviewed here
		case m.isNewCommit(i):
			mark = sYellow.Render("◆ ") // new since you were last here
		}
		left := sDim.Render(fmt.Sprintf("%*d  ", numW, i+1)) + shaStyle.Render(short(c.SHA)) + "  " + mark
		right := "  " + sDim.Render(fmt.Sprintf("%-11s", ago(c.When))) + size
		tw := max(w-width(left)-width(right)-2, 10)
		row(rowAt(), left+style.Render(fit(trunc(title, tw), tw))+right)
	}
	// The marks used above, explained.
	var legend []string
	if r := m.sess.Range; r != nil && !r.After && m.commitIndex(r.Commit) >= 0 {
		legend = append(legend, sGreen.Render("●")+sDim.Render(" showing in the Diff"))
	}
	if m.commitIndex(m.lastReview.Commit) >= 0 {
		legend = append(legend, sGreen.Render("✓")+sDim.Render(" your last review"))
	}
	if n := m.commitIndex(m.prevSeen); m.prevSeen != "" && n >= 0 && n < len(m.commits)-1 {
		legend = append(legend, sYellow.Render("◆")+sDim.Render(" new since you were last here"))
	}
	if len(legend) > 0 {
		add("", "  "+strings.Join(legend, sDim.Render(" · ")))
	}
	add("", "  "+sDim.Render(strings.Repeat("─", max(w-4, 10))))

	// The commit under the cursor.
	c := m.selCommit()
	if m.selRow().kind == crLastReview {
		add("  "+sDim.Render("Everything pushed after the commit your last review was on ("+short(m.lastReview.Commit)+")."),
			"  "+sDim.Render("enter shows it in the Diff."))
		return lines, idx
	}
	if c == nil {
		add("  "+sDim.Render("The whole PR: every commit, base "+short(m.sess.BaseSHA)+" → head "+short(m.sess.HeadSHA)+"."),
			"  "+sDim.Render("enter on a commit shows it and everything after it · "+m.keys.key(aOnlyCommit)+" only that commit"))
		return lines, idx
	}
	add("  " + sAccent.Render(short(c.SHA)) + sDim.Render(" · "+c.Author+" · "+ago(c.When)))
	add("  " + sBold.Render(c.Subject))
	if c.Body != "" {
		for _, l := range strings.Split(c.Body, "\n") {
			for _, wl := range wrapText(l, max(w-6, 10)) {
				add("    " + sFg.Render(wl))
			}
		}
	}
	add("")
	if c.Merge() {
		add("  " + sDim.Render("A merge commit: "+m.keys.key(aOnlyCommit)+" shows what it brought in from its first parent."))
	} else if len(c.Files) > 0 {
		add("  " + sSection.Render(fmt.Sprintf("FILES · %d", len(c.Files))))
		pw := 0
		for _, f := range c.Files {
			pw = max(pw, width(f.Path))
		}
		pw = min(pw, max(w-24, 10))
		for _, f := range c.Files {
			st := map[string]string{"A": sGreen.Render("A"), "D": sRed.Render("D")}[f.Status]
			if st == "" {
				st = sAccent.Render(f.Status)
			}
			size := sGreen.Render(fmt.Sprintf("%6s", "+"+num(f.Add))) + " " + sRed.Render(fmt.Sprintf("%6s", "−"+num(f.Del)))
			if f.Binary {
				size = sDim.Render(fmt.Sprintf("%13s", "binary"))
			}
			add("    " + st + "  " + sFg.Render(fit(truncLeft(f.Path, pw), pw)) + "  " + size)
		}
	}
	return lines, idx
}

func (m *reviewModel) renderCommits(w, h int) []string {
	lines, idx := m.commitsLines(w)
	m.commitTop = clamp(m.commitTop, 0, max(len(lines)-h, 0))
	end := min(m.commitTop+h, len(lines))
	_ = idx
	return padLines(append([]string(nil), lines[m.commitTop:end]...), h)
}

// chooseCommit shows the selected row in the Diff: all changes, the
// changes since the commit, or (only) just its own.
func (m *reviewModel) chooseCommit(only bool) {
	row := m.selRow()
	switch row.kind {
	case crAll:
		if m.sess.Range != nil {
			m.setRange(nil)
		} else {
			m.view, m.focus = viewStream, paneStream
		}
		return
	case crLastReview:
		lr := m.lastReview.Commit
		switch {
		case lr == m.sess.HeadSHA:
			m.flash("no new commits since your last review")
		case m.commitIndex(lr) < 0:
			m.flashErr("your last review's commit " + short(lr) + " isn't in the PR any more (rebased or force-pushed): pick a commit instead")
		default:
			m.setRange(&session.Range{Commit: lr, After: true, Title: "your last review"})
		}
		return
	}
	c := row.c
	if len(c.Parents) == 0 {
		m.flashErr("this commit has no parent to compare with")
		return
	}
	m.setRange(&session.Range{Commit: c.SHA, Parent: c.Parents[0], Title: c.Subject, Only: only})
}

func (m *reviewModel) commitsKey(k string) (tea.Cmd, bool) {
	km := m.keys
	w := m.streamW() - 2
	lines, idx := m.commitsLines(w)
	h := m.streamH()
	maxTop := max(len(lines)-h, 0)
	// follow scrolls only when the cursor's row would leave the screen.
	follow := func() {
		m.commitTop = clamp(m.commitTop, 0, maxTop)
		if len(idx) == 0 {
			return
		}
		l := idx[clamp(m.commitSel, 0, len(idx)-1)]
		if l < m.commitTop {
			m.commitTop = l
		}
		if l >= m.commitTop+h {
			m.commitTop = l - h + 1
		}
		m.commitTop = clamp(m.commitTop, 0, maxTop)
	}
	switch {
	case km.is(k, aDown):
		m.commitSel = clamp(m.commitSel+1, 0, max(len(idx)-1, 0))
		follow()
	case km.is(k, aUp):
		m.commitSel = clamp(m.commitSel-1, 0, max(len(idx)-1, 0))
		follow()
	case km.is(k, aTop):
		m.commitSel, m.commitTop = 0, 0
	case km.is(k, aBottom):
		m.commitSel = max(len(idx)-1, 0)
		follow()
	case km.is(k, aScrollDown), km.is(k, aPageDown):
		m.commitTop = clamp(m.commitTop+h/2, 0, maxTop)
	case km.is(k, aScrollUp), km.is(k, aPageUp):
		m.commitTop = clamp(m.commitTop-h/2, 0, maxTop)
	case km.is(k, aSelect):
		if len(idx) > 0 {
			m.chooseCommit(false)
		}
	case km.is(k, aOnlyCommit):
		if m.selCommit() == nil {
			m.flash(km.key(aOnlyCommit) + " on a commit shows only its changes")
		} else {
			m.chooseCommit(true)
		}
	case km.is(k, aOpenPR):
		c := m.selCommit()
		if c == nil {
			return nil, false // o on "All changes": the PR, as everywhere
		}
		if web := m.webBase(); web != "" {
			if err := openInBrowser(m.sess.URL + "/commits/" + c.SHA); err != nil {
				m.flashErr("could not open the browser: " + err.Error())
			}
		}
	default:
		return nil, false
	}
	return nil, true
}

// commitsHints are the Commits page's hints.
func (m *reviewModel) commitsHints() string {
	km := m.keys
	if m.selCommit() == nil {
		return km.hints(aSelect, "show all changes", aStream, "diff", aSummary, "assist summary", aHelp, "help")
	}
	return km.hints(aSelect, "from this commit on", aOnlyCommit, "only this commit", aOpenPR, "open on GitHub", aStream, "diff", aHelp, "help")
}
