// Package gh talks to GitHub through the gh CLI and to the local repo
// through git. Nothing here ever changes the working tree.
package gh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PRRef identifies a pull request.
type PRRef struct {
	Owner  string
	Name   string
	Number int
}

// Repo returns "owner/name".
func (r PRRef) Repo() string { return r.Owner + "/" + r.Name }

func (r PRRef) String() string { return fmt.Sprintf("%s#%d", r.Repo(), r.Number) }

var (
	urlRe   = regexp.MustCompile(`github\.com[/:]([^/\s]+)/([^/\s]+?)/pull/(\d+)`)
	shortRe = regexp.MustCompile(`^([^/\s]+)/([^#\s]+)#(\d+)$`)
)

// ParseRef accepts a PR URL, "owner/repo#123", or a bare number (which uses
// defaultRepo, "owner/name").
func ParseRef(s, defaultRepo string) (PRRef, error) {
	s = strings.TrimSpace(s)
	if m := urlRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[3])
		return PRRef{m[1], strings.TrimSuffix(m[2], ".git"), n}, nil
	}
	if m := shortRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[3])
		return PRRef{m[1], m[2], n}, nil
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(s, "#")); err == nil && defaultRepo != "" {
		parts := strings.SplitN(defaultRepo, "/", 2)
		if len(parts) == 2 {
			return PRRef{parts[0], parts[1], n}, nil
		}
	}
	return PRRef{}, fmt.Errorf("not a PR link: %q (use a GitHub PR URL, owner/repo#N, or a number)", s)
}

// PR is the metadata we keep about a pull request.
type PR struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
	BaseRefOid  string `json:"baseRefOid"`
	HeadRefOid  string `json:"headRefOid"`
	Additions   int    `json:"additions"`
	Deletions   int    `json:"deletions"`
	Changed     int    `json:"changedFiles"`
	State       string `json:"state"`
	Author      struct {
		Login string `json:"login"`
	} `json:"author"`
}

func run(ctx context.Context, dir string, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1")
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), errors.New(msg)
	}
	return stdout.Bytes(), nil
}

// FetchPR loads PR metadata.
func FetchPR(ctx context.Context, ref PRRef) (*PR, error) {
	out, err := run(ctx, "", nil, "gh", "pr", "view", strconv.Itoa(ref.Number), "--repo", ref.Repo(),
		"--json", "number,title,body,url,baseRefName,headRefName,baseRefOid,headRefOid,additions,deletions,changedFiles,state,author")
	if err != nil {
		return nil, fmt.Errorf("gh pr view: %w", err)
	}
	var pr PR
	if err := json.Unmarshal(out, &pr); err != nil {
		return nil, fmt.Errorf("gh pr view: %w", err)
	}
	return &pr, nil
}

// HeadSHA returns the PR's current head commit.
func HeadSHA(ctx context.Context, ref PRRef) (string, error) {
	out, err := run(ctx, "", nil, "gh", "pr", "view", strconv.Itoa(ref.Number), "--repo", ref.Repo(), "--json", "headRefOid", "--jq", ".headRefOid")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// FetchDiff returns the PR's unified diff. It uses `gh pr diff` and falls back
// to a local `git diff base...head` when GitHub refuses (very large PRs).
func FetchDiff(ctx context.Context, ref PRRef, repoPath string, pr *PR) (string, error) {
	out, err := run(ctx, "", nil, "gh", "pr", "diff", strconv.Itoa(ref.Number), "--repo", ref.Repo(), "--color", "never")
	if err == nil {
		return string(out), nil
	}
	ghErr := err
	if repoPath == "" {
		return "", fmt.Errorf("gh pr diff: %w", ghErr)
	}
	if err := FetchObjects(ctx, repoPath, ref, pr); err != nil {
		return "", fmt.Errorf("gh pr diff: %v; git fetch: %w", ghErr, err)
	}
	out, err = run(ctx, repoPath, nil, "git", "diff", "--no-color", "--no-ext-diff", "-M", pr.BaseRefOid+"..."+pr.HeadRefOid)
	if err != nil {
		return "", fmt.Errorf("gh pr diff: %v; git diff: %w", ghErr, err)
	}
	return string(out), nil
}

// RepoRoot returns the top-level directory of the git repo containing dir.
func RepoRoot(dir string) (string, error) {
	out, err := run(context.Background(), dir, nil, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Worktrees lists the repo's other git worktrees (not dir itself), so the
// agent can be allowed to read them too.
func Worktrees(dir string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := run(ctx, dir, nil, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	self, _ := filepath.EvalSymlinks(dir)
	var dirs []string
	for _, l := range strings.Split(string(out), "\n") {
		p, ok := strings.CutPrefix(l, "worktree ")
		if !ok {
			continue
		}
		if r, _ := filepath.EvalSymlinks(p); r == self || p == dir {
			continue
		}
		dirs = append(dirs, p)
	}
	return dirs
}

// RemoteRepo guesses "owner/name" for the repo at dir from its remotes.
func RemoteRepo(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, remote := range []string{"origin", "upstream"} {
		out, err := run(ctx, dir, nil, "git", "remote", "get-url", remote)
		if err != nil {
			continue
		}
		if r := repoFromURL(strings.TrimSpace(string(out))); r != "" {
			return r
		}
	}
	out, err := run(ctx, dir, nil, "git", "remote")
	if err == nil {
		for _, remote := range strings.Fields(string(out)) {
			o, err := run(ctx, dir, nil, "git", "remote", "get-url", remote)
			if err == nil {
				if r := repoFromURL(strings.TrimSpace(string(o))); r != "" {
					return r
				}
			}
		}
	}
	return ""
}

var remoteRe = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)

func repoFromURL(u string) string {
	if m := remoteRe.FindStringSubmatch(u); m != nil {
		return m[1] + "/" + m[2]
	}
	return ""
}

// remoteFor returns the name of the remote pointing at repo, or "".
func remoteFor(ctx context.Context, dir, repo string) string {
	out, err := run(ctx, dir, nil, "git", "remote")
	if err != nil {
		return ""
	}
	for _, remote := range strings.Fields(string(out)) {
		o, err := run(ctx, dir, nil, "git", "remote", "get-url", remote)
		if err == nil && strings.EqualFold(repoFromURL(strings.TrimSpace(string(o))), repo) {
			return remote
		}
	}
	return ""
}

// HasObject reports whether the commit exists locally.
func HasObject(ctx context.Context, dir, sha string) bool {
	if sha == "" {
		return false
	}
	_, err := run(ctx, dir, nil, "git", "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

// FetchObjects makes sure the PR's base and head commits exist locally so
// files can be read with `git show`. It only updates refs under
// refs/peak/, never branches or the working tree.
func FetchObjects(ctx context.Context, dir string, ref PRRef, pr *PR) error {
	if HasObject(ctx, dir, pr.HeadRefOid) && HasObject(ctx, dir, pr.BaseRefOid) {
		return nil
	}
	remote := remoteFor(ctx, dir, ref.Repo())
	if remote == "" {
		remote = "https://github.com/" + ref.Repo() + ".git"
	}
	n := strconv.Itoa(ref.Number)
	_, err := run(ctx, dir, nil, "git", "fetch", "--quiet", "--no-tags", remote,
		"+refs/pull/"+n+"/head:refs/peak/"+n+"/head")
	if err != nil {
		return err
	}
	if !HasObject(ctx, dir, pr.BaseRefOid) {
		_, err = run(ctx, dir, nil, "git", "fetch", "--quiet", "--no-tags", remote,
			"+refs/heads/"+pr.BaseRefName+":refs/peak/"+n+"/base")
		if err != nil {
			return err
		}
	}
	return nil
}

// ShowFile returns the content of a file at a commit.
func ShowFile(ctx context.Context, dir, sha, path string) (string, error) {
	out, err := run(ctx, dir, nil, "git", "show", sha+":"+path)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GitExclude adds a pattern to the repo's local exclude file
// (.git/info/exclude) so session data never shows up in git status.
func GitExclude(dir, pattern string) error {
	out, err := run(context.Background(), dir, nil, "git", "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	p := strings.TrimSpace(string(out))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	data, _ := os.ReadFile(p)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := ""
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		prefix = "\n"
	}
	_, err = fmt.Fprintf(f, "%s# peak review sessions\n%s\n", prefix, pattern)
	return err
}

// ReviewComment is one inline comment in a review submission.
type ReviewComment struct {
	Path      string `json:"path"`
	Body      string `json:"body"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
}

type reviewRequest struct {
	CommitID string          `json:"commit_id"`
	Body     string          `json:"body,omitempty"`
	Event    string          `json:"event"`
	Comments []ReviewComment `json:"comments"`
}

// SubmitReview posts all comments as one COMMENT review and returns its URL.
func SubmitReview(ctx context.Context, ref PRRef, commit, body string, comments []ReviewComment) (string, error) {
	req := reviewRequest{CommitID: commit, Body: body, Event: "COMMENT", Comments: comments}
	data, _ := json.Marshal(req)
	out, err := run(ctx, "", data, "gh", "api", "-X", "POST",
		fmt.Sprintf("repos/%s/pulls/%d/reviews", ref.Repo(), ref.Number), "--input", "-")
	if err != nil {
		return "", err
	}
	var resp struct {
		HTMLURL string `json:"html_url"`
	}
	_ = json.Unmarshal(out, &resp)
	return resp.HTMLURL, nil
}

// PostComment posts a single inline comment and returns its URL.
func PostComment(ctx context.Context, ref PRRef, commit string, c ReviewComment) (string, error) {
	payload := map[string]any{
		"body": c.Body, "commit_id": commit, "path": c.Path, "line": c.Line, "side": c.Side,
	}
	if c.StartLine > 0 && c.StartLine < c.Line {
		payload["start_line"] = c.StartLine
		payload["start_side"] = c.StartSide
	}
	data, _ := json.Marshal(payload)
	out, err := run(ctx, "", data, "gh", "api", "-X", "POST",
		fmt.Sprintf("repos/%s/pulls/%d/comments", ref.Repo(), ref.Number), "--input", "-")
	if err != nil {
		return "", err
	}
	var resp struct {
		HTMLURL string `json:"html_url"`
	}
	_ = json.Unmarshal(out, &resp)
	return resp.HTMLURL, nil
}

// CheckDeps returns a list of missing required tools.
func CheckDeps() []string {
	var missing []string
	for _, t := range []string{"gh", "git"} {
		if _, err := exec.LookPath(t); err != nil {
			missing = append(missing, t)
		}
	}
	return missing
}
