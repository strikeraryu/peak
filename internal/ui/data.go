package ui

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/filter"
	"github.com/strikeraryu/peak/internal/session"
)

// section ids
const (
	secToReview = iota
	secWatch
	secReviewed
	secHidden
	numSections
)

var sectionNames = []string{"TO REVIEW", "WATCH", "REVIEWED", "FILTERED OUT"}

// stat is a files/additions/deletions triple.
type stat struct{ files, add, del int }

func (s *stat) addFile(f *diff.File) {
	s.addNums(f.Additions, f.Deletions)
}

func (s *stat) addNums(add, del int) {
	s.files++
	s.add += add
	s.del += del
}

// stats are the four summary lines.
type stats struct {
	all, filtered, toReview, watch, reviewed stat
	hiddenBy                                 map[string]int
}

// treeNode is a folder or file in the explorer tree.
type treeNode struct {
	name     string // display name (compressed single-child dirs joined with /)
	path     string // full path
	isDir    bool
	step     bool // a step of the review order (Explore's Review order tab)
	file     int  // index into m.files when !isDir
	children []*treeNode
	st       stat
	done     int // reviewed files under this node (for progress)
	total    int
}

// layoutData is recomputed whenever files, states, filters or scope change.
type layoutData struct {
	sections [numSections][]int     // file indexes per section, in tree order
	trees    [numSections]*treeNode // explorer trees per section
	hidden   map[int]string         // file index -> filter reason
	stats    stats
}

func (m *reviewModel) hiddenReason(f *diff.File) string {
	if m.sess.Filters.Off {
		return ""
	}
	return filter.Reason(f.Path(), m.sess.Filters.Presets, m.sess.Filters.Globs)
}

// recompute rebuilds sections, trees and stats.
func (m *reviewModel) recompute() {
	sc := m.sess.Scope()
	var d layoutData
	d.hidden = map[int]string{}
	d.stats.hiddenBy = map[string]int{}
	var buckets [numSections][]int
	for i, f := range m.files {
		p := f.Path()
		if !sc.Contains(p) || !m.inRange(p) {
			continue
		}
		d.stats.all.addNums(m.fileNums(f))
		if r := m.hiddenReason(f); r != "" {
			d.hidden[i] = r
			d.stats.hiddenBy[r]++
			buckets[secHidden] = append(buckets[secHidden], i)
			continue
		}
		d.stats.filtered.addNums(m.fileNums(f))
		switch m.sess.State(p) {
		case session.Reviewed:
			d.stats.reviewed.addNums(m.fileNums(f))
			buckets[secReviewed] = append(buckets[secReviewed], i)
		case session.Watch:
			d.stats.watch.addNums(m.fileNums(f))
			buckets[secWatch] = append(buckets[secWatch], i)
		default:
			d.stats.toReview.addNums(m.fileNums(f))
			buckets[secToReview] = append(buckets[secToReview], i)
		}
	}
	for s := 0; s < numSections; s++ {
		t := m.buildTree(buckets[s])
		if m.orderOn() && s != secHidden {
			t = m.buildOrderTree(buckets[s])
		}
		d.trees[s] = t
		var order []int
		walkFiles(t, func(n *treeNode) { order = append(order, n.file) })
		d.sections[s] = order
	}
	m.data = d
	m.updateProgress()
}

func (m *reviewModel) updateProgress() {
	// Progress over the filtered set of the whole PR, for the session picker.
	done, total := 0, 0
	for _, f := range m.files {
		if m.hiddenReason(f) != "" {
			continue
		}
		total++
		if m.sess.State(f.Path()) == session.Reviewed {
			done++
		}
	}
	m.sess.ProgressDone, m.sess.ProgressTotal = done, total
}

func walkFiles(n *treeNode, fn func(*treeNode)) {
	if n == nil {
		return
	}
	if !n.isDir {
		fn(n)
		return
	}
	for _, c := range n.children {
		walkFiles(c, fn)
	}
}

// buildTree builds a folder tree with single-child folders compressed.
func (m *reviewModel) buildTree(idx []int) *treeNode {
	root := &treeNode{isDir: true}
	for _, i := range idx {
		f := m.files[i]
		parts := strings.Split(f.Path(), "/")
		cur := root
		for k, part := range parts {
			last := k == len(parts)-1
			var next *treeNode
			for _, c := range cur.children {
				if c.name == part && c.isDir == !last {
					next = c
					break
				}
			}
			if next == nil {
				next = &treeNode{name: part, path: strings.Join(parts[:k+1], "/"), isDir: !last, file: -1}
				if last {
					next.file = i
				}
				cur.children = append(cur.children, next)
			}
			cur = next
		}
	}
	var finish func(n *treeNode)
	finish = func(n *treeNode) {
		if !n.isDir {
			f := m.files[n.file]
			n.st.addNums(m.fileNums(f))
			n.total = 1
			if m.sess.State(f.Path()) == session.Reviewed {
				n.done = 1
			}
			return
		}
		for _, c := range n.children {
			finish(c)
			n.st.files += c.st.files
			n.st.add += c.st.add
			n.st.del += c.st.del
			n.done += c.done
			n.total += c.total
		}
		sort.SliceStable(n.children, func(a, b int) bool {
			ca, cb := n.children[a], n.children[b]
			if ca.isDir != cb.isDir {
				return ca.isDir
			}
			return ca.name < cb.name
		})
	}
	finish(root)
	// Compress folders with exactly one child folder: src/ + auth/ -> src/auth
	var compress func(n *treeNode)
	compress = func(n *treeNode) {
		for i, c := range n.children {
			for c.isDir && len(c.children) == 1 && c.children[0].isDir {
				g := c.children[0]
				g.name = c.name + "/" + g.name
				c = g
			}
			n.children[i] = c
			compress(c)
		}
	}
	compress(root)
	return root
}

// orderOn: Explore (and so the Diff) follows the review order. It needs
// Assist's review order; until there is one, files stay in folders.
func (m *reviewModel) orderOn() bool {
	return m.expOrder && m.reviewOrder() != nil
}

// reviewOrder is Assist's review order, if it has made one.
func (m *reviewModel) reviewOrder() *session.AssistPR {
	if m.as == nil || m.as.data.PR == nil || len(m.as.data.PR.Order) == 0 {
		return nil
	}
	return m.as.data.PR
}

// buildOrderTree groups files by the steps of the review order, in order,
// then Quick look, then any file the order doesn't name.
func (m *reviewModel) buildOrderTree(idx []int) *treeNode {
	pr := m.reviewOrder()
	in := map[string]int{}
	for _, i := range idx {
		in[m.files[i].Path()] = i
	}
	root := &treeNode{isDir: true, file: -1}
	placed := map[string]bool{}
	group := func(name, key string, paths []string) {
		n := &treeNode{name: name, path: key, isDir: true, step: true, file: -1}
		for _, p := range paths {
			i, ok := in[p]
			if !ok || placed[p] {
				continue
			}
			placed[p] = true
			f := m.files[i]
			leaf := &treeNode{name: path.Base(p), path: p, file: i, total: 1}
			leaf.st.addNums(m.fileNums(f))
			if m.sess.State(p) == session.Reviewed {
				leaf.done = 1
			}
			n.children = append(n.children, leaf)
			n.st.files++
			n.st.add += leaf.st.add
			n.st.del += leaf.st.del
			n.done += leaf.done
			n.total++
		}
		if len(n.children) > 0 {
			root.children = append(root.children, n)
			root.total += n.total
			root.done += n.done
		}
	}
	for i, st := range pr.Order {
		group(fmt.Sprintf("%d  %s", i+1, st.Title), fmt.Sprintf("step:%d", i+1), st.Files)
	}
	var skim []string
	for _, x := range pr.Skim {
		skim = append(skim, x.Path)
	}
	group("Quick look", "step:quick", skim)
	var rest []string
	for _, i := range idx {
		if p := m.files[i].Path(); !placed[p] {
			rest = append(rest, p)
		}
	}
	sort.Strings(rest)
	group("Other files", "step:other", rest)
	return root
}

// folders returns the top-level folder groups used by the summary page:
// each file's directory, cut to at most two levels.
func folderOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return "(root)"
	}
	parts := strings.Split(d, "/")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, "/")
}

// summaryFolders lists the folder groups of the PR in order.
func (m *reviewModel) summaryFolders() []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range m.files {
		g := folderOf(f.Path())
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	sort.Strings(out)
	return out
}

// fileIndex returns the index of a path in m.files, or -1.
func (m *reviewModel) fileIndex(p string) int {
	if i, ok := m.byPath[p]; ok {
		return i
	}
	return -1
}

// sectionOf returns which section a file is in.
func (m *reviewModel) sectionOf(i int) int {
	if _, ok := m.data.hidden[i]; ok {
		return secHidden
	}
	switch m.sess.State(m.files[i].Path()) {
	case session.Reviewed:
		return secReviewed
	case session.Watch:
		return secWatch
	}
	return secToReview
}

// sectionVisible reports whether a section is shown.
func (m *reviewModel) sectionVisible(s int) bool {
	switch s {
	case secReviewed:
		return !m.sess.HideReviewed
	case secHidden:
		return m.sess.Filters.ShowHidden
	}
	return true
}
