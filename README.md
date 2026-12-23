# peak: PR review in the terminal

A keyboard-driven tool for reviewing GitHub pull requests with an AI agent
(Claude Code or Codex) at your side. You get a file explorer, a GitHub-style
stream of every diff, an agent that always knows what you're looking at, and
your comments, all in one place.

## Install

```sh
go build -o bin/peak ./cmd/peak     # or: go install ./cmd/peak
```

Needs `gh` (logged in), `git`, and `claude` and/or `codex` on your PATH.

## Start a review

Run it **from inside the repo you're reviewing**:

```sh
cd ~/code/acme-api
peak                                        # session picker
peak https://github.com/acme/api/pull/501 -r ~/notes/review.md
peak 501 -a codex                            # PR number in this repo, use Codex
```

- The explorer and diffs open right away. The agent conversation starts in
  the background with an **opening review**: an overview of the PR, plus your
  **review.md** findings. The summary page (`1`) shows it.
- Sessions live in `<repo>/.peak/sessions/`. That folder is added to
  `.git/info/exclude`, so it never shows up in `git status`.
- peak never checks out branches or changes your working tree. PR commits are
  fetched into `refs/peak/*` so files can be read with `git show`.
- Close it any time: every change is saved immediately, and reopening restores
  everything, including the scope you were in.

## Screen

```
 acme/api #501 Add SSO login                                     PR › src/auth
 All          48 files  +1,204  −310
 Filtered     31 files    +842  −198   17 hidden (Tests, Lockfiles) · F filters
 To review    22 files    +611  −140
 Reviewed      9 files    +231   −58   ██████░░░░ 29% reviewed
╭ Files ───────────╮╭ Diff · side by side ──────────────╮╭ [Chat] Comments 3      ╮
│ TO REVIEW (22)   ││ ━━ TO REVIEW (22) ━━━━━━━━━━━━━━━ ││ you @login.go:12-20    │
│ ▾ src/auth/ 0/5  ││ ▾ M src/auth/login.go  +42 −8     ││ claude ⠹ reading…      │
│   ○ M login.go   ││  12 func Login() │ 12 func Login()││ ───────────────────────│
│ REVIEWED (9)     ││ ━━ REVIEWED (9) ━━━━━━━━━━━━━━━━━ ││ › i type · a ask       │
╰──────────────────╯╰───────────────────────────────────╯╰────────────────────────╯
```

- **The four lines at the top:** *All* is every file in scope. *Filtered* is
  what's left after the noise filters. *To review* and *Reviewed* split the
  filtered files, so they always add up to *Filtered*.
- **Reviewed is a section, not a filter.** Press `r` and the file moves into
  the Reviewed section below. Its diff is still there, folded by default.
  Press `r` again to move it back. `t` hides or shows the whole section.
- **Filters are for noise:** tests, lockfiles, generated code, snapshots,
  docs, styles and vendored code, plus your own globs. Open them with `F`.

## Keys

`?` shows every key, and the bottom line always shows the keys for the panel
you're in. The main ones:

**Moving around**

| Key | Action |
| --- | --- |
| `tab` / `shift+tab` | next / previous panel (wraps around) |
| `h` / `l` | panel left / right (stops at the edges) · in the explorer: collapse / open |
| `esc` | back: cancel a selection → un-maximize → leave the chat/comments panel → widen the focus |
| `1` · `2` | summary page · file stream |
| `c` · `A` · `E` · `z` | comments · chat (press again in it to hide) · explorer · maximize |
| `o` | open the PR in the browser |
| mouse | wheel scrolls the panel under it · click focuses · click a tab title to switch tabs |

**In the diff**

| Key | Action |
| --- | --- |
| `j` / `k`, `]` / `[`, `n` / `N` | line, file, hunk |
| `r` · `x` · `u` | reviewed · needs attention · clear (works on a file or a folder in the explorer) |
| `f` | focus a folder/file (`esc` widens back) |
| `d` · `space` · `e` | unified / side by side · fold a file · expand context around a hunk |
| `F` · `H` | choose noise filters · filters on / off |
| `y` · `Y` | copy path · copy `path:line` |
| `v` then `m` or `a` | select lines, then comment on them or ask about them |
| `m` · `a` | write a comment here · ask with an @ref (`1` explain, `2` summarize, `3` find problems, or type) |
| `R` | refresh when new commits were pushed |

**In the chat** (`A`)

| Key | Action |
| --- | --- |
| `j` / `k` · `J` / `K` | previous / next message · scroll |
| `i` or `enter` | type a message (`enter` on a message with an @ref shows it in the diff) |
| `C` · `Y` | turn the selected answer into comments · copy it |
| mouse drag | select text; releasing copies it |
| `r` · `X` | retry a failed / stopped message · cancel the last request (works anywhere) |

**In the comments** (`c`)

| Key | Action |
| --- | --- |
| `j` / `k` · `enter` | previous / next comment · show it in the diff (you stay in the list) |
| `y` · `n` | approve (or accept a rewrite) · reject a rewrite |
| `e` · `R` · `d` · `u` | edit · ask the agent to rewrite · dismiss · restore |
| `L` | move the comment to the diff cursor |
| `S` | submit approved comments as one GitHub review |

## The chat

There is **one conversation per review**: one agent session (Claude Code or
Codex), resumed for every message, so the agent remembers everything said in
the review.

1. **Opening review:** when you start the session, the first message sends the
   PR description, file list and diff, and your review.md. The agent replies
   with an overview, changes by folder, files to read first, and findings.
2. **Ask with a reference (`a`):** the question goes into the same
   conversation with a reference like `@src/auth/login.go:12-20`, plus the
   selected lines. `tab` switches between the cursor line or selection, the
   file, its folder, and the whole PR.
3. **Just chat (`i`):** type anything, with no reference.
4. **`C`** asks the agent, in the same conversation, to turn its answer into
   review comments. It uses the message selected in the chat panel, or the
   latest one. The comments land in the comments panel as suggestions.
5. **`Y`** copies the agent's message.

Messages go out one at a time. If you send while the agent is answering, yours
waits and goes next. `X` cancels your last request from anywhere: a waiting one is removed (it was never sent), the one being answered is stopped. If you quit while the agent is answering, that message is sent again the next time you open the session. Rewriting a comment (`R` in the
comments panel) also happens in this conversation.

The agent runs in the repo with your normal agent setup and permissions. In
`-p` mode Claude can't ask you for permission, so peak pre-approves what a
reviewer needs: reading and searching files, read-only `git` / `gh` commands
and common shell read commands (`ls`, `cat`, `rg`, …). It also gives Claude
access to the repo's other git worktrees (`--add-dir`). Anything else follows
your own Claude settings. To allow more (running tests, say), list rules in
`allow_tools`; for full freedom add e.g.
`claude_args = ["--permission-mode", "auto"]` to the config. If the agent's session can't be resumed (it expired, for example),
peak starts a new one and carries over the opening review and recent messages.

## Safety

Nothing is posted to GitHub until you approve comments (`y`), press `S`, and
confirm with `y`. A posted comment is never posted again. If GitHub rejects
the batch, peak posts the comments one by one, so good ones still go through
and bad locations are flagged; press `L` to move a flagged comment.

## Config

`~/.config/peak/config.toml` (or `$PEAK_CONFIG`). Everything is optional:

```toml
default_agent = "claude"        # or "codex"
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
