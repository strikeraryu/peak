package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/session"
)

type folderRow struct {
	path      string
	st        stat
	done, tot int
}

func (m *reviewModel) folderRows() []folderRow {
	byPath := map[string]*folderRow{}
	var order []string
	for _, g := range m.summaryFolders() {
		byPath[g] = &folderRow{path: g}
		order = append(order, g)
	}
	for _, f := range m.files {
		r := byPath[folderOf(f.Path())]
		r.st.addFile(f)
		if m.hiddenReason(f) == "" {
			r.tot++
			if m.sess.State(f.Path()) == session.Reviewed {
				r.done++
			}
		}
	}
	out := make([]folderRow, 0, len(order))
	for _, p := range order {
		out = append(out, *byPath[p])
	}
	return out
}

// summaryLines builds the whole summary page and returns the line index of
// each folder row (for selection).
func (m *reviewModel) summaryLines(w int) ([]string, []int) {
	s := m.sess
	var lines []string
	add := func(l ...string) { lines = append(lines, l...) }
	add("", "  "+sBold.Render(s.Title))
	add("  " + sDim.Render(fmt.Sprintf("%s#%d by %s · %s ← %s · %d files +%s −%s", s.Repo, s.Number, s.Author, s.BaseRef, s.HeadRef, len(m.files), num(totalAdd(m)), num(totalDel(m)))))
	add("")

	first := s.FirstReview()
	switch {
	case first == nil:
		add("  " + sDim.Render("No opening review in this session."))
	case first.Status == "queued" || first.Status == "running":
		add("  " + sAccent.Render("The agent is reading the PR and your review.md… (progress in the chat)"))
		add("  " + sDim.Render("Everything else works meanwhile. Press 2 to start reading the diffs."))
	case first.Status == "done":
		add(m.md.render(first.Answer, w-2)...)
	default:
		add("  " + sErr.Render("The opening review failed: "+firstLine(first.Error)))
		add("  " + sDim.Render("Ask again from the chat (i)."))
	}
	add("")
	// Comments.
	counts := map[string]int{}
	total := 0
	for _, c := range s.Comments {
		if c.Active() && c.Status != "posted" {
			counts[c.Severity]++
			total++
		}
	}
	add("  " + sSection.Render("COMMENTS"))
	if total == 0 {
		add("  " + sDim.Render("None yet. ") + sKey.Render(m.keys.key(aToComment)) + sDim.Render(" turns the latest answer's findings into comments."))
	} else {
		var parts []string
		for _, sev := range []string{"blocker", "major", "minor", "nit", "question"} {
			if counts[sev] > 0 {
				parts = append(parts, severityStyle(sev).Render(fmt.Sprintf("%d %s", counts[sev], sev)))
			}
		}
		line := plural(total, "open comment", "open comments")
		if len(parts) > 0 {
			line += " · " + strings.Join(parts, sDim.Render(" · "))
		}
		add("  "+sFg.Render(line), "  "+sDim.Render("press ")+sKey.Render(m.keys.key(aComments))+sDim.Render(" to go through them"))
	}
	add("")

	// Progress.
	st := m.data.stats
	add("  " + sSection.Render("PROGRESS"))
	add(fmt.Sprintf("  %s %s", bar(s.ProgressDone, s.ProgressTotal, 30), sDim.Render(fmt.Sprintf("%d of %d files reviewed (after filters)", s.ProgressDone, s.ProgressTotal))))
	if hidden := st.all.files - st.filtered.files; hidden > 0 && s.Scope().Kind == "pr" {
		add("  " + sDim.Render(fmt.Sprintf("%d files hidden by filters", hidden)))
	}
	add("")

	// Folders.
	add("  " + sSection.Render("CHANGES BY FOLDER") + sDim.Render("   j/k select · enter focus"))
	var idx []int
	rows := m.folderRows()
	nameW := 0
	for _, r := range rows {
		nameW = max(nameW, width(r.path))
	}
	nameW = min(nameW, w/3)
	for i, r := range rows {
		cur := i == m.summarySel && m.focus == paneStream
		prefix := "  "
		if cur {
			prefix = sAccent.Render("▌ ")
		}
		head := prefix + sAccent.Render(fit(truncLeft(r.path, nameW), nameW)) + "  " +
			sDim.Render(fmt.Sprintf("%3d files ", r.st.files)) + sGreen.Render(fmt.Sprintf("%7s", "+"+num(r.st.add))) + " " + sRed.Render(fmt.Sprintf("%7s", "−"+num(r.st.del))) +
			"  " + bar(r.done, r.tot, 8) + sDim.Render(fmt.Sprintf(" %d/%d", r.done, r.tot))
		idx = append(idx, len(lines))
		if cur {
			head = lipglossBg(fit(head, w), cCursorBg)
		}
		add(head)
	}
	add("")
	return lines, idx
}

func totalAdd(m *reviewModel) int {
	n := 0
	for _, f := range m.files {
		n += f.Additions
	}
	return n
}

func totalDel(m *reviewModel) int {
	n := 0
	for _, f := range m.files {
		n += f.Deletions
	}
	return n
}

func (m *reviewModel) renderSummary(w, h int) []string {
	lines, idx := m.summaryLines(w)
	if len(idx) > 0 {
		m.summarySel = clamp(m.summarySel, 0, len(idx)-1)
	}
	m.summaryTop = clamp(m.summaryTop, 0, max(len(lines)-h, 0))
	end := min(m.summaryTop+h, len(lines))
	return padLines(append([]string(nil), lines[m.summaryTop:end]...), h)
}

func (m *reviewModel) summaryKey(k string) (tea.Cmd, bool) {
	km := m.keys
	w := m.streamW() - 2
	_, idx := m.summaryLines(w)
	h := m.streamH()
	follow := func() {
		if len(idx) == 0 {
			return
		}
		l := idx[clamp(m.summarySel, 0, len(idx)-1)]
		if l < m.summaryTop {
			m.summaryTop = l - 1
		}
		if l >= m.summaryTop+h-3 {
			m.summaryTop = l - h + 4
		}
	}
	switch {
	case km.is(k, aDown):
		m.summarySel = clamp(m.summarySel+1, 0, len(idx)-1)
		follow()
	case km.is(k, aUp):
		m.summarySel = clamp(m.summarySel-1, 0, len(idx)-1)
		follow()
	case km.is(k, aScrollDown), km.is(k, aPageDown):
		m.summaryTop += h / 2
	case km.is(k, aScrollUp), km.is(k, aPageUp):
		m.summaryTop = max(m.summaryTop-h/2, 0)
	case km.is(k, aTop):
		m.summaryTop = 0
	case km.is(k, aBottom):
		m.summaryTop = 1 << 20
	case km.is(k, aSelect), km.is(k, aFocus):
		rows := m.folderRows()
		if m.summarySel < len(rows) {
			p := rows[m.summarySel].path
			if p == "(root)" {
				m.view = viewStream
				return nil, true
			}
			m.sess.Scopes = nil
			m.pushScope(session.Scope{Kind: "dir", Path: p})
		}
	default:
		return nil, false
	}
	return nil, true
}
