// Package diff parses unified git diffs into files, hunks and lines.
package diff

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// LineKind is the type of a diff line.
type LineKind int

const (
	Context LineKind = iota
	Add
	Del
)

// Line is a single line in a hunk.
type Line struct {
	Kind    LineKind
	Text    string
	OldNo   int // 0 when the line does not exist on the old side
	NewNo   int // 0 when the line does not exist on the new side
	NoNLEOF bool
	Extra   bool // context added by expanding a hunk; not part of the diff
}

// Hunk is one @@ section.
type Hunk struct {
	OldStart, OldCount int
	NewStart, NewCount int
	Header             string // text after the second @@
	Lines              []Line
}

// Status of a changed file.
type Status string

const (
	Added    Status = "A"
	Modified Status = "M"
	Deleted  Status = "D"
	Renamed  Status = "R"
)

// File is one changed file.
type File struct {
	OldPath   string
	NewPath   string
	Status    Status
	Binary    bool
	Hunks     []Hunk
	Additions int
	Deletions int
	Raw       string // the raw diff text for this file
}

// Path returns the path used to identify the file (new path, or old for deletions).
func (f *File) Path() string {
	if f.Status == Deleted || f.NewPath == "" {
		return f.OldPath
	}
	return f.NewPath
}

// Hash is a stable fingerprint of the file's patch, used to detect changes
// between PR revisions.
func (f *File) Hash() string {
	h := sha1.New()
	for _, hk := range f.Hunks {
		for _, l := range hk.Lines {
			fmt.Fprintf(h, "%d%s\n", l.Kind, l.Text)
		}
	}
	fmt.Fprintf(h, "%s|%s|%s", f.OldPath, f.NewPath, f.Status)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// HasLine reports whether a line on the given side ("RIGHT" or "LEFT") is part
// of the diff, which is where GitHub accepts review comments.
func (f *File) HasLine(side string, n int) bool {
	for _, hk := range f.Hunks {
		for _, l := range hk.Lines {
			if side == "LEFT" {
				if l.OldNo == n && l.Kind != Add {
					return true
				}
			} else if l.NewNo == n && l.Kind != Del {
				return true
			}
		}
	}
	return false
}

// LineText returns the text of line n on a side ("LEFT" old, else new).
func (f *File) LineText(side string, n int) (string, bool) {
	for _, hk := range f.Hunks {
		for _, l := range hk.Lines {
			if side == "LEFT" && l.OldNo == n && l.Kind != Add {
				return l.Text, true
			}
			if side != "LEFT" && l.NewNo == n && l.Kind != Del {
				return l.Text, true
			}
		}
	}
	return "", false
}

// FindLine finds the line on a side with exactly this text, closest to
// near. Used to keep comments on the same code when line numbers shift.
func (f *File) FindLine(side, text string, near int) (int, bool) {
	best, found := 0, false
	for _, hk := range f.Hunks {
		for _, l := range hk.Lines {
			n := l.NewNo
			if side == "LEFT" {
				if l.Kind == Add {
					continue
				}
				n = l.OldNo
			} else if l.Kind == Del {
				continue
			}
			if l.Text != text {
				continue
			}
			if !found || abs(n-near) < abs(best-near) {
				best, found = n, true
			}
		}
	}
	return best, found
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Parse parses the output of `git diff` / `gh pr diff`.
func Parse(text string) ([]*File, error) {
	var files []*File
	var cur *File
	var hunk *Hunk
	var raw strings.Builder
	oldNo, newNo := 0, 0

	flush := func() {
		if cur == nil {
			return
		}
		if hunk != nil {
			cur.Hunks = append(cur.Hunks, *hunk)
			hunk = nil
		}
		cur.Raw = raw.String()
		raw.Reset()
		files = append(files, cur)
		cur = nil
	}

	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			cur = &File{Status: Modified}
			a, b := splitGitPaths(strings.TrimPrefix(line, "diff --git "))
			cur.OldPath, cur.NewPath = a, b
			raw.WriteString(line + "\n")
			continue
		}
		if cur == nil {
			continue
		}
		raw.WriteString(line + "\n")

		if hunk == nil || !isHunkBody(line) {
			switch {
			case strings.HasPrefix(line, "new file mode"):
				cur.Status = Added
				continue
			case strings.HasPrefix(line, "deleted file mode"):
				cur.Status = Deleted
				continue
			case strings.HasPrefix(line, "rename from "):
				cur.OldPath = strings.TrimPrefix(line, "rename from ")
				cur.Status = Renamed
				continue
			case strings.HasPrefix(line, "rename to "):
				cur.NewPath = strings.TrimPrefix(line, "rename to ")
				cur.Status = Renamed
				continue
			case strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch"):
				cur.Binary = true
				continue
			case strings.HasPrefix(line, "--- ") && hunk == nil:
				p := strings.TrimPrefix(line, "--- ")
				if p != "/dev/null" {
					cur.OldPath = trimPrefixPath(p, "a/")
				}
				continue
			case strings.HasPrefix(line, "+++ ") && hunk == nil:
				p := strings.TrimPrefix(line, "+++ ")
				if p != "/dev/null" {
					cur.NewPath = trimPrefixPath(p, "b/")
				}
				continue
			case strings.HasPrefix(line, "@@"):
				if hunk != nil {
					cur.Hunks = append(cur.Hunks, *hunk)
				}
				h, err := parseHunkHeader(line)
				if err != nil {
					return nil, err
				}
				hunk = h
				oldNo, newNo = h.OldStart, h.NewStart
				continue
			default:
				continue
			}
		}

		// Hunk body.
		if strings.HasPrefix(line, `\`) {
			if n := len(hunk.Lines); n > 0 {
				hunk.Lines[n-1].NoNLEOF = true
			}
			continue
		}
		var l Line
		body := ""
		if len(line) > 0 {
			body = line[1:]
		}
		first := byte(' ')
		if len(line) > 0 {
			first = line[0]
		}
		switch first {
		case '+':
			l = Line{Kind: Add, Text: body, NewNo: newNo}
			newNo++
			cur.Additions++
		case '-':
			l = Line{Kind: Del, Text: body, OldNo: oldNo}
			oldNo++
			cur.Deletions++
		default:
			l = Line{Kind: Context, Text: body, OldNo: oldNo, NewNo: newNo}
			oldNo++
			newNo++
		}
		hunk.Lines = append(hunk.Lines, l)
	}
	flush()
	if err := sc.Err(); err != nil {
		return files, err
	}
	for _, f := range files {
		if f.Status == Added {
			f.OldPath = ""
		}
		if f.Status == Deleted {
			f.NewPath = ""
		}
	}
	return files, nil
}

func isHunkBody(line string) bool {
	if line == "" {
		return true // blank context line written without the leading space
	}
	switch line[0] {
	case ' ', '+', '-', '\\':
		// "--- a/x" can't appear inside a hunk body in git output except as a
		// deleted line starting with "-- ", which is still a body line.
		return true
	}
	return false
}

func trimPrefixPath(p, prefix string) string {
	p = strings.TrimSuffix(p, "\t")
	if i := strings.Index(p, "\t"); i >= 0 {
		p = p[:i]
	}
	p = unquote(p)
	return strings.TrimPrefix(p, prefix)
}

func unquote(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if s, err := strconv.Unquote(p); err == nil {
			return s
		}
	}
	return p
}

// splitGitPaths splits "a/x b/y" from a diff --git header.
func splitGitPaths(s string) (string, string) {
	if strings.HasPrefix(s, `"`) {
		// Quoted paths: "a/x" "b/y"
		if end := strings.Index(s[1:], `"`); end >= 0 {
			a := unquote(s[:end+2])
			b := unquote(strings.TrimSpace(s[end+2:]))
			return strings.TrimPrefix(a, "a/"), strings.TrimPrefix(b, "b/")
		}
	}
	// Assume both halves have the same length when the path has spaces.
	if strings.HasPrefix(s, "a/") {
		n := len(s)
		if (n-1)%2 == 0 {
			half := (n - 1) / 2
			a, b := s[:half], s[half+1:]
			if strings.HasPrefix(b, "b/") && a[2:] == b[2:] {
				return a[2:], b[2:]
			}
		}
		if i := strings.Index(s, " b/"); i >= 0 {
			return s[2:i], s[i+3:]
		}
	}
	parts := strings.SplitN(s, " ", 2)
	if len(parts) == 2 {
		return strings.TrimPrefix(parts[0], "a/"), strings.TrimPrefix(parts[1], "b/")
	}
	return s, s
}

func parseHunkHeader(line string) (*Hunk, error) {
	// @@ -a,b +c,d @@ header
	rest := strings.TrimPrefix(line, "@@ ")
	end := strings.Index(rest, " @@")
	if end < 0 {
		return nil, fmt.Errorf("bad hunk header: %q", line)
	}
	spec := rest[:end]
	h := &Hunk{Header: strings.TrimSpace(rest[end+3:])}
	parts := strings.Fields(spec)
	if len(parts) < 2 {
		return nil, fmt.Errorf("bad hunk header: %q", line)
	}
	h.OldStart, h.OldCount = parseRange(strings.TrimPrefix(parts[0], "-"))
	h.NewStart, h.NewCount = parseRange(strings.TrimPrefix(parts[1], "+"))
	return h, nil
}

func parseRange(s string) (int, int) {
	start, count := s, "1"
	if i := strings.Index(s, ","); i >= 0 {
		start, count = s[:i], s[i+1:]
	}
	a, _ := strconv.Atoi(start)
	b, _ := strconv.Atoi(count)
	return a, b
}

// Pair is a row in the side-by-side layout.
type Pair struct {
	Left  *Line
	Right *Line
}

// SideBySide aligns a hunk's lines into left/right pairs. Runs of deletions
// followed by additions are paired line by line.
func SideBySide(h *Hunk) []Pair {
	var out []Pair
	lines := h.Lines
	for i := 0; i < len(lines); {
		l := &lines[i]
		if l.Kind == Context {
			out = append(out, Pair{Left: l, Right: l})
			i++
			continue
		}
		var dels, adds []*Line
		for i < len(lines) && lines[i].Kind == Del {
			dels = append(dels, &lines[i])
			i++
		}
		for i < len(lines) && lines[i].Kind == Add {
			adds = append(adds, &lines[i])
			i++
		}
		n := len(dels)
		if len(adds) > n {
			n = len(adds)
		}
		for k := 0; k < n; k++ {
			var p Pair
			if k < len(dels) {
				p.Left = dels[k]
			}
			if k < len(adds) {
				p.Right = adds[k]
			}
			out = append(out, p)
		}
	}
	return out
}
