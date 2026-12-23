package gh

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// peak keeps two checkouts per review, inside the session folder: the PR
// branch (head) and the branch it targets (base). They are git worktrees of
// the user's repo, so they share its objects and take seconds to create, and
// they are detached (on a commit, not a branch), so they never stop the user
// from checking out either branch anywhere else.

var wtLocks sync.Map // path -> *sync.Mutex

func lockPath(p string) func() {
	v, _ := wtLocks.LoadOrStore(p, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SyncWorktree makes path a detached checkout of sha, creating it if needed
// and moving it if it is on another commit. The checkout is peak's own:
// anything changed in it is thrown away when it moves.
func SyncWorktree(ctx context.Context, repo, path, sha string) error {
	defer lockPath(path)()
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		// Gone or never made: forget any stale registration, then add it.
		_, _ = run(ctx, repo, nil, "git", "worktree", "prune")
		_ = os.RemoveAll(path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		_, err := run(ctx, repo, nil, "git", "worktree", "add", "--quiet", "--detach", "--force", path, sha)
		return err
	}
	if cur, err := run(ctx, path, nil, "git", "rev-parse", "HEAD"); err == nil && strings.TrimSpace(string(cur)) == sha {
		return nil
	}
	if _, err := run(ctx, path, nil, "git", "checkout", "--quiet", "--detach", "--force", sha); err != nil {
		return err
	}
	_, err := run(ctx, path, nil, "git", "clean", "-fdq")
	return err
}

// RemoveWorktree deletes a checkout made by SyncWorktree and unregisters it
// from the repo.
func RemoveWorktree(ctx context.Context, repo, path string) {
	defer lockPath(path)()
	if repo != "" {
		_, _ = run(ctx, repo, nil, "git", "worktree", "remove", "--force", path)
	}
	_ = os.RemoveAll(path)
	if repo != "" {
		_, _ = run(ctx, repo, nil, "git", "worktree", "prune")
	}
}
