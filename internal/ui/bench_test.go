package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func benchModel(b *testing.B) *reviewModel {
	t := &testing.T{}
	m := testModel(t, 200, 50)
	m.sess.Filters.Presets["tests"] = false
	m.invalidate()
	return m
}

func BenchmarkViewScroll(b *testing.B) {
	m := benchModel(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.handleMouse(tea.MouseMsg{X: 100, Y: 20, Button: tea.MouseButtonWheelDown})
		if m.top >= len(m.rows)-m.streamH()-1 {
			m.top, m.cursor = 0, 0
		}
		_ = m.viewLines()
	}
}

func BenchmarkViewSplit(b *testing.B) {
	m := benchModel(b)
	m.sess.Layout = "split"
	m.buildRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.moveCursor(1)
		if m.cursor >= len(m.rows)-1 {
			m.cursor, m.top = 0, 0
		}
		_ = m.viewLines()
	}
}
