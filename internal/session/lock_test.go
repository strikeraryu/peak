package session

import (
	"errors"
	"os"
	"testing"
)

// Two windows on one session: the one that opens it last owns it; the
// other stops saving instead of overwriting its work.
func TestLockTakeover(t *testing.T) {
	a := New("/repo", "o/r", 501)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(a.Path()) })
	if err := a.Lock(); err != nil {
		t.Fatal(err)
	}
	b, err := Load(a.Path())
	if err != nil {
		t.Fatal(err)
	}
	if a.OpenElsewhere() || !b.OpenElsewhere() {
		t.Fatal("b should see a has it open; a shouldn't see itself")
	}
	if err := b.Lock(); err != nil { // "open it here"
		t.Fatal(err)
	}
	if err := a.Save(); !errors.Is(err, ErrTaken) {
		t.Fatalf("a was taken over: %v", err)
	}
	if err := a.SaveAssist(&Assist{}); !errors.Is(err, ErrTaken) {
		t.Fatalf("Assist's saves stop too: %v", err)
	}
	if err := b.Save(); err != nil {
		t.Fatalf("b owns it now: %v", err)
	}
	// b closes: a still isn't the owner, and a new window may open it freely.
	b.Unlock()
	if err := a.Save(); !errors.Is(err, ErrTaken) {
		t.Fatalf("a stays stopped after b closes: %v", err)
	}
	c, _ := Load(a.Path())
	if c.OpenElsewhere() {
		t.Fatal("a released lock doesn't count")
	}
}

// A session deleted while open isn't made again by the next save.
func TestDeletedStaysDeleted(t *testing.T) {
	s := New("/repo", "o/r", 502)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.Path()); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); !errors.Is(err, ErrDeleted) {
		t.Fatalf("save after delete: %v", err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Fatal("the folder came back")
	}
}

// A lock left by a peak that crashed doesn't count.
func TestStaleLock(t *testing.T) {
	s := New("/repo", "o/r", 503)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(s.Path()) })
	if err := os.WriteFile(s.lockPath(), []byte(`{"pid":999999,"token":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.OpenElsewhere() {
		t.Fatal("a dead process's lock counts as open")
	}
}
