package gh

import "testing"

func TestLastReviewBy(t *testing.T) {
	tsv := "alice\taaa\t2026-12-01T10:00:00Z\n" +
		"bob\tbbb\t2026-12-02T10:00:00Z\n" +
		"Alice\tccc\t2026-12-03T10:00:00Z\n" +
		"alice\tddd\t2026-11-30T10:00:00Z\n"
	if got := lastReviewBy(tsv, "alice"); got.Commit != "ccc" {
		t.Fatalf("newest of alice's (any case): %+v", got)
	}
	if got := lastReviewBy(tsv, "carol"); got.Commit != "" {
		t.Fatalf("no review: %+v", got)
	}
	if got := lastReviewBy("", "alice"); got.Commit != "" {
		t.Fatalf("empty: %+v", got)
	}
}

func TestParseNumstatZ(t *testing.T) {
	out := "3\t1\ta.go\x00-\t-\timg.png\x002\t0\t\x00old.go\x00new.go\x00"
	got := parseNumstatZ(out)
	if got["a.go"] != (FileChange{3, 1}) || got["img.png"] != (FileChange{0, 0}) || got["new.go"] != (FileChange{2, 0}) || len(got) != 3 {
		t.Fatalf("%+v", got)
	}
}

func TestRepoFromURL(t *testing.T) {
	for u, want := range map[string]string{
		"git@github.com:acme/api.git":                 "acme/api",
		"https://github.com/acme/api":                 "acme/api",
		"https://github.com/acme/api.git":             "acme/api",
		"ssh://git@github.com/acme/api.git":           "acme/api",
		"git@github.com-striker:strikeraryu/peak.git": "strikeraryu/peak",
		"ssh://git@github.com-work/acme/api.git":      "acme/api",
		"git@gitlab.com:acme/api.git":                 "",
	} {
		if got := repoFromURL(u); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
}
