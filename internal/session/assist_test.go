package session

import (
	"os"
	"testing"
)

func TestAssistStates(t *testing.T) {
	a := &Assist{}
	if a.NoteState("a.go", "h1") != PartMissing || a.ReviewState("a.go", "h1") != PartMissing {
		t.Fatal("nothing made yet: missing")
	}
	f := a.File("a.go")
	f.NoteFor = "h1"
	if a.NoteState("a.go", "h1") != PartReady {
		t.Fatal("made for this diff: ready")
	}
	if a.ReviewState("a.go", "h1") != PartMissing {
		t.Fatal("the note and the review are made apart")
	}
	if a.NoteState("a.go", "h2") != PartOutdated {
		t.Fatal("the diff changed: out of date")
	}
	a.Keep(map[string]bool{"b.go": true})
	if a.Files["a.go"] != nil {
		t.Fatal("a file gone from the PR is dropped")
	}
}

func TestAssistSaveLoad(t *testing.T) {
	s := &Session{dir: t.TempDir()}
	if a := s.LoadAssist(); a.PR != nil || len(a.Files) != 0 {
		t.Fatal("an older session has no assist.json: empty")
	}
	a := &Assist{PR: &AssistPR{Brief: "Adds a lock.", Head: "abc"}}
	a.File("a.go").Findings = []*Finding{{ID: "f1", Line: 3, Severity: "major", Text: "Leaks the lock?"}}
	if err := s.SaveAssist(a); err != nil {
		t.Fatal(err)
	}
	b := s.LoadAssist()
	if b.PR.Brief != "Adds a lock." || len(b.Files["a.go"].Findings) != 1 {
		t.Fatalf("round trip: %+v", b)
	}
	if p, f := b.Finding("f1"); p != "a.go" || !f.Major() || !f.Open() {
		t.Fatalf("finding lookup: %s %+v", p, f)
	}
	// No temp files left behind.
	ents, _ := os.ReadDir(s.dir)
	if len(ents) != 1 {
		t.Fatalf("only assist.json: %v", ents)
	}
}
