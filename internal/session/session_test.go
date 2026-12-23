package session

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := New(root, "cli/cli", 9000)
	s.Title = "PoC"
	s.SetState("a.go", Reviewed, "h1")
	s.SetState("b.go", Attention, "h2")
	s.Filters.Presets["tests"] = true
	s.Filters.Globs = []string{"migrations/**"}
	s.Scopes = []Scope{{Kind: "dir", Path: "pkg"}, {Kind: "file", Path: "pkg/a.go"}}
	s.Layout = "split"
	s.HideReviewed = true
	s.Comments = []*Comment{{ID: "c1", Path: "a.go", Line: 3, Side: "RIGHT", Body: "x", Status: CApproved}}
	s.Chat = Chat{SessionID: "abc", Turns: []*Turn{
		{ID: "t1", Kind: KReview, Status: TDone, Answer: "a"},
		{ID: "t2", Kind: KChat, Status: TRunning, Ref: &Ref{Kind: "file", Path: "a.go", Start: 3}},
		{ID: "t3", Kind: KChat, Status: TQueued},
	}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDiff("diff --git a/a b/a\n"); err != nil {
		t.Fatal(err)
	}

	got, err := Load(filepath.Join(Root(root), s.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got.State("a.go") != Reviewed || got.State("b.go") != Attention || got.State("c.go") != Unreviewed {
		t.Fatal("file states not restored")
	}
	if !reflect.DeepEqual(got.Scopes, s.Scopes) || got.Scope().Path != "pkg/a.go" {
		t.Fatal("scope not restored")
	}
	if !got.Filters.Presets["tests"] || got.Filters.Globs[0] != "migrations/**" || got.Layout != "split" || !got.HideReviewed {
		t.Fatal("filters/layout not restored")
	}
	if got.Comments[0].Status != CApproved || got.Chat.SessionID != "abc" || got.FirstReview().Answer != "a" {
		t.Fatal("comments/chat not restored")
	}
	for _, id := range []string{"t2", "t3"} {
		if tt := got.Turn(id); tt.Status != TQueued || !tt.Interrupted || tt.Answer != "" {
			t.Fatalf("%s: messages running or waiting at close should be queued again: %+v", id, tt)
		}
	}
	if got.Turn("t2").Ref.Label() != "@a.go:3" {
		t.Fatalf("ref label %q", got.Turn("t2").Ref.Label())
	}
	if d, _ := got.LoadDiff(); d == "" {
		t.Fatal("diff not cached")
	}
	list, _ := List(root)
	if len(list) != 1 {
		t.Fatalf("list: %d", len(list))
	}
	if err := Delete(got); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(root); len(list) != 0 {
		t.Fatal("delete failed")
	}
}

func TestScopeContains(t *testing.T) {
	d := Scope{Kind: "dir", Path: "src/auth"}
	if !d.Contains("src/auth/login.go") || d.Contains("src/authz/x.go") || d.Contains("src/auth") {
		t.Fatal("dir scope")
	}
	f := Scope{Kind: "file", Path: "a.go"}
	if !f.Contains("a.go") || f.Contains("b.go") {
		t.Fatal("file scope")
	}
}
