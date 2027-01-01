package gh

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Commit is one of a PR's commits, read from the local repo.
type Commit struct {
	SHA     string
	Parents []string
	Author  string
	When    time.Time
	Subject string
	Body    string
	Files   []CommitFile
	Add     int
	Del     int
}

// CommitFile is a file a commit touched.
type CommitFile struct {
	Status   string // A, M, D, R, ...
	Path     string
	Add, Del int
	Binary   bool
}

// Merge reports whether the commit has more than one parent.
func (c Commit) Merge() bool { return len(c.Parents) > 1 }

// Commits lists the commits on head that aren't on base, oldest first, the
// way GitHub lists a PR's commits.
func Commits(ctx context.Context, dir, base, head string) ([]Commit, error) {
	for _, sha := range []string{base, head} {
		if !HasObject(ctx, dir, sha) {
			return nil, fmt.Errorf("can't find commit %s", short(sha))
		}
	}
	out, err := run(ctx, dir, nil, "git", "log", "--reverse", "--no-color", "--no-renames",
		"--format=%x1e%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1d", "--raw", "--numstat", base+".."+head)
	if err != nil {
		return nil, err
	}
	return parseLog(string(out)), nil
}

func parseLog(out string) []Commit {
	var list []Commit
	for _, chunk := range strings.Split(out, "\x1e") {
		head, rest, ok := strings.Cut(chunk, "\x1d")
		if !ok {
			continue
		}
		f := strings.Split(head, "\x1f")
		if len(f) < 6 {
			continue
		}
		c := Commit{SHA: f[0], Author: f[2], Subject: f[4], Body: strings.TrimSpace(f[5])}
		c.Parents = strings.Fields(f[1])
		if t, err := strconv.ParseInt(f[3], 10, 64); err == nil {
			c.When = time.Unix(t, 0)
		}
		byPath := map[string]int{}
		for _, l := range strings.Split(rest, "\n") {
			switch {
			case strings.HasPrefix(l, ":"):
				// :100644 100644 abc def M\tpath
				meta, path, ok := strings.Cut(l, "\t")
				if !ok {
					continue
				}
				m := strings.Fields(meta)
				st := ""
				if len(m) > 0 {
					st = m[len(m)-1][:1]
				}
				byPath[path] = len(c.Files)
				c.Files = append(c.Files, CommitFile{Status: st, Path: path})
			case l != "":
				p := strings.SplitN(l, "\t", 3)
				if len(p) != 3 {
					continue
				}
				i, ok := byPath[p[2]]
				if !ok {
					continue
				}
				if p[0] == "-" {
					c.Files[i].Binary = true
					continue
				}
				a, _ := strconv.Atoi(p[0])
				d, _ := strconv.Atoi(p[1])
				c.Files[i].Add, c.Files[i].Del = a, d
				c.Add += a
				c.Del += d
			}
		}
		list = append(list, c)
	}
	return list
}

// FileChange is how much a file changed between two commits.
type FileChange struct{ Add, Del int }

// ChangedFiles lists the files that differ between two commits (new paths
// for renames), with their added and deleted lines.
func ChangedFiles(ctx context.Context, dir, from, to string) (map[string]FileChange, error) {
	for _, sha := range []string{from, to} {
		if !HasObject(ctx, dir, sha) {
			return nil, fmt.Errorf("can't find commit %s", short(sha))
		}
	}
	out, err := run(ctx, dir, nil, "git", "diff", "--numstat", "-z", "-M", "--no-color", from, to)
	if err != nil {
		return nil, err
	}
	return parseNumstatZ(string(out)), nil
}

// parseNumstatZ reads `git diff --numstat -z`: "add\tdel\tpath\0", or for
// a rename "add\tdel\t\0old\0new\0". Binary files count "-" as 0.
func parseNumstatZ(out string) map[string]FileChange {
	set := map[string]FileChange{}
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		f := strings.SplitN(parts[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0])
		d, _ := strconv.Atoi(f[1])
		path := f[2]
		if path == "" && i+2 < len(parts) { // a rename: the new path is next but one
			path = parts[i+2]
			i += 2
		}
		if path != "" {
			set[path] = FileChange{a, d}
		}
	}
	return set
}

// IsAncestor reports whether a is an ancestor of b (or the same commit).
func IsAncestor(ctx context.Context, dir, a, b string) bool {
	_, err := run(ctx, dir, nil, "git", "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// LastReview is the newest review you (gh's user) submitted on a PR: the
// commit it was on and when. Zero when you haven't reviewed it.
type LastReview struct {
	Commit string
	At     time.Time
}

// MyLastReview asks GitHub for your newest submitted review on a PR.
func MyLastReview(ctx context.Context, repo string, number int) (LastReview, error) {
	me, err := run(ctx, "", nil, "gh", "api", "user", "--jq", ".login")
	if err != nil {
		return LastReview{}, fmt.Errorf("gh api user: %w", err)
	}
	login := strings.TrimSpace(string(me))
	out, err := run(ctx, "", nil, "gh", "api", "--paginate",
		fmt.Sprintf("repos/%s/pulls/%d/reviews", repo, number),
		"--jq", `.[] | select(.state != "PENDING") | [.user.login, .commit_id, .submitted_at] | @tsv`)
	if err != nil {
		return LastReview{}, fmt.Errorf("gh api reviews: %w", err)
	}
	return lastReviewBy(string(out), login), nil
}

// lastReviewBy picks login's newest review from "login\tcommit\ttime" lines.
func lastReviewBy(tsv, login string) LastReview {
	var last LastReview
	for _, l := range strings.Split(strings.TrimSpace(tsv), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 3 || !strings.EqualFold(f[0], login) || f[1] == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, f[2])
		if err != nil {
			continue
		}
		if last.Commit == "" || !at.Before(last.At) {
			last = LastReview{Commit: f[1], At: at}
		}
	}
	return last
}
