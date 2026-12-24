# Changelog

Everything that changed in each peak release. The short highlights peak shows
after an update ("What's New") live in `internal/whatsnew/whatsnew.md`.

## Unreleased

## v0.2.0 · 2026-12-24

### New

- **Comment box is a vim editor.** A new comment starts in insert mode, an
  existing one in normal mode; the bottom line shows the mode.
  - Insert: `enter` adds a new line, `esc` goes to normal mode.
  - Normal: `enter` saves, `esc` closes. `ctrl+s` saves in any mode.
  - Closing with changes asks "Close without saving?"; saving a comment
    empty offers to delete it.
  - A thin line cursor while typing, a block in normal mode.
  - Moves: `h` `j` `k` `l`, `w` `b` `e`, `0` `^` `$`, `gg` `G`, with counts.
  - Edits: `x`, `dd`, `D`, `cc`, `C`, `J`, `yy`, `p` `P`, `u`, `ctrl+r`, and
    `d` `c` `y` `>` `<` with any motion or `iw` `aw` `ip` `ap`.
  - Visual mode with `v` and `V`.
  - Yanks also go to the system clipboard. Long lines wrap at spaces.
  - Built in, checked against real nvim; it doesn't read your vim config.
- **Approve PRs from peak.** `P` (submit review) asks how to post: `c` comment,
  `a` approve or `r` request changes. With no comments, `a` approves the PR.
  If GitHub refuses an approval or a request for changes, nothing is posted.
- **PR and CI status on the review screen.** The top line shows the PR's
  state, its CI checks (passed, failing, running) and the review decision.
  Checked when the review opens, after a refresh or a submit, and every 3
  minutes.
- **PR status in the session list:** open, draft, merged or closed, plus
  approved, changes requested, or new commits.
- **Long diff lines wrap** instead of being cut off. `W` switches between
  wrapping and cutting at the edge.
- **Approve or dismiss a comment right in the diff:** with the cursor on it,
  `y` approves, `e` edits and `d` dismisses.
- **`D`** jumps to the Diff panel; pressing it again maximizes the Diff.
- **What's New** shows the highlights the first time you open peak after an
  update.
- `--summary` starts a session with the opening summary + review.

### Changed

- **The opening summary + review is now optional and off by default.** Turn
  it on with the *Opening* row in the new session form, or `--summary`. With
  it off, the chat starts empty and answers your first question right away.
- **Codex is the default agent** (it was Claude Code), and comes first in the
  new session form. `install.sh` only warns if neither is installed.
- The Ask dialog shows refs as short chips (`Line: …/file.ts:12`,
  `File: …/file.ts`, `Folder: …/src/`, `PR`) that flow left to right and stay
  inside the box.
- Retry (`r`) shows only on the selected failed or stopped chat message.
- The chat's typing cursor is blue, like the rest of the panel.

## v0.1.0 · 2026-12-23

The first release.

### New

- **Review a GitHub PR from the terminal:** the Explore panel, one stream of
  diffs (unified or side by side) and the Agent panel, run from inside the
  repo you're reviewing.
- **One agent conversation per review** (Claude Code or Codex), with `@` file
  mentions, `↑`/`↓` to recall messages and `esc esc` to stop the agent.
- **Staged comments:** write your own (`m`), or have the agent draft them.
  Then approve, edit, rewrite, dismiss and move them, and post them as one
  GitHub review with `P`. Nothing is posted without an explicit key press.
- **Explore sections:** To review, Watch (`w`), Reviewed (`r`, undo with `u`)
  and Filtered out. Files that change after a push go back to To review,
  tagged `↻ updated`.
- **Sessions are saved as you go** and reopen where you left off. peak keeps
  its own checkouts of the PR under `~/.peak/sessions/`.
- **Install and update:** `install.sh`, `peak update [--check]` (checks the
  download against the release checksums) and `peak --version`.
