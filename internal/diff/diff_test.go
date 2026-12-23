package diff

import (
	"os"
	"testing"
)

func load(t *testing.T, name string) []*File {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestParseRealPR(t *testing.T) {
	files := load(t, "cli-9000.diff")
	if len(files) != 4 {
		t.Fatalf("want 4 files, got %d", len(files))
	}
	// gh reports +123 -2 for this PR.
	add, del := 0, 0
	for _, f := range files {
		add += f.Additions
		del += f.Deletions
		if f.Status != Modified {
			t.Errorf("%s: status %s", f.Path(), f.Status)
		}
	}
	if add != 123 || del != 2 {
		t.Fatalf("want +123 -2, got +%d -%d", add, del)
	}
	f := files[0]
	if f.Path() != "pkg/cmd/attestation/verify/verify.go" {
		t.Fatalf("path %q", f.Path())
	}
	h := f.Hunks[0]
	if h.OldStart != 127 || h.NewStart != 127 || h.NewCount != 7 {
		t.Fatalf("hunk header %+v", h)
	}
	// Line numbers advance correctly.
	var added *Line
	for i := range h.Lines {
		if h.Lines[i].Kind == Add {
			added = &h.Lines[i]
		}
	}
	if added == nil || added.NewNo != 130 || added.OldNo != 0 {
		t.Fatalf("added line %+v", added)
	}
	if !f.HasLine("RIGHT", 130) || f.HasLine("LEFT", 130+1000) {
		t.Fatal("HasLine wrong")
	}
}

func TestParseEdgeCases(t *testing.T) {
	files := load(t, "edge.diff")
	if len(files) != 4 {
		t.Fatalf("want 4 files, got %d", len(files))
	}
	r := files[0]
	if r.Status != Renamed || r.OldPath != "old name.txt" || r.NewPath != "new name.txt" {
		t.Fatalf("rename: %+v", r)
	}
	if r.Additions != 1 || r.Deletions != 1 {
		t.Fatalf("dash lines inside a hunk must count as body: +%d -%d", r.Additions, r.Deletions)
	}
	last := r.Hunks[0].Lines[len(r.Hunks[0].Lines)-1]
	if !last.NoNLEOF {
		t.Fatal("missing no-newline marker")
	}
	if b := files[1]; !b.Binary || b.Status != Added || b.Path() != "img.png" {
		t.Fatalf("binary: %+v", b)
	}
	if d := files[2]; d.Status != Deleted || d.Path() != "gone.go" || d.Deletions != 2 {
		t.Fatalf("deleted: %+v", d)
	}
	if m := files[3]; m.Status != Renamed || m.Path() != "pkg/moved.go" || len(m.Hunks) != 0 {
		t.Fatalf("pure rename: %+v", m)
	}
}

func TestSideBySide(t *testing.T) {
	h := &Hunk{Lines: []Line{
		{Kind: Context, Text: "a", OldNo: 1, NewNo: 1},
		{Kind: Del, Text: "b", OldNo: 2},
		{Kind: Del, Text: "c", OldNo: 3},
		{Kind: Add, Text: "B", NewNo: 2},
		{Kind: Context, Text: "d", OldNo: 4, NewNo: 3},
		{Kind: Add, Text: "e", NewNo: 4},
	}}
	ps := SideBySide(h)
	if len(ps) != 5 {
		t.Fatalf("want 5 rows, got %d", len(ps))
	}
	if ps[1].Left.Text != "b" || ps[1].Right.Text != "B" {
		t.Fatal("del/add should pair")
	}
	if ps[2].Left.Text != "c" || ps[2].Right != nil {
		t.Fatal("extra deletion should have empty right side")
	}
	if ps[4].Left != nil || ps[4].Right.Text != "e" {
		t.Fatal("lone addition should have empty left side")
	}
}

func TestHashChangesWithContent(t *testing.T) {
	files := load(t, "cli-9000.diff")
	a := files[0].Hash()
	files[0].Hunks[0].Lines[0].Text += "x"
	if a == files[0].Hash() {
		t.Fatal("hash should change when the patch changes")
	}
}
