package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/session"
)

func TestParseAssistPR(t *testing.T) {
	fs := files(t)
	a, b := fs[0].Path(), fs[1].Path()
	text := fmt.Sprintf(`Here: {"brief":"Adds a flag.","order":[{"title":"Entry","about":"Where it starts.","files":[%q,"nope.go",%q]},{"title":"Again","files":[%q]}],
		"skim":[{"path":%q,"why":"renamed only"}]}`, a, a, a, b)
	pr, err := ParseAssistPR(text, fs)
	if err != nil {
		t.Fatal(err)
	}
	// b is a real change, not one to skim: it goes back into the order.
	if len(pr.Order) != 1 || strings.Join(pr.Order[0].Files, ",") != a+","+b || pr.Order[0].About != "Where it starts." {
		t.Fatalf("each file once, unknown files dropped, empty steps gone: %+v", pr.Order)
	}
	if len(pr.Skim) != 0 {
		t.Fatalf("a real change was left in Quick look: %+v", pr.Skim)
	}
	if _, err := ParseAssistPR(`{"brief":""}`, fs); err == nil {
		t.Fatal("an answer without a brief is an error")
	}
}

func TestParseAssistReview(t *testing.T) {
	fs := files(t)
	f := fs[0]
	line := 0
	for _, h := range f.Hunks {
		line = h.NewStart
		break
	}
	text := fmt.Sprintf(`{"files":[{"path":%q,"findings":[
		{"line":99999,"side":"RIGHT","severity":"minor","text":"Not in the diff?"},
		{"line":%d,"side":"RIGHT","severity":"nit","text":"Small thing?"},
		{"line":%d,"severity":"MAJOR","text":"Breaks X?"},
		{"line":1,"severity":"major","text":"  "}],
		"minor_summary":"small things"},
		{"path":"other.go","findings":[{"line":1,"severity":"major","text":"Not asked"}]}]}`, f.Path(), line, line)
	res, err := ParseAssistReview(text, fs[:1])
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Path != f.Path() {
		t.Fatalf("only the files asked about: %+v", res)
	}
	got := res[0].Findings
	if len(got) != 3 {
		t.Fatalf("empty findings dropped: %d", len(got))
	}
	if got[0].Severity != "major" || got[0].Line != line {
		t.Fatalf("majors first, severity read in any case: %+v", got[0])
	}
	var off *session.Finding
	for _, x := range got {
		if x.Text == "Not in the diff?" {
			off = x
		}
		if x.Text == "Small thing?" && x.Severity != "minor" {
			t.Fatalf("nit counts as minor: %+v", x)
		}
	}
	if off == nil || off.Line != 0 || off.Side != "" {
		t.Fatalf("a line not in the diff is kept about the whole file: %+v", off)
	}
}

func TestAssistPromptsContext(t *testing.T) {
	fs := files(t)
	s := &session.Session{Repo: "cli/cli", Number: 9000, Title: "t", RepoAccess: true, ReviewMD: "- No magic numbers."}
	in := Input{S: s, Files: fs, Budget: 100000}
	pr := in.AssistPR(map[string]string{fs[0].Path(): "tests"})
	if !strings.Contains(pr, fs[0].Path()+" ") || !strings.Contains(pr, "(hidden: tests)") || !strings.Contains(pr, "AGENTS.md") {
		t.Fatal("the PR level lists hidden files and looks for the repo's docs")
	}
	if strings.Contains(pr, "No magic numbers") {
		t.Fatal("the PR level doesn't judge, so it doesn't get review.md")
	}
	notes := in.AssistNotes("Entry", fs[:1], "Adds a flag.")
	if strings.Contains(notes, "No magic numbers") || !strings.Contains(notes, "Describe; don't judge") {
		t.Fatal("notes describe without review.md")
	}
	rev := in.AssistReview("Entry", fs[:1], "Adds a flag.", []session.AssistStandard{{Text: "Thin controllers.", Source: "CONTRIBUTING.md"}}, []string{"- a.go:3 Why?"}, "Entry:\n- a.go: adds the flag\n")
	if !strings.Contains(rev, "No magic numbers") || !strings.Contains(rev, "Thin controllers. (CONTRIBUTING.md)") {
		t.Fatal("the review gets review.md and the repo's standards")
	}
	if !strings.Contains(rev, "don't report these again") || !strings.Contains(rev, "- a.go:3 Why?") {
		t.Fatal("the review is told what's already raised")
	}
}
