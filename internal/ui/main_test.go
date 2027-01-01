package ui

import (
	"context"
	"os"
	"testing"

	"github.com/strikeraryu/peak/internal/gh"
)

// Keep sessions made by tests out of the real ~/.peak, and real agents out
// of the tests.
func TestMain(m *testing.M) {
	home, _ := os.MkdirTemp("", "peak-home-")
	os.Setenv("PEAK_HOME", home)
	// Never start a real agent for the Summary; its tests use a fake one.
	assistAgent = func(string) bool { return false }
	// Never read real review threads from GitHub.
	fetchThreads = func(context.Context, gh.PRRef) ([]gh.Thread, error) { return nil, nil }
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
