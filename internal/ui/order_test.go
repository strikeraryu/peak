package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// In Explore, 1 and 2 switch its tabs: files by folder, or by the steps of
// the review order. The Diff follows the same order.
func TestExploreReviewOrder(t *testing.T) {
	m := summaryModel(t)
	m.view, m.focus = viewStream, paneExplorer
	order := m.as.data.PR.Order

	key(m, "2")
	if !m.expOrder || m.view != viewStream || m.focus != paneExplorer {
		t.Fatalf("2 in Explore switches its tab only: order %v view %v focus %v", m.expOrder, m.view, m.focus)
	}
	var steps []string
	for _, r := range m.erows {
		if r.kind == eDir {
			steps = append(steps, r.node.name)
		}
	}
	if strings.Join(steps, ",") != "1  "+order[0].Title+",2  "+order[1].Title {
		t.Fatalf("steps as folders: %v", steps)
	}
	var want, got []string
	for _, st := range order {
		want = append(want, st.Files...)
	}
	for _, i := range m.data.sections[secToReview] {
		got = append(got, m.files[i].Path())
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("the Diff follows the review order:\n got %v\nwant %v", got, want)
	}
	if title := ansi.Strip(m.exploreTitle(true)); title != "Explore 1 │ Review order 2" {
		t.Fatalf("title: %q", title)
	}
	if !m.uiState().Order {
		t.Fatal("the tab is saved with the session")
	}

	key(m, "1")
	if m.expOrder {
		t.Fatal("1 goes back to folders")
	}
	for _, r := range m.erows {
		if r.kind == eDir && r.node.step {
			t.Fatal("folders again, no steps")
		}
	}

	// Before Assist has made an order, the tab says so and keeps folders.
	m.as.data.PR = nil
	key(m, "2")
	if m.erows[0].kind != eNote || !strings.Contains(m.erows[0].text, "once Assist has made it") {
		t.Fatalf("no order yet: %+v", m.erows[0])
	}
}
