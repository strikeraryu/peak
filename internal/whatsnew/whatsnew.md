# What's New

Short highlights peak shows the first time it opens after an update: a few
lines per version, only what you'd notice. The full list is in CHANGELOG.md.
A version with nothing here shows nothing. "Unreleased" is never shown;
rename it to the version when releasing.

## v0.3.0

- AI Assist reads the PR in the background: a summary, a note on every file, an initial review, and a suggested review order (Summary page `3`, Explore's Review order tab `2`)
- New Commits page (`2`): see only what changed from a commit on, in one commit, or since your last review
- Comments from GitHub: replies, other reviewers' comments, and resolved or outdated threads in Staged Comments
- Watch shows only what changed since you watched a file: `t` full diff, `W` re-watch
- `/` search: find lines in the Diff, filter files in Explore
- Quick asks in the Assist box (`a`): How it works?, Is it needed?, What it breaks?, or your own
- Page keys changed: `1` Diff, `2` Commits, `3` Summary

## v0.2.0

- The comment box is a vim editor: `esc` for normal mode, `enter` saves there
- Approve or request changes from peak: `P` submit review
- PR and CI status on the review screen's top line
- On a comment in the diff: `y` approve, `e` edit, `d` dismiss
- The opening summary + review is now optional (off by default)

## v0.1.0

- Review GitHub PRs from the terminal with Claude Code or Codex beside you
- Stage comments, approve them, and post them as one review with `P`
- Track files with To review, Watch and Reviewed
