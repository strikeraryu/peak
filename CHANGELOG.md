# Changelog

Everything that changed in each peak release. The short highlights peak shows
after an update ("What's New") live in `internal/whatsnew/whatsnew.md`.

## v0.3.0 · 2027-01-02

### New

- **AI Assist.** While you review, the agent reads the PR in the
  background and writes down what it finds. It's on for new sessions:
  untick *AI Assist* in the new session form, or set `assist = false` in
  the config, to turn it off.
  - It runs in stages: the PR's summary first, then a note on every file,
    then the review, then a summary of the
    minor findings. The top line shows where it is
    (`Assist · Notes ⠹`), then `Assist ✓ · 5m ago (abc1234)`, or what went
    wrong and `R tries again`.
  - The review starts only once every note is written, so each part of the
    PR is reviewed knowing what the rest of it does.
  - The Summary page (`3`) shows what the PR does, a suggested order to
    review it in (steps, then *Quick look* for small or docs-only files,
    then the other files) and the minor findings, with `▸ show all` to
    open them. `enter` on a step or finding opens or closes it.
  - Blockers and majors become suggested comments in the Diff and Staged
    Comments, to approve, edit or dismiss like any other.
  - The Assist box (`a`) on a file shows its note (*What it does* and *What
    the PR changed*). On a folder it shows the folder's summary, made when
    you first open it there: that folder's files get their notes first.
  - After a push, `R` redoes only the files whose diff changed. Comments
    you approved, edited or dismissed stay, and the review is told not to
    raise them again.
- **Review order in Explore.** Explore has two tabs: `1` the files, `2`
  Assist's review order (its steps, then *Quick look*, then the other
  files). While the Review order tab is on, the Diff follows that order.
- **Comments from GitHub.** peak reads the PR's review threads from GitHub
  when the session opens, on `R` and after you submit a review. It only
  reads them, and never saves them.
  - Your posted comments show their replies: the count in the comment's
    header and the latest reply under it.
  - Comments other people wrote on GitHub show in the Diff, marked
    `@name · on GitHub`. They're read-only.
  - Resolved threads, and outdated ones (the code changed since the
    comment), leave the Diff. Staged Comments lists them in their own
    sections: *Outdated · code changed, not resolved*, then *Resolved*.
  - `enter` on any of them in Staged Comments shows the whole thread, with
    every reply.
- **A Commits page (`2`).** It lists the PR's commits, oldest first, with
  each one's author, full message and files.
  - `enter` on a commit shows the changes from it on (it and everything
    after) in the Diff; `s` shows only that commit. `esc` (or *All
    changes*) goes back to the whole PR.
  - Explore and the Diff then show only the files those commits changed,
    with their `+/−`. The top section's *All* row says which commits
    (`◆ commits 3–7 of 7 · esc all changes · "Fix retry"`), and `t`
    switches a file to the full PR diff.
  - *Since your last review* shows what was pushed after your newest
    review (GitHub tells peak its commit). The list marks that commit `✓`
    and the commits pushed since you last had the session open `◆`.
    Commits are numbered (`12 new commits (8–19 of 19)`), and as you move,
    the commits `enter` would show stay bright while the rest dim.
  - It wins over Watch's "since watched" while it's on, keeps comments to
    lines GitHub takes, is saved with the session, and goes back to all
    changes if a force-push drops the commit.
- **Watch shows what changed since you watched.** Pressing `w` remembers the
  PR's commit (the file's watch point). In Watch, a file's diff is only what
  changed since then, and before anything changes it says so.
  - A push that changes a Watch file keeps it in Watch, tagged `↻ updated`
    and opened. (Before, it went back to To review with the full diff.)
  - `t` switches between "since watched" and the full PR diff. `W`
    re-watches from now; `u` undoes it.
  - Comments work on new lines; removed lines are the watched version, so
    peak points you to the full diff for those. Expanding context (`e`)
    works in the full diff.
  - The header notes a rebase or force-push since watching. Watch points
    are kept under `refs/peak/<pr>/watch/` so git's cleanup keeps them; if
    one is missing anyway, peak shows the full diff and says why.
  - Files watched with an earlier peak get a watch point when it's safe
    (unchanged since), otherwise they show the full diff until `W`.
- **`/` search.**
  - In the Diff: type a search and press `enter`. Matches are highlighted and
    the cursor jumps to the first one; the bottom line shows `3 of 17`.
    `n` / `N` go to the next and previous match while a search is on (`}` / `{`
    still jump between hunks), and `esc` ends the search. Case is ignored
    unless you type a capital letter. A match in a folded file opens it.
    An empty search repeats the last one.
  - In Explore: `/` filters the file list as you type; `↑` / `↓` move,
    `enter` opens the file, `esc` clears the filter.
- **Quick asks can be your own.** `[[quick_question]]` entries in the
  config (`name` and `prompt`) replace the three built-in ones in the
  Assist box. peak adds what you're looking at around your prompt.
- **Quick asks show their name in the chat.** The chat shows
  `⚡ Quick Ask · <what you asked about>` and the question's name, not the
  long prompt peak sent. `↑` in the chat input recalls only what you typed.
- **Ask about a comment.** With the Diff cursor on a comment, the Assist
  box (`a`) refers to that comment first, and the agent gets its text and
  the code it's on. `R` on a comment in the Diff asks the agent to rewrite
  it, as in Staged Comments.
- **Rewrites show in the Diff.** A rewrite the agent proposes shows under
  the comment in the Diff, marked `↻ PROPOSED REWRITE`: `y` accepts it, `n`
  rejects it.
- **One session, one window.** Opening a session that's already open in
  another peak window asks whether to take it over (`y`). The window that
  lost it says so, stops saving, and points you back to the list. The
  session list tags such sessions `open in another window`, and won't
  delete them. A session deleted while it's open stops saving too, instead
  of coming back.
- **The file's header stays pinned at the top of the Diff** while you scroll
  through the middle of a file, so you always know which file you're in.
- **New version notice.** Once a day, in the background, peak looks for a new
  release. When there is one, the session list shows
  `✨ v0.3.0 available · run peak update`. It never slows startup, says
  nothing offline, and local dev builds never check. Turn it off with
  `update_check = false` in the config. The last check is kept in
  `~/.peak/state.json`.
- **Meet Peeker.** A small pixel-art head in the top right corner shows
  what peak is doing. `buddy = false` in the config hides it.
- **Welcome to peak.** The first time a new user opens peak, a short box
  shows the basics (start a review, the panels, the main keys, and that
  nothing is posted until `P`) instead of What's New. Their first update
  afterwards shows only what changed since. People updating from v0.1.0
  (who have saved sessions) still get What's New.

### Changed

- **The Diff panel has three pages, shown as tabs in its title:**
  `Diff 1 │ Commits 2 │ Summary 3`. The keys changed to match: **`1` is the
  Diff (was `2`), `2` the new Commits page, `3` the Summary (was `1`).**
  The tab numbers are yellow; the panel letters (`E`xplore, `D`iff, `A`gent,
  `S`taged Comments) are now cyan, so the two kinds of key don't look alike.
- **The opening review is now Assist.** The new session form's *Opening*
  row is *AI Assist*, and `--summary` turns Assist on. The chat starts
  empty; sessions from an older peak still show their opening review on
  the Summary page.
- **New quick asks in the Assist box (`a`), the questions reviewers ask most:**
  `1` *How it works?* (what changed, where the logic lives, the flow, and
  whether it matches the PR), `2` *Is it needed?* (code that isn't
  needed, what the repo already has, your review.md's standards, removed
  checks, unclear intent) and `3` *What it breaks?* (edge cases followed
  through the code, inconsistencies, behaviour changes, tests, deploy).
  Answers start with a one-line verdict, cite `path:line`, and write
  findings as questions you could post, so `C` turns them into comments
  close to your own. They replace *explain this*, *summarize changes* and
  *find problems*.
- **`enter` no longer answers a yes/no question.** Press `y` or `n`, so a
  stray `enter` can't confirm anything.
- **A file's `✎` count has a colour.** Purple while a suggestion waits on
  you (suggested or edited); blue once they're all approved, posted or on
  GitHub. It counts comments from GitHub too, and leaves out resolved and
  outdated ones.
- **`y` copies the relative path; `Y` opens a copy menu.** `y` copies
  `src/auth/login.go` (before, it copied the path inside peak's checkout).
  `Y` lets you pick: `path:line` (or the `v` range, `path:12-20`), the path in
  peak's checkout of the PR (opens the PR's version in an editor), a link to
  the line in the PR's Files changed, a permalink at the PR's commit, the
  code itself, or the PR link. Press its number, or `j`/`k` and `enter`. In
  Explore it works on files and folders.
- **`e` shows more code the way GitHub does.** Between hunks and at the end
  of a file there's a `⋯ 29 lines hidden` row: `e` on it shows the next 20
  lines below. `e` on a hunk's `@@` row shows 20 lines above it. A gap of 20
  or fewer opens whole and the hunks join. The bottom line says what `e`
  will show (`e show 20 more ↓`, `e show 9 above ↑`). Before, `e` anywhere in
  a hunk added 10 lines on both sides.
- **The Diff doesn't jump.** When its rows change, what you were looking at
  stays where it was on screen:
  - a new layout, a resize, a refresh or a comment added above: the cursor
    stays on its line;
  - `r` / `w` moving a file away: the next file slides into its place;
  - a file leaving the Diff (a filter): the next one takes its place;
  - dismissing the comment under the cursor: the cursor stays on its line;
  - showing more code below: the screen stays still and the cursor follows
    the `⋯` row down;
  - toggling a header (`t` / `W` on a file, `space` to fold it, `enter` on a
    section): the header stays where you saw it, the cursor goes onto it,
    and only what's under it changes. So `t` back and forth flips between
    two steady screens. (Near the end of the Diff, with nothing left below
    to fill the screen, it shows the end instead of blank space.)
- **Explore's cursor goes on to the next file after `r` / `w`.** Before, it
  stayed on the same row number, so when a folder emptied (and folders
  above merged) it skipped past the next file. Now it lands on the file that
  came after the one you moved, or a collapsed folder, never an open folder
  (so another `r` doesn't mark a whole folder by surprise). At the end of a
  section it goes back to the file before. `u` puts it back.
- **Answers read better.** The agent writes them as short numbered points
  and bullets, with the file and line last. Lists wrap with a hanging
  indent, and inline code no longer leaves grey patches.
- **More keys in the comment box's insert mode.** `option+backspace` deletes
  the word before the cursor, as in macOS text fields. `ctrl+w` does too, and
  `ctrl+u` deletes what you typed on the line; both follow vim, stopping once
  where you started typing. `ctrl+a` / `ctrl+e` go to the start / end of the
  line. Normal mode is unchanged.
- **Wrapping long lines is a config setting now**, not a key: `wrap_lines`
  (on by default; `false` cuts them at the panel edge). `W` no longer
  toggles it, and a choice saved in a session by v0.2.0's `W` is dropped.
- **`t` no longer hides the Reviewed section** from anywhere: `enter` on
  the section's header does it (as before). `t` is the view toggle now.
- **SSH host aliases count as GitHub remotes.** A remote like
  `git@github.com-work:owner/repo.git` (an alias in `~/.ssh/config`, often
  used for a second GitHub account) is now recognised, so peak fills in the
  repo instead of showing "(no GitHub remote)".
- **Every pop-up's footer colours its keys** like the bottom line does.
- The progress bar's unreviewed part is dimmer, so the reviewed part
  stands out.
- The Diff's bottom line now shows `P submit review` (also on a comment and
  while searching). `P` already worked from every panel; only the hint was
  missing outside Staged Comments.

### Fixed

- Scrolling in the Summary, Commits and Staged Comments lists moves the
  cursor first and the list only at its edges. Before, `k` at the bottom
  could move the list while the cursor stayed put.
- `enter` on a step in the Summary only opens or closes it; it no longer
  opens the file.
- A stopped message shows "cancelled" once, not twice.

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
