package gh

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestWorktreeLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "one")
	base := git(t, repo, "rev-parse", "HEAD")
	git(t, repo, "checkout", "-qb", "feature")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644)
	git(t, repo, "commit", "-qam", "two")
	head := git(t, repo, "rev-parse", "HEAD")
	git(t, repo, "checkout", "-q", "main")

	wt := filepath.Join(t.TempDir(), "sess", "head")
	if err := SyncWorktree(ctx, repo, wt, base); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(b) != "one\n" {
		t.Fatalf("first checkout: %q", b)
	}
	// Moving to a new commit throws away anything changed in the copy.
	os.WriteFile(filepath.Join(wt, "a.txt"), []byte("edited\n"), 0o644)
	os.WriteFile(filepath.Join(wt, "junk.txt"), []byte("x"), 0o644)
	if err := SyncWorktree(ctx, repo, wt, head); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(b) != "two\n" {
		t.Fatalf("after sync: %q", b)
	}
	if _, err := os.Stat(filepath.Join(wt, "junk.txt")); err == nil {
		t.Fatal("stray files should be cleaned")
	}
	// Detached: the user can still check out both branches.
	git(t, repo, "checkout", "-q", "feature")
	git(t, repo, "checkout", "-q", "main")
	// A deleted copy comes back.
	os.RemoveAll(wt)
	if err := SyncWorktree(ctx, repo, wt, head); err != nil {
		t.Fatal(err)
	}
	RemoveWorktree(ctx, repo, wt)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("copy should be deleted")
	}
	if l := git(t, repo, "worktree", "list"); strings.Contains(l, "sess") {
		t.Fatal("still registered:", l)
	}
}
