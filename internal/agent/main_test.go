package agent

import (
	"os"
	"testing"
)

// Keep sessions made by tests out of the real ~/.peak.
func TestMain(m *testing.M) {
	home, _ := os.MkdirTemp("", "peak-home-")
	os.Setenv("PEAK_HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
