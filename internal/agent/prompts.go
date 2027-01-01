package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// Input is everything a prompt can draw from.
type Input struct {
	S      *session.Session
	Files  []*diff.File // every file in the PR
	Budget int          // max diff characters
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…"
}

// FileList renders "path (+a -d) [status]" lines.
func FileList(files []*diff.File) string {
	var b strings.Builder
	for _, f := range files {
		name := f.Path()
		if f.Status == diff.Renamed {
			name = f.OldPath + " -> " + f.NewPath
		}
		fmt.Fprintf(&b, "- %s (+%d -%d) [%s]\n", name, f.Additions, f.Deletions, f.Status)
	}
	return b.String()
}

// Diffs renders the raw diffs of files within budget. Files beyond the
// budget are listed with a note. When perFile > 0 each file is capped.
func Diffs(files []*diff.File, budget, perFile int) string {
	var b strings.Builder
	var omitted []*diff.File
	for _, f := range files {
		raw := f.Raw
		if f.Binary {
			raw = fmt.Sprintf("diff --git a/%s b/%s\n(binary file)\n", f.OldPath, f.NewPath)
		}
		if perFile > 0 && len(raw) > perFile {
			raw = raw[:perFile] + "\n... (diff truncated; read the rest with git show)\n"
		}
		if budget > 0 && b.Len()+len(raw) > budget {
			omitted = append(omitted, f)
			continue
		}
		b.WriteString(raw)
	}
	if len(omitted) > 0 {
		b.WriteString("\n(Diffs for these files were left out to save space; read them with git show if needed:)\n")
		b.WriteString(FileList(omitted))
	}
	return b.String()
}

// PRUpdate tells the agent the PR changed since it last looked: the new
// head and the new diffs of the files that changed.
func (in Input) PRUpdate(knownHead string, paths []string) string {
	s := in.S
	var b strings.Builder
	fmt.Fprintf(&b, "<pr_update>\nNew commits were pushed since you last looked. Head is now %s (was %s); base %s. "+
		"Your checkouts (PR branch in your working directory, base in %s) have been moved to these commits, so re-read files instead of relying on what you saw before. What you said earlier about these files may be out of date.\n",
		short(s.HeadSHA), short(knownHead), short(s.BaseSHA), s.BaseDir())
	var changed []*diff.File
	var gone []string
	for _, p := range paths {
		if f := in.fileByPath(p); f != nil {
			changed = append(changed, f)
		} else {
			gone = append(gone, p)
		}
	}
	if len(gone) > 0 {
		b.WriteString("No longer in the PR: " + strings.Join(gone, ", ") + "\n")
	}
	if len(changed) > 0 {
		b.WriteString("Changed or added files, with their new diffs:\n" + Diffs(changed, in.Budget/2, in.Budget/8))
	}
	b.WriteString("</pr_update>\n\n")
	return b.String()
}

// Opening builds the first message of the review conversation: the PR, the
// reviewer's review.md, and the request for an overview plus findings.
func (in Input) Opening() string {
	s := in.S
	var b strings.Builder
	fmt.Fprintf(&b, "You are helping me review GitHub pull request %s#%d: %q by %s.\n", s.Repo, s.Number, s.Title, s.Author)
	fmt.Fprintf(&b, "Base: %s (%s). Head: %s (%s).\n", s.BaseRef, short(s.BaseSHA), s.HeadRef, short(s.HeadSHA))
	if s.RepoAccess {
		fmt.Fprintf(&b, "Your working directory is a checkout of the PR branch at %s, so the files there are exactly the PR's code: read and search them freely. "+
			"The branch it targets (%s, %s) is checked out at %s, for comparing with how things were before. "+
			"Both are copies kept just for this review and kept in sync with GitHub; don't edit them unless I ask. "+
			"git show <sha>:<path> works too. To run git in another directory use `git -C <dir> ...`, not `cd <dir> && git ...` (that form is blocked). "+
			"I review in a terminal tool, not in an editor: ignore any editor or IDE context about open files or selections.\n", short(s.HeadSHA), s.BaseRef, short(s.BaseSHA), s.BaseDir())
	}
	b.WriteString("\nThis is one ongoing conversation for the whole review. I'll send follow-up questions here, often pointing at a file, folder or line range with an @reference like @src/auth/login.go:12-20 (new-side line numbers unless marked old).\n\n")
	if strings.TrimSpace(s.Body) != "" {
		b.WriteString("<pr_description>\n" + clip(s.Body, 8000) + "\n</pr_description>\n\n")
	}
	if strings.TrimSpace(s.ReviewMD) != "" {
		b.WriteString("<my_review_guidelines source=\"review.md\">\n" + s.ReviewMD + "\n</my_review_guidelines>\n\n")
	}
	b.WriteString("<changed_files>\n" + FileList(in.Files) + "</changed_files>\n\n")
	perFile := 0
	if total := totalRaw(in.Files); total > in.Budget && len(in.Files) > 0 {
		perFile = max(in.Budget/len(in.Files), 1500)
	}
	b.WriteString("<diff>\n" + Diffs(in.Files, in.Budget, perFile) + "</diff>\n\n")
	b.WriteString(`Start the review. Reply in markdown with these sections:

## Overview
What the PR does and why, in 3-6 sentences.

## Changes by folder
One bullet per folder: what changed there, and the risk if any.

## Read first
Up to 5 files to read first, most important first.

## Findings
`)
	if strings.TrimSpace(s.ReviewMD) != "" {
		b.WriteString("Review the PR following my guidelines in review.md. ")
	} else {
		b.WriteString("Review the PR for correctness, edge cases, error handling, security and tests. ")
	}
	b.WriteString("A numbered list. For each: `path:line`, severity (blocker, major, minor, nit, question), what's wrong, and a suggested fix. Only things worth the author's time; say so if you find nothing serious.\n")
	return b.String()
}

func totalRaw(files []*diff.File) int {
	n := 0
	for _, f := range files {
		n += len(f.Raw)
	}
	return n
}

func (in Input) fileByPath(p string) *diff.File {
	for _, f := range in.Files {
		if f.Path() == p {
			return f
		}
	}
	return nil
}

// Snippet returns the diff lines covered by a line reference.
func Snippet(f *diff.File, r session.Ref) string {
	if f == nil || r.Start == 0 {
		return ""
	}
	end := r.End
	if end < r.Start {
		end = r.Start
	}
	var b strings.Builder
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			n := l.NewNo
			if r.Side == "LEFT" {
				n = l.OldNo
			}
			if n < r.Start || n > end || (r.Side == "LEFT" && l.Kind == diff.Add) || (r.Side != "LEFT" && l.Kind == diff.Del) {
				continue
			}
			sign := " "
			switch l.Kind {
			case diff.Add:
				sign = "+"
			case diff.Del:
				sign = "-"
			}
			fmt.Fprintf(&b, "%5d %s %s\n", n, sign, l.Text)
		}
	}
	return b.String()
}

// RefBlock describes a reference for a follow-up message: the label, and the
// selected lines when the reference is a line range.
func (in Input) RefBlock(r *session.Ref) string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	if rg := in.S.Range; rg != nil {
		from, to := rg.FromTo(in.S.HeadSHA)
		switch {
		case rg.Only:
			fmt.Fprintf(&b, "I'm looking only at commit %s's changes (git diff %s %s).\n", short(rg.Commit), short(from), short(to))
		case rg.After:
			fmt.Fprintf(&b, "I'm looking at the changes after commit %s, where my last review was (git diff %s %s), not the whole PR.\n", short(rg.Commit), short(from), short(to))
		default:
			fmt.Fprintf(&b, "I'm looking at the changes from commit %s on (git diff %s %s), not the whole PR.\n", short(rg.Commit), short(from), short(to))
		}
	}
	if r.Kind == "comment" {
		fmt.Fprintf(&b, "I'm looking at a review comment on %s:%d.\n", r.Path, r.Start)
		if c := in.S.Comment(r.Comment); c != nil {
			b.WriteString("<comment>\n" + c.Body + "\n</comment>\n")
		}
		line := session.Ref{Kind: "file", Path: r.Path, Start: r.Start, End: r.End, Side: r.Side}
		if sn := Snippet(in.fileByPath(r.Path), line); sn != "" {
			b.WriteString("It's on this code:\n```\n" + sn + "```\n")
		}
		return b.String()
	}
	b.WriteString("I'm looking at " + r.Label() + "\n")
	if r.Kind == "file" && r.Start > 0 {
		if sn := Snippet(in.fileByPath(r.Path), *r); sn != "" {
			b.WriteString("```\n" + sn + "```\n")
		}
	}
	return b.String()
}

// QuickQ is one quick ask in the Assist box: its name and its question.
// The config's [[quick_question]] list replaces the built-in ones.
type QuickQ struct{ Name, Prompt string }

// QuickBuiltin are the three questions reviewers ask most: understand it,
// question whether it should be like this, then what could go wrong.
var QuickBuiltin = []QuickQ{
	{"How it works?", howItWorks},
	{"Is it needed?", isItNeeded},
	{"What it breaks?", whatItBreaks},
}

// answerRules close every quick ask, custom ones too, so answers read the
// same way. Length is steered by what to say, never capped.
const answerRules = `How to answer:
- First line: the answer in one plain sentence.
- Then the points, the most important first. Each says what, where and why it matters.
- Only what helps me review; as short as it can be while still complete.
- Easy to read comes first, but keep every fact I need: what, where, why, what it affects, and any condition or limit. Cut repetition and filler, not information; if a point needs another short sentence to be clear, add it.
- Plain words for someone new to this repo. Don't restate the code.
- If you're not sure, say so.

Format it in markdown so it's easy to scan in a narrow chat panel:
- Each point is a numbered item whose first line is only a few bold words saying what it is. Under it, one short bullet per fact, then a last bullet with the locations as ` + "`path:line`" + ` in code (repo-relative, not links), joined with → when they're steps in order.
- Leave a blank line between points. Use a short "###" heading only to group points when there are more than five or they fall into clear groups.
- No tables, and no long paragraphs: never more than two sentences in a row.

For example:

The flag skips the auth check only for verify.

1. **Reads the flag**
   - ` + "`--no-auth`" + ` is read when the command starts, before any API call.
   - ` + "`verify.go:130`" + `
2. **Skips the check**
   - With the flag set, the token check is skipped; without it nothing changes.
   - ` + "`auth_check.go:21`" + ` → ` + "`auth_check.go:27`" + `
`

const howItWorks = `How does this work? Show me the path through the code, from where it starts to what comes out, as numbered steps with path:line. Say which steps this PR adds or changes, and in plain words what was different before. End with one line: does it match what the PR description says, and does it do anything the description doesn't mention? Only explain; don't raise problems or ask questions here.`

const isItNeeded = `Is all of this needed, and is it done the right way? Look for: code, logs, files, checks or dependencies this PR doesn't need; things the repo already has (hooks, helpers, components, constants) that it should reuse; code in the wrong place or layer, or against my guidelines or the repo's standards; whether it fixes the real problem or only a symptom, and whether it looks temporary. Write each problem as a question to the author.`

const whatItBreaks = `What could this break? Follow edge cases and unexpected inputs through the actual code, plus failure paths and behaviour that changes for existing callers. Give each risk as "when X happens, Y goes wrong", with its severity (blocker, major, minor), as a question to the author. Then one line on tests (what's covered, what isn't) and one line on deploy (migrations, config, compatibility, or "nothing needed").`

// QuickAsk builds a quick ask's question. The chat puts what I'm looking at
// first (RefBlock); then come the question, where the two versions of the
// code are, what the Summary already knows about the file, the repo's
// standards and the answer rules.
func (in Input) QuickAsk(prompt string, r *session.Ref, note string, standards []session.AssistStandard) string {
	q := strings.TrimSpace(prompt)
	if r != nil && r.Kind == "file" && r.Start > 0 {
		q += "\n\nFocus on the lines I'm looking at, using the rest of the file for context."
	}
	if r != nil && r.Kind == "comment" {
		q += "\n\nFocus on the review comment I'm looking at and the code it's on: answer about what the comment raises."
	}
	q += "\n\n" + in.versions(r)
	if note != "" {
		q += "\n\nWhat's already known about this file:\n" + note
	}
	if len(standards) > 0 {
		var b strings.Builder
		b.WriteString("\n\nThe repo's own standards that apply here:\n")
		for _, x := range standards {
			fmt.Fprintf(&b, "- %s", x.Text)
			if x.Source != "" {
				fmt.Fprintf(&b, " (%s)", x.Source)
			}
			b.WriteString("\n")
		}
		q += strings.TrimRight(b.String(), "\n")
	}
	return q + "\n\n" + answerRules
}

// versions says where the agent finds the code before and after the PR.
func (in Input) versions(r *session.Ref) string {
	if r == nil || (r.Kind != "file" && r.Kind != "comment") {
		return "Before is the base version, under " + in.S.BaseDir() + "; now is the PR version, in your working directory. For files new in this PR, just say what they do."
	}
	f := in.fileByPath(r.Path)
	switch {
	case f != nil && f.Status == diff.Added:
		return "This file is new in this PR: say what it does instead (" + in.headFile(r.Path) + ")."
	case f != nil && f.Status == diff.Deleted:
		return "This PR deletes this file: say what it did (" + in.baseFile(r.Path) + "), what used it, and what replaces it."
	}
	old := r.Path
	if f != nil && f.OldPath != "" {
		old = f.OldPath
	}
	q := "Before: " + in.baseFile(old) + ". Now: " + in.headFile(r.Path) + "."
	if old != r.Path {
		q += " It was renamed from " + old + "."
	}
	return q
}

// headFile and baseFile say where the agent finds a file's two versions.
func (in Input) headFile(p string) string {
	return p + " in your working directory, or git show " + short(in.S.HeadSHA) + ":" + p
}

func (in Input) baseFile(p string) string {
	return filepath.Join(in.S.BaseDir(), p) + ", or git show " + short(in.S.BaseSHA) + ":" + p
}

// Chat builds a follow-up message.
func (in Input) Chat(r *session.Ref, question string) string {
	return in.RefBlock(r) + "\n" + question
}

// DraftComment is a comment the agent proposes.
type DraftComment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	StartLine int    `json:"start_line"`
	Side      string `json:"side"`
	Body      string `json:"body"`
	Severity  string `json:"severity"`
}

const commentShape = `Each comment must be on a line that is part of the diff. Use "side": "RIGHT" with the new-file line number for added or context lines, or "side": "LEFT" with the old-file line number for removed lines. "start_line" is optional for multi-line ranges (same side, start_line < line).
Write each comment the way a thoughtful senior reviewer would: specific, kind and actionable, and say why it matters. Use GitHub markdown; use a "suggestion" block only when you are sure of the exact replacement.
"severity" is one of: blocker, major, minor, nit, question.`

// Comments asks the agent to turn one of its answers into comments.
func (in Input) Comments(src *session.Turn) string {
	var b strings.Builder
	if src.Kind == session.KReview {
		b.WriteString("Turn the findings from your opening review into PR review comments for the author, one per finding.\n\n")
	} else {
		fmt.Fprintf(&b, "Turn your answer to my question %q into PR review comments for the author. Usually that's one comment; use more only for separate issues in different places.\n\n", clip(firstLine(src.Question), 200))
	}
	b.WriteString(commentShape)
	b.WriteString(`

Reply with ONLY a JSON object, no prose before or after:
{"comments": [{"path": "...", "line": 0, "start_line": 0, "side": "RIGHT", "severity": "minor", "body": "..."}]}
`)
	return b.String()
}

// Rewrite asks the agent for a new version of a comment.
func (in Input) Rewrite(c *session.Comment, instruction string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Rewrite this review comment on %s:%d.\n\n<comment>\n%s\n</comment>\n\n", c.Path, c.Line, c.Body)
	b.WriteString("How to change it: " + instruction + "\n\n")
	b.WriteString("Reply with ONLY the new comment text (GitHub markdown). No preamble, no quotes, no explanation.\n")
	return b.String()
}

// FixJSON asks again after an answer that wasn't valid JSON.
func FixJSON(err error) string {
	return "That reply could not be used (" + err.Error() + "). Reply again with ONLY the JSON object, nothing else."
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Transcript renders earlier turns, newest kept when over budget. It's used
// only when the agent's own session can't be resumed.
func Transcript(turns []*session.Turn, budget int) string {
	var parts []string
	total := 0
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Status != session.TDone || t.Kind == session.KReview {
			continue
		}
		ref := ""
		if t.Ref != nil {
			ref = " " + t.Ref.Label()
		}
		p := fmt.Sprintf("### Me%s: %s\n### You:\n%s\n", ref, t.Question, t.Answer)
		if total+len(p) > budget {
			break
		}
		total += len(p)
		parts = append([]string{p}, parts...)
	}
	return strings.Join(parts, "\n")
}

// Restart rebuilds the conversation in a new agent session when the old
// one can't be resumed: the opening context, the opening review, and recent
// messages.
func (in Input) Restart(turns []*session.Turn, next string) string {
	var b strings.Builder
	b.WriteString(in.Opening())
	b.WriteString("\n---\nWe already started this review in an earlier session that is no longer available. ")
	if first := in.S.FirstReview(); first != nil && first.Status == session.TDone {
		b.WriteString("Your opening review was:\n\n" + clip(first.Answer, 12000) + "\n\n")
	}
	if t := Transcript(turns, 40000); t != "" {
		b.WriteString("Our conversation since then:\n\n" + t + "\n")
	}
	b.WriteString("---\nDon't repeat the opening review. Just reply to my next message:\n\n" + next)
	return b.String()
}

var fenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*\\})\\s*```")

// ExtractJSON finds and decodes the JSON object in an agent reply.
func ExtractJSON(text string, v any) error {
	text = strings.TrimSpace(text)
	candidates := []string{text}
	if m := fenceRe.FindStringSubmatch(text); m != nil {
		candidates = append(candidates, m[1])
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		candidates = append(candidates, text[i:j+1])
	}
	var lastErr error = errors.New("no JSON object found")
	for _, c := range candidates {
		if err := json.Unmarshal([]byte(c), v); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("invalid JSON: %v", lastErr)
}

// ValidateComments checks drafted comments against the diff. It fixes what
// it can (side defaults, swapped ranges) and reports locations GitHub will
// reject.
func ValidateComments(drafts []DraftComment, files []*diff.File) ([]DraftComment, []string) {
	byPath := map[string]*diff.File{}
	for _, f := range files {
		byPath[f.Path()] = f
		if f.OldPath != "" {
			if _, ok := byPath[f.OldPath]; !ok {
				byPath[f.OldPath] = f
			}
		}
	}
	var out []DraftComment
	var problems []string
	for _, d := range drafts {
		d.Body = strings.TrimSpace(d.Body)
		if d.Body == "" {
			continue
		}
		if d.Side != "LEFT" {
			d.Side = "RIGHT"
		}
		if d.StartLine >= d.Line {
			d.StartLine = 0
		}
		f := byPath[d.Path]
		if f == nil {
			problems = append(problems, fmt.Sprintf("%s: file is not part of the PR", d.Path))
		} else {
			d.Path = f.Path()
			if !f.HasLine(d.Side, d.Line) {
				other := "LEFT"
				if d.Side == "LEFT" {
					other = "RIGHT"
				}
				if f.HasLine(other, d.Line) {
					d.Side = other
				} else {
					problems = append(problems, fmt.Sprintf("%s:%d is not in the diff", d.Path, d.Line))
				}
			}
			if d.StartLine > 0 && !f.HasLine(d.Side, d.StartLine) {
				d.StartLine = 0
			}
		}
		out = append(out, d)
	}
	return out, problems
}
