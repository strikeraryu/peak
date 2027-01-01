package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/session"
)

// A y / n question is answered only by y: enter never says yes.
func TestYesNoNeedsY(t *testing.T) {
	m := testModel(t, 140, 40)
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	yes := false
	c := &confirmOverlay{title: "Approve", text: "Approve this PR?", onYes: func(*reviewModel) tea.Cmd { yes = true; return nil }}
	c.update(m, enter)
	if yes {
		t.Fatal("confirm: enter said yes")
	}

	deleted := false
	e := &editOverlay{ask: askEmpty, onDelete: func(*reviewModel) { deleted = true }}
	e.update(m, enter)
	if deleted {
		t.Fatal("comment box: enter deleted the comment")
	}

	p := &pickerModel{mode: pmConfirmTakeover, pending: &sessionReadyMsg{sess: m.sess}}
	if cmd := p.key(enter); cmd != nil || p.mode == pmCreating {
		t.Fatal("open it here?: enter opened the session")
	}

	if err := m.sess.Save(); err != nil {
		t.Fatal(err)
	}
	if !session.Exists(m.sess.ID) {
		t.Fatal("the test session should be on disk")
	}
	p = &pickerModel{mode: pmConfirmDelete, sessions: []*session.Session{m.sess}}
	p.key(enter)
	if !session.Exists(m.sess.ID) {
		t.Fatal("delete session: enter deleted it")
	}
}
