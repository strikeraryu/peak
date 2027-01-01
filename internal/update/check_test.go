package update

import (
	"context"
	"testing"
	"time"
)

func TestCheckRemembers(t *testing.T) {
	t.Setenv("PEAK_HOME", t.TempDir())
	fakeGitHub(t, nil, "")
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if !Due(now) || Known() != "" {
		t.Fatal("never checked: due, nothing known")
	}
	tag, err := Check(context.Background(), now)
	if err != nil || tag != "v9.9.9" {
		t.Fatalf("check: %q %v", tag, err)
	}
	if Known() != "v9.9.9" {
		t.Fatal("should remember the release")
	}
	if Due(now.Add(23 * time.Hour)) {
		t.Fatal("checked within a day: not due")
	}
	if !Due(now.Add(25 * time.Hour)) {
		t.Fatal("a day later: due")
	}
}

func TestCheckOfflineKeepsOld(t *testing.T) {
	t.Setenv("PEAK_HOME", t.TempDir())
	old := API
	API = "http://127.0.0.1:1" // nothing listens here
	t.Cleanup(func() { API = old })
	if _, err := Check(context.Background(), time.Now()); err == nil {
		t.Fatal("want an error offline")
	}
	if !Due(time.Now()) {
		t.Fatal("a failed check doesn't count: still due")
	}
}
