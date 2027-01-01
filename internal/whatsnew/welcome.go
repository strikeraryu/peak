package whatsnew

import (
	_ "embed"
	"os"
	"strings"

	"github.com/strikeraryu/peak/internal/session"
	"github.com/strikeraryu/peak/internal/version"
)

//go:embed welcome.md
var welcome string

// Line is one line of the welcome box: a row (Label: Text) or, with no
// label, a paragraph. An empty line is a gap.
type Line struct {
	Label, Text string
}

// Welcome returns the welcome box's lines.
func Welcome() []Line { return ParseWelcome(welcome) }

// ParseWelcome reads welcome.md, skipping its <!-- comment -->.
func ParseWelcome(s string) []Line {
	if i := strings.Index(s, "<!--"); i >= 0 {
		if j := strings.Index(s[i:], "-->"); j >= 0 {
			s = s[:i] + s[i+j+3:]
		}
	}
	var out []Line
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		l = strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(l, "- "); ok {
			if label, text, ok := strings.Cut(rest, ": "); ok {
				out = append(out, Line{Label: label, Text: text})
				continue
			}
			l = rest
		}
		out = append(out, Line{Text: l})
	}
	return out
}

// NewUser reports whether this is someone's first time with peak: a
// release build that has never shown What's New, with no saved sessions
// (v0.1.0 kept no state but did keep sessions, so its users aren't new).
func NewUser() bool {
	if !Release(version.Current()) || LastSeen() != "" {
		return false
	}
	entries, err := os.ReadDir(session.Root())
	if err != nil {
		return true
	}
	for _, e := range entries {
		if e.IsDir() {
			return false
		}
	}
	return true
}
