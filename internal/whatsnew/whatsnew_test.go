package whatsnew

import (
	"testing"
)

const sample = `# What's New

## Unreleased
- not yet

## v0.3.0
- third
  wrapped

## v0.2.1

## v0.2.0
- second

## v0.1.0
- first
`

func versions(es []Entry) []string {
	var v []string
	for _, e := range es {
		v = append(v, e.Version)
	}
	return v
}

func TestSince(t *testing.T) {
	es := Parse(sample)
	if len(es) != 4 || es[0].Items[0] != "third wrapped" {
		t.Fatalf("parse: %+v", es)
	}
	cases := []struct {
		last, cur string
		want      []string
	}{
		{"", "v0.3.0", []string{"v0.3.0", "v0.2.0", "v0.1.0"}}, // no state: since the first version; v0.2.1 has nothing
		{"v0.1.0", "v0.3.0", []string{"v0.3.0", "v0.2.0"}},
		{"v0.2.0", "v0.2.1", nil}, // nothing to show for v0.2.1
		{"v0.1.0", "v0.2.0", []string{"v0.2.0"}},
		{"v0.3.0", "v0.3.0", nil},
	}
	for _, c := range cases {
		got := versions(Since(es, c.last, c.cur))
		if len(got) != len(c.want) {
			t.Fatalf("last %q cur %q: %v, want %v", c.last, c.cur, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("last %q cur %q: %v, want %v", c.last, c.cur, got, c.want)
			}
		}
	}
}

func TestRelease(t *testing.T) {
	for v, want := range map[string]bool{"v0.2.0": true, "dev": false, "v0.1.0+dirty": false, "v0.2.0-rc1": false, "v0.1.1-0.20261224-abc": false} {
		if Release(v) != want {
			t.Fatalf("Release(%q) = %v", v, !want)
		}
	}
}

func TestMarkSeenKeepsOtherKeys(t *testing.T) {
	t.Setenv("PEAK_HOME", t.TempDir())
	if LastSeen() != "" {
		t.Fatal("no state yet")
	}
	if err := MarkSeen("v0.2.0"); err != nil {
		t.Fatal(err)
	}
	if LastSeen() != "v0.2.0" {
		t.Fatal("should remember the version")
	}
}

func TestEmbeddedNotesParse(t *testing.T) {
	es := Parse(notes)
	if len(es) == 0 || es[len(es)-1].Version != "v0.1.0" {
		t.Fatalf("whatsnew.md should have v0.1.0: %+v", es)
	}
}
