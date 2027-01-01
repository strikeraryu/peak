package agent

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// The Summary is made in the background by fresh agent runs, separate from
// the chat: first the PR level (with the repo's own standards), then each
// batch of files twice, a quick note and then a review, then one line
// summing up the minor findings. Everything it writes follows DESIGN.md's
// "Easy to read"; length is steered by what to report, never by caps.

const plainRules = `How to write (a reviewer reads this in a small terminal box):
- Plain words and short sentences. Someone new to this repo must understand it on first read.
- Name things by what they do ("the lock that stops two clones at once"), not only by their code names.
- Write locations as plain repo-relative path:line. No links, no bold, no headings.
- No filler and no restating the code. If you're not sure, say so instead of guessing.
- Easy to read comes first, but keep every fact a reviewer needs: what changed, why, what it affects, and any condition or limit. Cut repetition and filler, not information.
- The lengths asked for are a guide, not a cap. If something needs more to be said properly, add another short sentence rather than leaving it out or making sentences longer.
- For example, too short: "Adds a retry." Too long: a paragraph restating the code line by line. Right: "Retries the Jenkins call up to 3 times, 2s apart, when it times out, so a slow build no longer fails the whole run. Other errors still fail at once."`

func (in Input) assistHead() string {
	s := in.S
	var b strings.Builder
	fmt.Fprintf(&b, "You are helping me review GitHub pull request %s#%d: %q by %s.\n", s.Repo, s.Number, s.Title, s.Author)
	if s.RepoAccess {
		fmt.Fprintf(&b, "Your working directory is a checkout of the PR branch at %s. The code before the PR (base %s) is at %s. Read and search both freely; don't edit anything.\n",
			short(s.HeadSHA), s.BaseRef, s.BaseDir())
	} else {
		b.WriteString("You only have the diff below, not the repo: say so where that limits what you can tell.\n")
	}
	return b.String()
}

// AssistPR asks for the PR level. hidden names the files peak's filters
// hide (tests, lockfiles…), with why: they're listed, not summarised.
func (in Input) AssistPR(hidden map[string]string) string {
	s := in.S
	var b strings.Builder
	b.WriteString(in.assistHead())
	if strings.TrimSpace(s.Body) != "" {
		b.WriteString("\n<pr_description>\n" + clip(s.Body, 8000) + "\n</pr_description>\n")
	}
	b.WriteString("\n<changed_files>\n")
	var shown []*diff.File
	for _, f := range in.Files {
		fmt.Fprintf(&b, "%s %s +%d -%d", f.Status, f.Path(), f.Additions, f.Deletions)
		if why := hidden[f.Path()]; why != "" {
			fmt.Fprintf(&b, "  (hidden: %s)", why)
		} else {
			shown = append(shown, f)
		}
		b.WriteString("\n")
	}
	b.WriteString("</changed_files>\n")
	perFile := 0
	if total := totalRaw(shown); total > in.Budget && len(shown) > 0 {
		perFile = max(in.Budget/len(shown), 1500)
	}
	b.WriteString("\n<diff>\n" + Diffs(shown, in.Budget, perFile) + "</diff>\n\n")
	b.WriteString(`Give me a head start on this PR before I read it.`)
	if s.RepoAccess {
		b.WriteString(` First, look for this repo's own guidance that matters for this PR: agent instructions (AGENTS.md, CLAUDE.md, .cursor/rules, .github/copilot-instructions.md, including ones in folders the PR touches), CONTRIBUTING, DESIGN or style guides, and architecture docs or decision records. Read only what's relevant.`)
	}
	b.WriteString(`

Reply with only a JSON object, no other text:

{
  "brief": "What the PR does and why, in plain words: usually 2-3 short sentences.",
  "matches": "One sentence: does the code do what the description says? Name anything it does that the description doesn't mention, or anything promised but missing. \"Yes.\" if it matches.",
  "order": [
    {"title": "a short name for this part of the flow, 2-5 words", "about": "One sentence: what this part of the flow does.", "files": ["path"]}
  ],
  "skim": [
    {"path": "path", "why": "2-4 words, e.g. renamed only, generated, formatting, moved code"}
  ],
  "standards": [
    {"text": "One standard or fact about the structure that a reviewer of this PR should check against, in one sentence.", "source": "the file it comes from"}
  ]
}

Rules:
- "order" is the order that makes the PR easiest to understand: follow the flow (where it starts, the core logic, what it calls, then tests). Each step is a part of the flow someone can read in one go; a big PR gets more steps, not bigger ones.
- Every file in <changed_files> not marked (hidden) appears exactly once, in "order" or in "skim". Leave (hidden) files out.
- "skim" (Quick look) is for files a glance is enough for: generated, lock, vendored or snapshot files and test data; a submodule or version bump; a rename or move, formatting, or a change only to imports or comments; docs and changelog text; small repeated edits that follow a change reviewed elsewhere (call sites updated for a rename, a re-export added). Never skim a change to logic, conditions, error handling, auth or security, types or signatures that callers rely on, config that changes behaviour, or removed logic, however small. If unsure, put the file in "order".
- "standards": only what applies to this PR's changes, from the repo's own docs. [] if there are none.

`)
	b.WriteString(plainRules)
	return b.String()
}

// AssistNotes asks for the notes of a batch of files: what each does and
// what the change does to it. It describes; the review judges.
func (in Input) AssistNotes(step string, files []*diff.File, brief string) string {
	var b strings.Builder
	b.WriteString(in.assistHead())
	fmt.Fprintf(&b, "\nWhat the PR does: %s\nThese files are the part of the PR's flow called %q. Their diffs:\n\n<diff>\n%s</diff>\n\n", brief, step, Diffs(files, in.Budget, 0))
	b.WriteString(`For each file, tell me what I need to understand it fast. Describe; don't judge (a separate review finds problems). Reply with only a JSON object, no other text:

{
  "files": [
    {
      "path": "path",
      "does": "One sentence: this file's job in the system. \"\" if its path already says it (tests, generated, config).",
      "change": "What behaves differently now, and why this PR needs it, in as few short sentences as it takes (usually 1-3). If you can't see why the PR needs it, start with \"Not clearly needed for this PR's goal:\" and say why."
    }
  ]
}

`)
	b.WriteString(plainRules)
	return b.String()
}

// AssistReview asks for the review of a batch of files, against my
// review.md and the repo's own standards.
//
// raised are comments already on these files (mine, or ones I kept or
// dismissed), so the review doesn't raise them again. prMap is every
// changed file with its note, by step, so a batch is reviewed knowing what
// the rest of the PR does.
func (in Input) AssistReview(step string, files []*diff.File, brief string, standards []session.AssistStandard, raised []string, prMap string) string {
	var b strings.Builder
	b.WriteString(in.assistHead())
	fmt.Fprintf(&b, "\nWhat the PR does: %s\n", brief)
	b.WriteString(in.contextBlocks(standards))
	if len(raised) > 0 {
		b.WriteString("Already raised on these files (don't report these again, even in other words):\n" + strings.Join(raised, "\n") + "\n\n")
	}
	if prMap != "" {
		b.WriteString("<whole_pr>\nEvery file this PR changes, by part of the flow, with what its change does:\n" + prMap + "</whole_pr>\n\n")
	}
	fmt.Fprintf(&b, "These files are the part of the PR's flow called %q. Their diffs:\n\n<diff>\n%s</diff>\n\n", step, Diffs(files, in.Budget, 0))
	b.WriteString(`Review these files. Use the code around them to check your findings. Before you report something as missing or unhandled, check <whole_pr>: another changed file may already handle it (open that file if you can read the repo). Reply with only a JSON object, no other text:

{
  "files": [
    {
      "path": "path",
      "findings": [
        {"line": 0, "side": "RIGHT", "severity": "major", "text": "..."}
      ],
      "minor_summary": "One plain line summing up this file's minor findings, or \"\" if it has none."
    }
  ]
}

What to report:
- What a careful senior reviewer would actually post: bugs, missed edge cases, code that isn't needed, things the repo already has, code in the wrong place, and anything against my guidelines or the repo's standards (say which, in your own words).
- If the same problem appears in several places, report it once and name the other places in its text.
- Nothing to pad the list: no style preferences unless my guidelines or the repo's standards ask for them. A file with nothing worth posting gets [].
- "severity": "blocker" (must fix before merging), "major" (should fix), "minor" (worth mentioning, fine to merge).
- "text": one or two plain sentences: what's wrong and why it matters, ending in a question to the author.
- "line" must be a line in the diff: "RIGHT" with the new-file line number, or "LEFT" with the old-file line number for removed lines. 0 if it's about the whole file.

`)
	b.WriteString(plainRules)
	return b.String()
}

// AssistFolder asks for a folder's summary from its files' notes: no
// diffs, so it's quick.
func (in Input) AssistFolder(dir, brief string, notes []string) string {
	var b strings.Builder
	b.WriteString(in.assistHead())
	fmt.Fprintf(&b, "\nWhat the PR does: %s\nThe folder %s has these changed files, each with what it does and what the PR changed in it:\n\n%s\n\n", brief, dir, strings.Join(notes, "\n"))
	b.WriteString(`Sum up this folder for a reviewer about to read it. You don't need to read any files. Describe; don't judge. Reply with only a JSON object, no other text:

{
  "does": "One or two sentences: this folder's job in the system.",
  "change": "What the PR changed in this folder as a whole, and why, in as few short sentences as it takes (usually 2-3). Group the files by what they do together; don't list them one by one."
}

`)
	b.WriteString(plainRules)
	return b.String()
}

// ParseAssistFolder reads a folder summary answer.
func ParseAssistFolder(text string) (does, change string, err error) {
	var out struct {
		Does   string `json:"does"`
		Change string `json:"change"`
	}
	if err := ExtractJSON(text, &out); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(out.Change) == "" {
		return "", "", fmt.Errorf("the folder summary came back empty")
	}
	return strings.TrimSpace(out.Does), strings.TrimSpace(out.Change), nil
}

// AssistMinors asks for one line summing up the minor findings.
func (in Input) AssistMinors(minors []string) string {
	s := in.S
	return fmt.Sprintf(`These are the minor findings from a review of pull request %s#%d: %q. You don't need to read any files.

%s

Sum them up for a reviewer who will skim this: one or two plain sentences naming the main kinds of minor issue (for example "docs that don't match the new flow, repeated reads of the same file, and missing timeout tests"). Reply with only a JSON object: {"summary": "..."}

%s`,
		s.Repo, s.Number, s.Title, strings.Join(minors, "\n"), plainRules)
}

// contextBlocks are my review.md and the repo's standards, for anything
// that judges the code.
func (in Input) contextBlocks(standards []session.AssistStandard) string {
	var b strings.Builder
	if len(standards) > 0 {
		b.WriteString("\n<repo_standards>\n")
		for _, x := range standards {
			fmt.Fprintf(&b, "- %s", x.Text)
			if x.Source != "" {
				fmt.Fprintf(&b, " (%s)", x.Source)
			}
			b.WriteString("\n")
		}
		b.WriteString("</repo_standards>\n")
	}
	if strings.TrimSpace(in.S.ReviewMD) != "" {
		b.WriteString("\n<my_review_guidelines>\n" + in.S.ReviewMD + "\n</my_review_guidelines>\n")
	}
	if b.Len() > 0 {
		b.WriteString("When they disagree, my guidelines come first, then the repo's standards.\n\n")
	}
	return b.String()
}

// --- reading the answers ---

// ParseAssistPR reads the PR level, keeping only files that are in the PR
// and placing each one once.
func ParseAssistPR(text string, files []*diff.File) (*session.AssistPR, error) {
	var out session.AssistPR
	if err := ExtractJSON(text, &out); err != nil {
		return nil, err
	}
	out.Brief = strings.TrimSpace(out.Brief)
	if out.Brief == "" {
		return nil, fmt.Errorf("no brief in the answer")
	}
	in := map[string]bool{}
	for _, f := range files {
		in[f.Path()] = true
	}
	seen := map[string]bool{}
	var order []session.AssistStep
	for _, st := range out.Order {
		var fs []string
		for _, p := range st.Files {
			if in[p] && !seen[p] {
				seen[p] = true
				fs = append(fs, p)
			}
		}
		if len(fs) > 0 {
			st.Files = fs
			order = append(order, st)
		}
	}
	out.Order = order
	var skim []session.AssistSkim
	for _, x := range out.Skim {
		if in[x.Path] && !seen[x.Path] {
			seen[x.Path] = true
			skim = append(skim, x)
		}
	}
	out.Skim = skim
	CheckSkim(&out, files)
	return &out, nil
}

// AssistNote is one file's note from an answer.
type AssistNote struct {
	Path   string `json:"path"`
	Does   string `json:"does"`
	Change string `json:"change"`
}

// ParseAssistNotes reads a notes answer, for the files asked about.
func ParseAssistNotes(text string, asked []*diff.File) ([]AssistNote, error) {
	var out struct {
		Files []AssistNote `json:"files"`
	}
	if err := ExtractJSON(text, &out); err != nil {
		return nil, err
	}
	ok := askedPaths(asked)
	var notes []AssistNote
	for _, n := range out.Files {
		if p := ok[n.Path]; p != "" && strings.TrimSpace(n.Change) != "" {
			n.Path = p
			notes = append(notes, n)
		}
	}
	return notes, nil
}

// AssistReviewed is one file's review from an answer.
type AssistReviewed struct {
	Path         string
	Findings     []*session.Finding
	MinorSummary string
}

// ParseAssistReview reads a review answer, for the files asked about. A
// finding on a line that isn't in the diff is kept about the whole file.
func ParseAssistReview(text string, asked []*diff.File) ([]AssistReviewed, error) {
	var out struct {
		Files []struct {
			Path     string `json:"path"`
			Findings []struct {
				Line     int    `json:"line"`
				Side     string `json:"side"`
				Severity string `json:"severity"`
				Text     string `json:"text"`
			} `json:"findings"`
			MinorSummary string `json:"minor_summary"`
		} `json:"files"`
	}
	if err := ExtractJSON(text, &out); err != nil {
		return nil, err
	}
	ok := askedPaths(asked)
	byPath := map[string]*diff.File{}
	for _, f := range asked {
		byPath[f.Path()] = f
	}
	var res []AssistReviewed
	for _, fr := range out.Files {
		p := ok[fr.Path]
		if p == "" {
			continue
		}
		f := byPath[p]
		r := AssistReviewed{Path: p, MinorSummary: strings.TrimSpace(fr.MinorSummary)}
		for _, x := range fr.Findings {
			text := strings.TrimSpace(x.Text)
			if text == "" {
				continue
			}
			sev := strings.ToLower(strings.TrimSpace(x.Severity))
			switch sev {
			case "blocker", "major", "minor":
			case "nit", "question":
				sev = "minor"
			default:
				sev = "major"
			}
			side := "RIGHT"
			if strings.EqualFold(x.Side, "LEFT") {
				side = "LEFT"
			}
			line := x.Line
			if line > 0 && !f.HasLine(side, line) {
				other := map[string]string{"RIGHT": "LEFT", "LEFT": "RIGHT"}[side]
				if f.HasLine(other, line) {
					side = other
				} else {
					line = 0 // not in the diff: about the whole file
				}
			}
			if line <= 0 {
				line, side = 0, ""
			}
			r.Findings = append(r.Findings, &session.Finding{Line: line, Side: side, Severity: sev, Text: text})
		}
		sort.SliceStable(r.Findings, func(i, j int) bool { return sevRank(r.Findings[i].Severity) < sevRank(r.Findings[j].Severity) })
		res = append(res, r)
	}
	return res, nil
}

// ParseAssistMinors reads the minor summary.
func ParseAssistMinors(text string) (string, error) {
	var out struct {
		Summary string `json:"summary"`
	}
	if err := ExtractJSON(text, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Summary), nil
}

func sevRank(s string) int {
	switch s {
	case "blocker":
		return 0
	case "major":
		return 1
	}
	return 2
}

// askedPaths maps the paths an answer may use (new or old) to the file's path.
func askedPaths(files []*diff.File) map[string]string {
	m := map[string]string{}
	for _, f := range files {
		m[f.Path()] = f.Path()
		if f.OldPath != "" {
			if _, ok := m[f.OldPath]; !ok {
				m[f.OldPath] = f.Path()
			}
		}
	}
	return m
}

// CheckSkim checks Quick look against what peak can see in the diffs.
// A file the agent put there stays when it needs no reading (Skimmable),
// is docs or test data, or is a small change (the agent's call, guided by
// the prompt). A bigger change goes back into the review order: into the
// step that already has a file from the same folder, or else the last
// step. Files in the order that only touch imports or comments move to
// Quick look.
func CheckSkim(pr *session.AssistPR, files []*diff.File) {
	if pr == nil {
		return
	}
	byPath := map[string]*diff.File{}
	for _, f := range files {
		byPath[f.Path()] = f
	}
	var keep []session.AssistSkim
	for _, x := range pr.Skim {
		f := byPath[x.Path]
		if f == nil || Skimmable(f) || docsOrData(f.Path()) || f.Additions+f.Deletions <= skimMaxLines {
			keep = append(keep, x)
			continue
		}
		if len(pr.Order) == 0 {
			pr.Order = append(pr.Order, session.AssistStep{Title: "Other changes"})
		}
		at := len(pr.Order) - 1
		dir := path.Dir(x.Path)
	find:
		for i, st := range pr.Order {
			for _, p := range st.Files {
				if path.Dir(p) == dir {
					at = i
					break find
				}
			}
		}
		pr.Order[at].Files = append(pr.Order[at].Files, x.Path)
	}
	// the other way: imports or comments only need no reading
	var order []session.AssistStep
	for _, st := range pr.Order {
		var stay []string
		for _, p := range st.Files {
			f := byPath[p]
			if f == nil {
				stay = append(stay, p)
				continue
			}
			if why := trivialChange(f); why != "" {
				keep = append(keep, session.AssistSkim{Path: p, Why: why})
				continue
			}
			stay = append(stay, p)
		}
		if len(stay) > 0 {
			st.Files = stay
			order = append(order, st)
		}
	}
	pr.Order, pr.Skim = order, keep
}

// skimMaxLines is the most changed lines a code file can have and stay in
// Quick look on the agent's word.
const skimMaxLines = 30

// docsOrData: docs, or data a test reads. A glance is enough even when long.
func docsOrData(p string) bool {
	base := strings.ToLower(path.Base(p))
	for _, suf := range []string{".md", ".mdx", ".rst", ".txt", ".golden", ".snap"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	for _, dir := range []string{"testdata/", "fixtures/", "__fixtures__/", "__snapshots__/", "docs/"} {
		if strings.HasPrefix(p, dir) || strings.Contains(p, "/"+dir) {
			return true
		}
	}
	return false
}

// trivialChange names a change that only touches imports or only comments
// ("" for anything else).
func trivialChange(f *diff.File) string {
	if f.Binary || len(f.Hunks) == 0 {
		return ""
	}
	imports, comments, n := true, true, 0
	inBlock := false // inside a Go import ( … ) block, by the context around
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			t := strings.TrimSpace(l.Text)
			if l.Kind == diff.Context {
				switch {
				case strings.HasPrefix(t, "import ("):
					inBlock = true
				case t == ")":
					inBlock = false
				}
				continue
			}
			if t == "" {
				continue
			}
			n++
			if !isComment(t) {
				comments = false
			}
			if !(isImport(t) || inBlock && (strings.HasPrefix(t, `"`) || strings.Contains(t, ` "`))) {
				imports = false
			}
		}
	}
	switch {
	case n == 0:
		return ""
	case comments:
		return "comments only"
	case imports:
		return "imports only"
	}
	return ""
}

func isComment(t string) bool {
	switch {
	case t == "*" || t == "*/" || t == "--" || t == "#":
		return true
	case strings.HasPrefix(t, "#"):
		for _, d := range []string{"#include", "#define", "#if", "#else", "#endif", "#pragma", "#!", "#undef"} {
			if strings.HasPrefix(t, d) {
				return false
			}
		}
		return true
	}
	for _, p := range []string{"//", "/*", "* ", "-- ", "<!--"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func isImport(t string) bool {
	switch {
	case strings.HasPrefix(t, "import "), strings.HasPrefix(t, "#include "), strings.HasPrefix(t, "require "):
		return true
	case strings.HasPrefix(t, "from ") && strings.Contains(t, " import "):
		return true
	case strings.HasPrefix(t, "use ") && strings.HasSuffix(t, ";"):
		return true
	}
	return strings.Contains(t, "= require(")
}

// Skimmable reports whether a file's change needs no reading: binary, a
// rename with no edits, a submodule bump, a lock or generated file, or a
// change to whitespace only.
func Skimmable(f *diff.File) bool {
	if f.Binary || len(f.Hunks) == 0 {
		return true
	}
	if strings.Contains(f.Raw, "Subproject commit ") {
		return true
	}
	base := path.Base(f.Path())
	switch base {
	case "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "go.sum", "Cargo.lock", "Gemfile.lock", "poetry.lock", "composer.lock", "uv.lock":
		return true
	}
	for _, suf := range []string{".lock", ".min.js", ".min.css", ".snap", ".pb.go", "_generated.go", ".gen.go"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	// whitespace only: the same lines come and go, spaces aside
	gone := map[string]int{}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			k := strings.Join(strings.Fields(l.Text), "")
			switch l.Kind {
			case diff.Del:
				gone[k]++
			case diff.Add:
				gone[k]--
			}
		}
	}
	for _, n := range gone {
		if n != 0 {
			return false
		}
	}
	return true
}
