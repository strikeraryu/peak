package ui

import (
	"fmt"
	"testing"

	"github.com/strikeraryu/peak/internal/session"
)

// The Summary list scrolls only when the cursor reaches an edge: after G,
// k moves the cursor up without moving the list.
func TestSummaryScrollsAtEdges(t *testing.T) {
	m := summaryModel(t)
	m.width, m.height = 160, 24
	p := m.files[0].Path()
	var order []session.AssistStep
	for i := 0; i < 30; i++ {
		order = append(order, session.AssistStep{Title: fmt.Sprintf("Step %d", i), Files: []string{p}})
	}
	m.as.data.PR.Order = order
	m.sumOpen = map[string]bool{}
	for i := range order {
		m.sumOpen[sumRow{kind: sumStep, step: i}.key()] = false
	}
	m.view, m.focus = viewSummary, paneStream
	h := m.streamH()

	key(m, "G")
	top := m.summaryTop
	if top == 0 || top > 1000 {
		t.Fatalf("G scrolls to the real end: top %d", top)
	}
	key(m, "k")
	if m.summaryTop != top {
		t.Fatalf("k at the bottom moves the cursor, not the list: top %d → %d", top, m.summaryTop)
	}

	key(m, "g")
	_, _, at := m.summaryLines(m.streamW() - 2)
	for i := 1; i < len(at); i++ {
		key(m, "j")
		if at[i] < h && m.summaryTop != 0 {
			t.Fatalf("row %d (line %d) is on screen, yet the list scrolled: top %d", i, at[i], m.summaryTop)
		}
		if at[i] >= h {
			if m.summaryTop != at[i]-h+1 {
				t.Fatalf("past the edge, the list moves just enough: top %d, want %d", m.summaryTop, at[i]-h+1)
			}
			break
		}
	}
}
