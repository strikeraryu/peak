package ui

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// copyToClipboard copies text using the configured command, the platform
// clipboard tool, or OSC 52 as a last resort (works over SSH and in tmux
// with set-clipboard on).
func copyToClipboard(text, custom string) error {
	var cmds [][]string
	if custom != "" {
		cmds = append(cmds, strings.Fields(custom))
	}
	cmds = append(cmds,
		[]string{"pbcopy"},
		[]string{"wl-copy"},
		[]string{"xclip", "-selection", "clipboard"},
		[]string{"xsel", "--clipboard", "--input"},
	)
	for _, c := range cmds {
		if len(c) == 0 {
			continue
		}
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	// OSC 52
	seq := fmt.Sprintf("\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	if os.Getenv("TMUX") != "" {
		seq = "\x1bPtmux;\x1b" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	_, err := os.Stderr.WriteString(seq)
	return err
}

// openInBrowser opens url with the system's opener.
func openInBrowser(url string) error {
	for _, c := range [][]string{{"open"}, {"xdg-open"}, {"wslview"}} {
		if _, err := exec.LookPath(c[0]); err == nil {
			return exec.Command(c[0], url).Start()
		}
	}
	return fmt.Errorf("no open / xdg-open found")
}
