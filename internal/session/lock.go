package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// One peak window owns a session at a time. The owner keeps a lock file in
// the session's folder; another window that opens the session takes the
// lock over, and the first one stops saving when it sees that, so the two
// never overwrite each other's work.

var (
	// ErrDeleted: the session's folder was removed (deleted in another window).
	ErrDeleted = errors.New("this session was deleted")
	// ErrTaken: another peak window opened the session and owns it now.
	ErrTaken = errors.New("this session is open in another window")
)

type lockFile struct {
	PID      int       `json:"pid"`
	Token    string    `json:"token"`
	At       time.Time `json:"at"`
	Released bool      `json:"released,omitempty"`
}

func (s *Session) lockPath() string { return filepath.Join(s.dir, "lock") }

func readLock(dir string) *lockFile {
	b, err := os.ReadFile(filepath.Join(dir, "lock"))
	if err != nil {
		return nil
	}
	l := &lockFile{}
	if json.Unmarshal(b, l) != nil {
		return nil
	}
	return l
}

// alive reports whether a process is running (a crashed peak leaves its
// lock behind; that lock doesn't count).
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// OpenElsewhere reports whether another running peak window has the
// session open.
func (s *Session) OpenElsewhere() bool {
	l := readLock(s.dir)
	return l != nil && !l.Released && l.Token != s.lock && alive(l.PID)
}

// Lock makes this window the session's owner, taking it over from another
// window if one has it.
func (s *Session) Lock() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		s.lock = hex.EncodeToString(b)
	}
	s.gone = nil
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return s.writeLock(false)
}

// Unlock lets go of the session when this window closes it. The lock is
// marked released rather than removed, so a window that was taken over
// still sees it isn't the owner.
func (s *Session) Unlock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == "" {
		return
	}
	if l := readLock(s.dir); l != nil && l.Token == s.lock {
		_ = s.writeLock(true)
	}
}

func (s *Session) writeLock(released bool) error {
	b, err := json.Marshal(lockFile{PID: os.Getpid(), Token: s.lock, At: time.Now(), Released: released})
	if err != nil {
		return err
	}
	return writeAtomic(s.dir, s.lockPath(), b)
}

// Gone is why this window can't save the session any more (nil while it can).
func (s *Session) Gone() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writable()
}

// writable checks, before a save, that the session is still this window's:
// its folder is there (once made) and, if this window locked it, no other
// window has taken it over. Callers hold s.mu, or are the window's own saves.
func (s *Session) writable() error {
	if s.gone != nil {
		return s.gone
	}
	if s.dir == "" {
		return nil
	}
	if s.saved {
		if _, err := os.Stat(s.dir); errors.Is(err, os.ErrNotExist) {
			s.gone = ErrDeleted
			return s.gone
		}
	}
	if s.lock != "" {
		if l := readLock(s.dir); l != nil && l.Token != s.lock {
			s.gone = ErrTaken
			return s.gone
		}
	}
	return nil
}
