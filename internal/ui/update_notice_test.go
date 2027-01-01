package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/version"
)

func TestUpdateNoticeOnSessionList(t *testing.T) {
	old := version.Version
	version.Version = "v0.2.0"
	t.Cleanup(func() { version.Version = old })
	p := &pickerModel{cfg: config.Default(), repoRoot: "/x", repoName: "acme/api", width: 140, height: 40, mode: pmList}
	p.setLatest("v0.3.0")
	view := ansi.Strip(strings.Join(p.view(), "\n"))
	if !strings.Contains(view, "✨ v0.3.0 available · run peak update") {
		t.Fatalf("want the notice:\n%s", view)
	}
	p.mode = pmForm
	if v := ansi.Strip(strings.Join(p.view(), "\n")); !strings.Contains(v, "v0.3.0 available") {
		t.Fatalf("the form (first screen with no sessions) should show it too:\n%s", v)
	}
	p.mode = pmList
	for _, tag := range []string{"v0.2.0", "v0.1.0", ""} {
		p.setLatest(tag)
		if v := ansi.Strip(strings.Join(p.view(), "\n")); strings.Contains(v, "available") {
			t.Fatalf("%q isn't newer: no notice", tag)
		}
	}
}

func TestNoUpdateCheckOnDevOrWhenOff(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	cfg := config.Default()
	version.Version = "v0.2.0"
	if !checkUpdates(cfg) {
		t.Fatal("release build: checks by default")
	}
	cfg.UpdateCheck = false
	if checkUpdates(cfg) {
		t.Fatal("update_check = false: no check")
	}
	cfg.UpdateCheck = true
	version.Version = "dev"
	if checkUpdates(cfg) && !strings.HasPrefix(version.Current(), "v") {
		t.Fatal("dev build: no check")
	}
}
