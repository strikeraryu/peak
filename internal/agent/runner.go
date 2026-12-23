// Package agent runs Claude Code or Codex in the background and builds the
// prompts that give each run the shared review context.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Request is one agent run.
type Request struct {
	Agent      string // "claude" or "codex"
	Dir        string // working directory (the repo)
	Prompt     string
	RepoAccess bool
	Model      string
	Effort     string // reasoning effort; empty = the CLI's default
	ExtraArgs  []string
	ResumeID   string   // continue this agent session instead of starting a new one
	AddDirs    []string // more directories the agent may read (e.g. other git worktrees)
	AllowTools []string // extra Claude permission rules to pre-approve, from the config
}

// Result is what a run produced.
type Result struct {
	Text      string
	SessionID string // the agent's session id, for resuming next time
}

// Event is streamed while the agent works.
type Event struct {
	Delta    string // new answer text
	Activity string // e.g. "reading src/auth/login.go"
	Reset    bool   // the answer so far should be replaced by Delta
}

// Available reports whether an agent CLI is installed.
func Available(agent string) bool {
	_, err := exec.LookPath(binary(agent))
	return err == nil
}

func binary(agent string) string {
	if agent == "codex" {
		return "codex"
	}
	return "claude"
}

// readTools pre-approves what a reviewer's agent needs to look around:
// reading files, searching, and read-only git / gh / shell commands. In -p
// mode Claude can't ask for permission, so anything not approved here or in
// the user's own settings is denied. Everything else keeps the user's normal
// permissions; pass e.g. claude_args = ["--permission-mode", "auto"] in the
// config for more.
var readTools = []string{
	"Read", "Grep", "Glob", "LS", "WebFetch", "WebSearch", "Task", "Agent", "TodoWrite",
	"Bash(git show:*)", "Bash(git log:*)", "Bash(git diff:*)", "Bash(git grep:*)",
	"Bash(git blame:*)", "Bash(git ls-files:*)", "Bash(git ls-tree:*)", "Bash(git cat-file:*)",
	"Bash(git rev-parse:*)", "Bash(git merge-base:*)", "Bash(git branch:*)", "Bash(git status:*)",
	"Bash(git worktree list:*)", "Bash(git name-rev:*)", "Bash(git describe:*)", "Bash(git shortlog:*)",
	"Bash(git -C:*)", "Bash(git --no-pager:*)", "Bash(git fetch:*)", "Bash(git remote:*)",
	"Bash(git rev-list:*)", "Bash(git show-ref:*)", "Bash(git for-each-ref:*)", "Bash(git ls-remote:*)",
	"Bash(git reflog:*)", "Bash(git tag -l:*)", "Bash(git stash list:*)", "Bash(git config --get:*)",
	"Bash(git range-diff:*)", "Bash(git whatchanged:*)", "Bash(git cherry:*)",
	"Bash(gh pr view:*)", "Bash(gh pr diff:*)", "Bash(gh pr checks:*)", "Bash(gh pr list:*)",
	"Bash(gh issue view:*)", "Bash(gh issue list:*)", "Bash(gh repo view:*)", "Bash(gh run view:*)",
	"Bash(gh run list:*)", "Bash(gh search:*)", "Bash(gh pr status:*)", "Bash(gh release view:*)",
	"Bash(cd:*)", "Bash(ls:*)", "Bash(cat:*)", "Bash(head:*)", "Bash(tail:*)", "Bash(wc:*)",
	"Bash(rg:*)", "Bash(grep:*)", "Bash(find:*)", "Bash(tree:*)", "Bash(file:*)", "Bash(pwd)",
	"Bash(sed -n:*)", "Bash(awk:*)", "Bash(sort:*)", "Bash(uniq:*)", "Bash(jq:*)", "Bash(diff:*)",
	"Bash(echo:*)", "Bash(printf:*)", "Bash(stat:*)", "Bash(du:*)", "Bash(which:*)", "Bash(basename:*)",
	"Bash(dirname:*)", "Bash(realpath:*)", "Bash(cut:*)", "Bash(tr:*)", "Bash(less:*)", "Bash(nl:*)",
	"Bash(fd:*)", "Bash(ag:*)", "Bash(xxd:*)", "Bash(od:*)", "Bash(date:*)", "Bash(env)",
	"Bash(go doc:*)", "Bash(go list:*)", "Bash(go version)", "Bash(npm ls:*)", "Bash(npm view:*)",
	"Bash(node --version)", "Bash(python3 --version)", "Bash(cargo tree:*)", "Bash(bundle list:*)",
}

// Run executes the agent, calling onEvent for streamed output.
func Run(ctx context.Context, req Request, onEvent func(Event)) (Result, error) {
	var args []string
	switch req.Agent {
	case "codex":
		if req.ResumeID != "" {
			args = []string{"exec", "resume", req.ResumeID, "--json", "--skip-git-repo-check"}
		} else {
			args = []string{"exec", "--json", "--skip-git-repo-check", "--color", "never"}
			if req.Dir != "" {
				args = append(args, "-C", req.Dir)
			}
			if !req.RepoAccess {
				args = append(args, "-s", "read-only")
			}
		}
		if req.Model != "" {
			args = append(args, "-m", req.Model)
		}
		if req.Effort != "" {
			args = append(args, "-c", "model_reasoning_effort="+req.Effort)
		}
		args = append(args, req.ExtraArgs...)
		args = append(args, "-")
	default:
		args = []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
		if req.ResumeID != "" {
			args = append(args, "--resume", req.ResumeID)
		}
		if req.RepoAccess {
			allow := append(append([]string{}, readTools...), req.AllowTools...)
			args = append(args, "--allowedTools", strings.Join(allow, ","))
			for _, d := range req.AddDirs {
				args = append(args, "--add-dir", d)
			}
		} else {
			args = append(args, "--tools", "")
		}
		if req.Model != "" {
			args = append(args, "--model", req.Model)
		}
		if req.Effort != "" {
			args = append(args, "--effort", req.Effort)
		}
		args = append(args, req.ExtraArgs...)
	}

	cmd := exec.CommandContext(ctx, binary(req.Agent), args...)
	cmd.Dir = req.Dir
	cmd.Stdin = strings.NewReader(req.Prompt)
	cmd.Env = agentEnv(os.Environ())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", binary(req.Agent), err)
	}

	var res Result
	var parseErr error
	if req.Agent == "codex" {
		res, parseErr = readCodex(stdout, onEvent)
	} else {
		res, parseErr = readClaude(stdout, onEvent)
	}
	waitErr := cmd.Wait()
	if res.SessionID == "" {
		res.SessionID = req.ResumeID
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if parseErr != nil {
		return res, parseErr
	}
	if waitErr != nil {
		msg := strings.TrimSpace(lastLines(stderr.String(), 6))
		if msg == "" {
			msg = waitErr.Error()
		}
		return res, errors.New(msg)
	}
	if strings.TrimSpace(res.Text) == "" {
		return res, errors.New("agent returned an empty answer")
	}
	return res, nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// --- Claude Code stream-json ---

type claudeLine struct {
	Type    string          `json:"type"`
	Subtype string          `json:"subtype"`
	Event   json.RawMessage `json:"event"`
	Message struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
	ParentToolUseID *string `json:"parent_tool_use_id"`
	SessionID       string  `json:"session_id"`
	Result          string  `json:"result"`
	IsError         bool    `json:"is_error"`
}

type claudeEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
	ContentBlock struct {
		Type string `json:"type"`
	} `json:"content_block"`
}

func readClaude(r io.Reader, onEvent func(Event)) (Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	var answer strings.Builder
	var result string
	var gotResult, isError bool
	newMessage := false
	sessionID := ""
	for sc.Scan() {
		var l claudeLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if l.SessionID != "" {
			sessionID = l.SessionID
		}
		if l.ParentToolUseID != nil && *l.ParentToolUseID != "" {
			continue // sub-agent chatter
		}
		switch l.Type {
		case "stream_event":
			var ev claudeEvent
			if json.Unmarshal(l.Event, &ev) != nil {
				continue
			}
			switch ev.Type {
			case "message_start":
				newMessage = true
			case "content_block_delta":
				if ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
					if newMessage && answer.Len() > 0 {
						// A new assistant turn after tool use: the earlier text
						// was thinking out loud; keep it but separate it.
						answer.WriteString("\n\n")
						onEvent(Event{Delta: "\n\n"})
					}
					newMessage = false
					answer.WriteString(ev.Delta.Text)
					onEvent(Event{Delta: ev.Delta.Text})
				}
			}
		case "assistant":
			for _, c := range l.Message.Content {
				if c.Type == "tool_use" {
					onEvent(Event{Activity: describeTool(c.Name, c.Input)})
				}
			}
		case "result":
			gotResult = true
			result = l.Result
			isError = l.IsError
		}
	}
	if err := sc.Err(); err != nil {
		return Result{Text: answer.String(), SessionID: sessionID}, err
	}
	if gotResult && isError {
		if result == "" {
			result = "agent reported an error"
		}
		return Result{Text: answer.String(), SessionID: sessionID}, errors.New(result)
	}
	if gotResult && strings.TrimSpace(result) != "" {
		// The result is the final assistant message; prefer it over the
		// concatenation of intermediate turns.
		if result != answer.String() {
			onEvent(Event{Reset: true, Delta: result})
		}
		return Result{Text: result, SessionID: sessionID}, nil
	}
	return Result{Text: answer.String(), SessionID: sessionID}, nil
}

func describeTool(name string, input json.RawMessage) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(k string) string {
		if v, ok := in[k].(string); ok {
			return v
		}
		return ""
	}
	switch name {
	case "Read":
		return "reading " + str("file_path")
	case "Grep":
		return "searching " + str("pattern")
	case "Glob":
		return "listing " + str("pattern")
	case "Bash":
		return "running " + str("command")
	}
	return "using " + name
}

// --- Codex exec --json ---

type codexLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Item     struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Command string `json:"command"`
		Message string `json:"message"`
		Phase   string `json:"phase"`
	} `json:"item"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

func readCodex(r io.Reader, onEvent func(Event)) (Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	var answer strings.Builder
	var lastMsg string
	var failure, sessionID string
	for sc.Scan() {
		var l codexLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch l.Type {
		case "thread.started":
			sessionID = l.ThreadID
		case "item.started", "item.updated":
			switch l.Item.Type {
			case "command_execution":
				onEvent(Event{Activity: "running " + l.Item.Command})
			case "reasoning":
				onEvent(Event{Activity: "thinking"})
			}
		case "item.completed":
			switch l.Item.Type {
			case "agent_message":
				if answer.Len() > 0 {
					answer.WriteString("\n\n")
					onEvent(Event{Delta: "\n\n"})
				}
				answer.WriteString(l.Item.Text)
				lastMsg = l.Item.Text
				onEvent(Event{Delta: l.Item.Text})
			case "command_execution":
				onEvent(Event{Activity: "ran " + l.Item.Command})
			}
		case "turn.failed":
			failure = l.Error.Message
		case "error":
			if l.Message != "" {
				failure = l.Message
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Result{Text: answer.String(), SessionID: sessionID}, err
	}
	if failure != "" && lastMsg == "" {
		return Result{Text: answer.String(), SessionID: sessionID}, errors.New(failure)
	}
	if lastMsg != "" && lastMsg != answer.String() {
		onEvent(Event{Reset: true, Delta: lastMsg})
	}
	return Result{Text: lastMsg, SessionID: sessionID}, nil
}

// agentEnv is peak's environment for the agent, minus what would tie it to
// something else: an editor (Claude Code would tell the agent which file is
// open there, usually the working tree's version, not the PR's) or a Claude
// Code session peak itself was started from.
func agentEnv(env []string) []string {
	drop := map[string]bool{
		"CLAUDE_CODE_SSE_PORT":   true, // editor integration
		"ENABLE_IDE_INTEGRATION": true,
		"CLAUDECODE":             true, // parent Claude Code session
		"CLAUDE_CODE_ENTRYPOINT": true,
		"CLAUDE_CODE_SESSION_ID": true,
		"CLAUDE_PID":             true,
	}
	prefixes := []string{"CLAUDE_CODE_MESSAGING_", "CLAUDE_CODE_CHILD_", "CLAUDE_CODE_SESSION_"}
	out := make([]string, 0, len(env)+2)
next:
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if drop[k] || k == "CLAUDE_CODE_AUTO_CONNECT_IDE" || k == "NO_COLOR" {
			continue
		}
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				continue next
			}
		}
		out = append(out, kv)
	}
	return append(out, "NO_COLOR=1", "CLAUDE_CODE_AUTO_CONNECT_IDE=false")
}
