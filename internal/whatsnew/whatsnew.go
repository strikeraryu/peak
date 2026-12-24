// Package whatsnew holds the highlights peak shows the first time it opens
// after an update, and remembers which version you last saw them for.
package whatsnew

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/strikeraryu/peak/internal/session"
	"github.com/strikeraryu/peak/internal/version"
)

//go:embed whatsnew.md
var notes string

// Entry is one version's highlights.
type Entry struct {
	Version string
	Items   []string
}

var release = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Release reports whether v is a clean release version like v0.2.0 (not
// "dev", a dirty local build or a pre-release).
func Release(v string) bool { return release.MatchString(v) }

// Parse reads the "## vX.Y.Z" sections and their "- " items. Other
// sections (Unreleased) and text are skipped.
func Parse(text string) []Entry {
	var out []Entry
	var cur *Entry
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "## "):
			cur = nil
			if v := strings.TrimSpace(t[3:]); Release(v) {
				out = append(out, Entry{Version: v})
				cur = &out[len(out)-1]
			}
		case cur == nil:
		case strings.HasPrefix(t, "- "):
			cur.Items = append(cur.Items, strings.TrimSpace(t[2:]))
		case t != "" && len(cur.Items) > 0: // a wrapped item
			cur.Items[len(cur.Items)-1] += " " + t
		}
	}
	return out
}

func newer(a, b string) bool {
	pa, pb := release.FindStringSubmatch(a), release.FindStringSubmatch(b)
	if pa == nil || pb == nil {
		return pa != nil
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// Since returns the entries with items that are newer than last (every one
// when last is "") and not newer than current, newest first.
func Since(entries []Entry, last, current string) []Entry {
	var out []Entry
	for _, e := range entries {
		if len(e.Items) == 0 || newer(e.Version, current) || (last != "" && !newer(e.Version, last)) {
			continue
		}
		out = append(out, e)
	}
	for i := 1; i < len(out); i++ { // newest first
		for j := i; j > 0 && newer(out[j].Version, out[j-1].Version); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func statePath() string { return filepath.Join(session.Home(), "state.json") }

func readState() map[string]any {
	st := map[string]any{}
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// LastSeen is the version What's New was last shown (or skipped) for; "" if
// never, e.g. on v0.1.0, which didn't keep it.
func LastSeen() string {
	v, _ := readState()["last_seen_version"].(string)
	return v
}

// MarkSeen remembers v, so its highlights don't show again.
func MarkSeen(v string) error {
	st := readState()
	st["last_seen_version"] = v
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.MkdirAll(filepath.Dir(statePath()), 0o700); err != nil {
		return err
	}
	return os.WriteFile(statePath(), append(b, '\n'), 0o600)
}

// Pending is what to show now: the highlights since the last version seen,
// for a release build that hasn't shown them yet. With nothing to show it
// just remembers the version.
func Pending() []Entry {
	cur := version.Current()
	if !Release(cur) {
		return nil // dev builds never show it
	}
	last := LastSeen()
	if last == cur {
		return nil
	}
	es := Since(Parse(notes), last, cur)
	if len(es) == 0 {
		_ = MarkSeen(cur)
	}
	return es
}
