# peak: PR review in the terminal

A keyboard-driven tool for reviewing GitHub pull requests with an AI agent
(Codex or Claude Code) at your side. You get a file explorer, a GitHub-style
stream of every diff, an agent that always knows what you're looking at and
reads the PR ahead of you (notes on every file, an initial review, an order
to review it in), your comments and the PR's threads on GitHub, all in one
place.

## Install

macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/strikeraryu/peak/main/install.sh | sh
```

This downloads the latest release for your machine, checks its checksum and
puts `peak` in `~/.local/bin`. Choose another folder with
`PEAK_INSTALL_DIR=/usr/local/bin`, or a version with `PEAK_VERSION=v0.1.0`.

With Go installed you can also run:

```sh
go install github.com/strikeraryu/peak/cmd/peak@latest
```

peak needs `git`, [`gh`](https://cli.github.com) (logged in with
`gh auth login`), and [`codex`](https://github.com/openai/codex) (the
default agent) and/or [`claude`](https://claude.com/claude-code) on your PATH.

### Update

```sh
peak update           # asks before replacing the binary
peak update --check   # only says whether a newer version is out
peak --version
```

`peak update` checks the download against the release's checksums and keeps
your current binary if anything fails. If you installed with `go install`,
it tells you to update the same way.

peak also looks for a new release on its own, at most once a day, in the
background. When there is one, the session list shows
`✨ v0.3.0 available · run peak update`. Offline, it says nothing; local dev
builds never check. Turn it off with `update_check = false`.

## Start a review

Run it **from inside the repo you're reviewing**:

```sh
cd ~/code/acme-api
peak                                        # session picker (shows each PR's state: open, draft, merged, closed)
peak https://github.com/acme/api/pull/501 -r ~/notes/review.md
peak 501 -a codex                            # PR number in this repo, use Codex
peak 501 --summary                           # turn on AI Assist for this session (on by default)
```

- The explorer and diffs open right away, and the chat starts empty.
- **AI Assist** (on unless you untick it in the new session form, or set
  `assist = false`): meanwhile the agent reads the PR in the background. See
  [Assist](#assist).
- peak never checks out branches or changes your working tree. PR commits are
  fetched into `refs/peak/*`, and peak keeps its own checkouts of the PR (see
  [Where things live](#where-things-live)).
- Close it any time: every change is saved immediately, and reopening restores
  everything: the scope you were in, which panels are open, the tab, where the
  focus was, the page (summary or diff) and the folders folded in Explore.

## Screen

The top line shows the PR's state (open, draft, merged, closed), its CI
checks (passed, failing, running) and the review decision, checked on GitHub
when the review opens, after a refresh or a submit, and every 3 minutes.

```
 acme/api #501  ● open · ✓ checks passed · approved  o open in browser ↗   PR › src/auth
 All          48 files  +1,204  −310
 Filtered     31 files    +842  −198   17 hidden (Tests, Lockfiles) · F filters
 To review    22 files    +611  −140
 Reviewed      9 files    +231   −58   ██████░░░░ 29% reviewed
╭ Explore ─────────╮╭ Diff 1 │ Commits 2 │ Summary 3 ───╮╭ [Agent] Staged Comments 3 ╮
│ TO REVIEW (22)   ││ ━━ TO REVIEW (22) ━━━━━━━━━━━━━━━ ││ you @login.go:12-20    │
│ ▾ src/auth/ 0/5  ││ ▾ M src/auth/login.go  +42 −8     ││ claude ⠹ reading…      │
│   ○ M login.go   ││  12 func Login() │ 12 func Login()││ ───────────────────────│
│ REVIEWED (9)     ││ ━━ REVIEWED (9) ━━━━━━━━━━━━━━━━━ ││ › i type · a ask       │
╰──────────────────╯╰───────────────────────────────────╯╰────────────────────────╯
```

- **The four lines at the top:** *All* is every file in scope. *Filtered* is
  what's left after the noise filters. *To review*, *Watch* and *Reviewed*
  split the filtered files, so they always add up to *Filtered*.
- **Reviewed is a section, not a filter.** Press `r` and the file moves into
  the Reviewed section below. Its diff is still there, folded by default.
  Press `r` again to move it back. `enter` on its header hides or shows the
  whole section.
- **Watch is for files you've checked but expect to change**, say after the
  author deals with your comments. Press `w` to move a file there (again to
  move it back). peak remembers the PR's commit at that moment: the file's
  *watch point*.
  - In Watch, a file's diff is **only what changed since you watched it**.
    Before anything changes it says "No changes since you watched".
  - When a push changes it, it stays in Watch, tagged `↻ updated`, and
    opens. The header shows `since watched · abc1234 → def5678`.
  - `t` switches between "since watched" and the full PR diff. `W`
    re-watches from now (the watch point moves to the latest commit and the
    tag goes). `r` moves it to Reviewed; `u` undoes any of these.
  - In "since watched" you can comment on new lines. Removed lines are the
    version you watched, so comment on those in the full diff.
  - If the author rebased or force-pushed, the header says `rebased since`:
    the diff can include changes from the base branch. peak keeps each
    watch point under `refs/peak/`, so git doesn't clean it up.
- **When a push changes a Reviewed file**, it goes back to To review tagged
  `↻ updated`, so you know to look again. Marking it with `r` or `w` clears
  the tag.
- **Explore has two tabs:** `1` the files, `2` Assist's review order. While
  the Review order tab is on, the Diff follows that order.
- **A file's `✎N`** is how many comments it has in the Diff: purple while a
  suggestion waits on you, blue once they're all approved, posted or on
  GitHub.
- **Filters are for noise:** tests, lockfiles, generated code, snapshots,
  docs, styles and vendored code, plus your own globs. Open them with `F`.
- **The Commits page (`2`) lists the PR's commits**, oldest first: SHA,
  title, age and size, and for the one under the cursor its author, full
  message and files. Merge commits are dimmed.
  - *Since your last review* (when you've reviewed the PR before) shows
    everything pushed after the commit your newest review was on, and how
    many commits that is. The list marks that commit `✓`, the commits pushed
    since you last had the session open `◆`, and what the Diff shows `●`.
    Commits are numbered, and as you move, the ones `enter` on that row would
    show stay bright while the rest dim.
  - `enter` on a commit shows **the changes from it on** (that commit and
    everything after it) in the Diff; `s` shows **only that commit**. `enter` on *All
    changes* (or `esc` in the Diff) goes back to the whole PR. `o` opens the
    commit on GitHub.
  - While commits are chosen, Explore and the Diff show only the files they
    changed, and the top lines' `+/−` (and Explore's) count only those
    changes. The top section's *All* row says which commits, e.g.
    `◆ commits 3–7 of 7  ·  esc all changes  ·  "Fix retry on timeout"`.
    `t` switches a file to the full PR diff and back (its header then says
    `full diff`).
  - It wins over Watch's "since watched" while it's on; watch points don't
    change. `r`, `w`, `u` work as usual.
  - Comments: in "from" (and "since your last review"), new lines that are in the PR's diff take comments;
    removed lines are the older version, so comment on those in the full
    diff. In "only" an older commit's lines aren't the PR's latest, so
    comment in the full diff (`t`).
  - The choice is saved with the session. After a push, "from" includes the
    new commits; if a rebase or force-push drops the commit, peak goes back
    to all changes and says why. The agent is told which commits you're
    looking at when you ask.

## Keys

`?` shows every key, and the bottom line always shows the keys for the panel
you're in. The main ones:

**Moving around**

| Key | Action |
| --- | --- |
| `tab` / `shift+tab` | next / previous panel (wraps around) |
| `h` / `l` | panel left / right (stops at the edges) |
| `z` · `Z` | in Explore: fold / unfold the folder · fold / unfold all folders |
| `/` in Explore | filter the file list as you type (`↑`/`↓` move, `enter` opens, `esc` clears) |
| `esc` | back: cancel a selection → un-maximize → leave Staged Comments → widen the focus → all changes (after choosing commits) |
| `1` · `2` · `3` | the Diff's pages, shown as tabs in its title: Diff · Commits · Summary (in Explore, `1` · `2`: files · review order) |
| `S` · `A` · `E` · `D` · `z` | Staged Comments (again: back to the diff) · Agent chat (again: hide) · Explore (again: hide) · Diff (again: maximize / restore) · maximize the diff or Agent panel (in Explore `z` folds) |
| `o` | open the PR in the browser |
| mouse | wheel scrolls the panel under it · click focuses · click a tab title to switch tabs |

**In the diff**

| Key | Action |
| --- | --- |
| `j` / `k`, `]` / `[`, `n` / `N` | line, file, hunk (`}` / `{` also jump between hunks) |
| `/` | search the diff: `enter` jumps to the first match, `n` / `N` next / previous match while the search is on, `esc` ends it. Case is ignored unless you type a capital |
| `r` · `w` · `u` | reviewed · watch (both toggle; on a folder in Explore, all its files) · undo the last `r`, `w` or `W` (press again for the one before) |
| `t` · `W` | on a Watch file: changes since you watched ↔ full diff (with commits chosen: those changes ↔ full diff) · re-watch from now |
| `f` | focus a folder/file (`esc` widens back) |
| `d` · `space` | unified / side by side · fold a file |
| `e` | show more code, like GitHub's expand buttons: on a `⋯ N lines hidden` row, 20 more lines below it; on a hunk's `@@` row, 20 more above it (a gap of 20 or fewer opens whole and the hunks join) |
| on a comment: `y` · `e` · `d` · `R` | approve it · edit it · dismiss it (`u` in Staged Comments restores it) · ask the agent to rewrite it |
| on a comment with a rewrite: `y` · `n` | accept · reject the rewrite |
| `X` · `F` | filters on / off · choose which filters apply |
| `y` · `Y` | copy the relative path · open the copy menu: `path:line` (or a `v` range), the path in peak's checkout, a link to the line in the PR's Files changed, a permalink at the PR's commit, the code, the PR link |
| `v` then `m` or `a` | select lines, then comment on them or ask about them |
| `m` · `a` | write a comment here · open the Assist box: the file's or folder's notes, and ask with an @ref (`1` How it works?, `2` Is it needed?, `3` What it breaks?, or type). On a comment, the ref is that comment |
| `R` | refresh when new commits were pushed |

**In the Agent chat** (`A`)

While typing (`i`), `@` suggests files: the PR's files and folders first, then the rest of the repo. `↑`/`↓` choose, `tab` or `enter` inserts the path, `esc` closes the list. Picking a folder keeps suggesting what's inside it.
`↑` / `↓` bring back messages you sent earlier in this review (going past the newest restores what you were typing).


| Key | Action |
| --- | --- |
| `j` / `k` · `J` / `K` | previous / next message · scroll |
| `i` or `enter` | type a message (`enter` on a message with an @ref shows it in the diff) |
| `C` · `Y` | turn the selected answer into comments · copy it |
| mouse drag | select text; releasing copies it |
| `r` · `esc` `esc` | retry a failed / stopped message · stop the agent while it answers (first esc asks, second stops) |
| `ctrl+x` | cancel the last request from anywhere (a waiting one is removed) |

**In Staged Comments** (`S`)

| Key | Action |
| --- | --- |
| `j` / `k` · `enter` | previous / next comment · show it in the diff (you stay in the list) |
| `J` / `K` | scroll the comment and its GitHub thread |
| `y` · `n` | approve (or accept a rewrite) · reject a rewrite |
| `e` · `R` · `d` · `u` | edit · ask the agent to rewrite · dismiss · restore |
| `L` | move the comment to the diff cursor |
| `P` | submit review: your approved comments as one GitHub review, posted as `c` comment, `a` approve or `r` request changes (with no comments, `a` approves the PR) |

Staged Comments is in sections: Suggested, Edited, Approved, Posted, then
comments other people wrote on GitHub (read-only), then **Outdated** (the
code changed since, not resolved) and **Resolved** threads, which are left
out of the Diff, then Dismissed. peak reads the threads from GitHub when the
session opens, on `R` and after a submit; a posted comment shows its replies.

The comment box (`m` or `e`) is a small built-in vim editor (it doesn't read your vim config). A new comment starts in insert mode, an existing one in normal mode; the bottom line shows the mode.

- **Insert:** type; `enter` adds a new line; `esc` goes to normal mode.
  `option+backspace` or `ctrl+w` deletes the word before the cursor, `ctrl+u`
  what you typed on the line, and `ctrl+a` / `ctrl+e` go to the start / end of
  the line.
- **Normal:** `enter` saves, `esc` closes. `ctrl+s` saves in any mode.
- Closing after you wrote or changed something asks "Close without saving?" (`y` close, `n` don't close). Saving an existing comment empty asks "Delete it?" (`y` dismisses it, so `u` in Staged Comments brings it back).
- Typing shows a thin line cursor; normal mode a block.

| Normal mode | |
|---|---|
| `h` `j` `k` `l` · `w` `b` `e` · `0` `^` `$` · `gg` `G` | move (counts work: `3w`, `5j`) |
| `x` · `dd` · `D` · `cc` · `C` · `J` | delete a character / line / to the end · change line / to the end · join lines |
| `d` `c` `y` `>` `<` + a motion, `iw` `aw` `ip` `ap` | delete, change, copy, indent over it (`dw`, `ciw`, `y$`, `>j`) |
| `yy` · `p` `P` | copy a line · paste after / before (copies also go to the system clipboard) |
| `u` · `ctrl+r` | undo · redo |
| `i` `a` `I` `A` `o` `O` | start typing |
| `v` · `V` | select characters / lines; then `d` `y` `c` `>` `<` `p`, `o` to the other end |

For new lines in the chat, peak asks the terminal to report `shift+enter` as its own key, the way Claude Code does (xterm modifyOtherKeys; works in Ghostty, and through tmux with `extended-keys on`).

## Assist

With AI Assist on, the agent reads the PR in the background while you
review. It works in stages, and the top line shows which
(`Assist · Notes ⠹`, then `Assist ✓ · 5m ago (abc1234)`):

1. **Summary:** what the PR does, and an order to review it in.
2. **Notes:** a note on every file (*What it does*, *What the PR changed*).
   `a` on a file shows its note; `a` on a folder makes the folder's
   summary, once its files' notes are in (they go first in the queue).
3. **Review:** once every note is in, each part of the PR is reviewed,
   knowing what the rest does, against your review.md and the repo's own
   docs. Blockers and majors become suggested comments in Staged Comments;
   nothing is posted until you approve them and press `P`.
4. **Minor findings:** a short list on the Summary page.

The Summary page (`3`) shows the summary, the review order (steps, then
*Quick look* for small or docs-only files, then the rest) and the minor
findings. Explore's Review order tab (`2`) walks the files in that order.

After a push, `R` redoes only the files whose diff changed. Comments you
approved, edited or dismissed stay, and the review is told not to raise
them again; suggestions you didn't touch are replaced.

## The chat

There is **one conversation per review**: one agent session (Codex or Claude
Code), resumed for every message, so the agent remembers everything said in
the review.

1. **Ask with a reference (`a`):** the question goes into the same
   conversation with a reference like `@src/auth/login.go:12-20`, plus the
   selected lines. `tab` switches between the cursor line or selection, the
   file, its folder, and the whole PR. A quick ask (`1` `2` `3`) shows in
   the chat as `⚡ Quick Ask` with its name, not the whole prompt.
2. **Just chat (`i`):** type anything, with no reference.
3. **`C`** asks the agent, in the same conversation, to turn its answer into
   review comments. It uses the message selected in the chat panel, or the
   latest one. The comments land in Staged Comments as suggestions.
4. **`Y`** copies the agent's message.

Messages go out one at a time. If you send while the agent is answering, yours
waits and goes next. In the Agent chat, `esc` while the agent is answering asks, and a second `esc` stops it. `ctrl+x` cancels your last request from anywhere: a waiting one is removed (it was never sent), the one being answered is stopped. If you quit while the agent is answering, that message is sent again the next time you open the session. Rewriting a comment (`R` on it, in the
Diff or Staged Comments) also happens in this conversation.

The agent runs in peak's checkout of the PR branch, so every tool it has
(Read, Grep, search) sees exactly the PR's code, and it can read the base
branch's checkout next to it to compare. It uses your normal agent setup and
permissions. In
`-p` mode Claude can't ask you for permission, so peak pre-approves what a
reviewer needs: reading and searching files, read-only `git` / `gh` commands
and common shell read commands (`ls`, `cat`, `rg`, …). It also gives Claude
access to the base checkout (`--add-dir`). Anything else follows
your own Claude settings. To allow more (running tests, say), list rules in
`allow_tools`; for full freedom add e.g.
`claude_args = ["--permission-mode", "auto"]` to the config. If the agent's session can't be resumed (it expired, for example),
peak starts a new one and carries over recent messages.

## When the PR changes

peak checks for new commits every 3 minutes and when you open a session. A
banner appears; nothing moves until you press `R`. Then:

- files you marked reviewed that changed go back to To review; new files
  appear in To review; removed files disappear;
- unposted comments follow their code to its new line; if that code is gone
  they're flagged so you can move them (`L`);
- the new commits are downloaded and peak's checkouts move to them;
- the agent gets the new diffs of the changed files with your next message
  (the chat shows "PR updated: … go with your next message").

## Safety

Nothing is posted to GitHub until you approve comments (`y`), press `P`, and
choose `c` comment, `a` approve or `r` request changes. Reading comments
back from GitHub only reads. A yes/no question takes only `y` or `n`, never
`enter`. A posted comment is
never posted again. If GitHub rejects a comment review, peak posts the
comments one by one, so good ones still go through and bad locations are
flagged; press `L` to move a flagged comment. If GitHub rejects an approval or
a request for changes (for example on your own PR), nothing is posted and
your comments stay approved, to try again.

## Where things live

Everything is in `~/.peak` (or `$PEAK_HOME`):

```
~/.peak/
  config.toml                     # default config location
  sessions/<owner>-<repo>-pr-<N>/
    session.json  pr.diff         # chat, comments, reviewed files, …
    head/                         # checkout of the PR branch (agent runs here)
    base/                         # checkout of the branch it targets
```

- `head/` and `base/` are git worktrees of your repo: they share its history,
  so they take seconds to create and little space. They're **detached** (on a
  commit, not a branch), so you can still check out `main` or the PR branch
  anywhere else.
- They follow GitHub: when peak opens the session, refreshes it (`R`), or
  sends a message to the agent, it fetches the PR's commits and moves both
  checkouts to them. They're peak's own copies: anything changed in them is
  thrown away when they move.
- `Y` → "path in the PR checkout" copies the file's path inside `head/`
  (`base/` for removed lines), so your editor opens the PR's version.
- Deleting a session (`d` in the session list) deletes its checkouts too. If a
  checkout goes missing, peak makes it again.
- A session is open in one peak window at a time. Opening it in another asks
  to take it over (`y`); the first window then stops saving and says so. The
  session list tags it `open in another window` and won't delete it.

## Config

The first of these that exists: `$PEAK_CONFIG`, `~/.config/peak/config.toml`
(handy for a dotfiles repo), then `~/.peak/config.toml`. Everything is optional:

```toml
default_agent = "codex"         # or "claude"
repo_access = true
layout = "auto"                 # auto | split | unified
agent_panel_width = 34          # percent of the terminal
explorer_width = 34
fold_reviewed = true
scroll_lines = 2                # lines per mouse-wheel tick
theme = "monokai"               # any chroma style
default_presets = ["tests", "lockfiles", "generated", "snapshots", "vendored"]
claude_model = "claude-opus-5-5"   # "default" = whatever your Claude Code uses
claude_effort = "default"          # low · medium · high · xhigh · max
codex_model = "gpt-6.2-sol"        # "default" = whatever your Codex uses
codex_effort = "medium"            # Codex model_reasoning_effort
claude_args = []
allow_tools = []                # more things Claude may do without asking, e.g. ["Bash(npm test:*)", "Bash(go test:*)"]
codex_args = []
update_check = true             # look for a new peak release once a day
wrap_lines = true               # wrap long diff lines; false cuts them at the panel edge
assist = true                   # AI Assist for new sessions; false: never
buddy = true                    # Peeker, the small head in the top right; false hides it

[[quick_question]]              # replaces the built-in quick asks (1, 2, 3 in the Assist box)
name = "Is it tested?"
prompt = "Which tests cover this change, and what isn't tested?"

[repos."acme/api"]              # filled in automatically when you start a session
path = "/Users/me/code/acme-api"
review_md = "/Users/me/notes/review.md"
filter_globs = ["db/migrations/**"]   # saved from the filter panel with `s`

[keys]                          # remap any action shown in `?`
reviewed = ["r", "space"]
next_file = ["]", "ctrl+n"]
```

## Development

```sh
go build -o bin/peak ./cmd/peak
go test ./...
go test -tags live -run TestLive ./internal/agent/   # checks resume with the real agent CLIs
```

| Package | Purpose |
| --- | --- |
| `internal/diff` | unified diff parser and side-by-side pairing |
| `internal/gh` | `gh` and `git` calls (PR, diff, fetch, posting reviews) |
| `internal/session` | session model and storage |
| `internal/agent` | runs Claude/Codex and builds the prompts |
| `internal/filter` | noise filter presets and globs |
| `internal/ui` | Bubble Tea screens |
| `internal/update` | `peak update`: finds, checks and installs the latest release; the once-a-day check for the session list |
| `internal/version` | the version stamped in at build time |
| `internal/whatsnew` | the What's New highlights shown after an update, and the Welcome box for a new user (`welcome.md`) |
| `internal/state` | what peak remembers between runs (`~/.peak/state.json`): last What's New seen, last release check |

### Releasing

1. In `CHANGELOG.md`, rename `## Unreleased` to the version, e.g.
   `## v0.2.0 · 2026-12-30`. This is the full list, and it becomes the GitHub
   release notes (the release fails if the version has no section).
2. In `internal/whatsnew/whatsnew.md`, rename `## Unreleased` to the same
   version: 3 to 5 short highlights, shown the first time peak opens after
   the update. Leave a version out (or empty) to show nothing for it.
3. If the main keys changed, update `internal/whatsnew/welcome.md` (what a
   new user sees first). The tests fail if it names a key that's no longer
   the default.
4. Commit, then push a tag; GitHub Actions builds the release (see
   `.goreleaser.yaml`):

```sh
git tag v0.2.0 && git push origin v0.2.0
```

It builds peak for macOS and Linux (Intel and ARM), with `checksums.txt`.
`install.sh` and `peak update` read those files, so keep the archive names
in step if you change them.
