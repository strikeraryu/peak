package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Assist is what the background agent made for a review: the PR's summary
// and, per file, a short note and the findings of its review. It's kept in
// assist.json next to the session, so saving the session stays fast.
//
// Each file's parts remember the fingerprint of the file's diff they were
// made for (diff.File.Hash), so a push only remakes the files it changed.
type Assist struct {
	PR    *AssistPR              `json:"pr,omitempty"`
	Files map[string]*AssistFile `json:"files,omitempty"`
	// MinorSummary sums up every minor finding in a line or two.
	MinorSummary string `json:"minor_summary,omitempty"`
	MinorFor     string `json:"minor_for,omitempty"` // the findings it sums up (a fingerprint)
	// Folders are folder summaries, made when the Assist box is opened on one.
	Folders map[string]*AssistFolder `json:"folders,omitempty"`
	// Error is the last failure, shown until a run succeeds again.
	Error string `json:"error,omitempty"`
}

// AssistPR is the PR level: what it does, the order to read it in, and the
// repo's own standards found in its docs.
type AssistPR struct {
	Brief     string           `json:"brief"`
	Matches   string           `json:"matches,omitempty"`
	Order     []AssistStep     `json:"order,omitempty"`
	Skim      []AssistSkim     `json:"skim,omitempty"`
	Standards []AssistStandard `json:"standards,omitempty"`
	// For is the head commit and file list it was made for.
	Head  string    `json:"head"`
	Paths string    `json:"paths"` // fingerprint of the PR's file list
	Made  time.Time `json:"made"`
}

type AssistStep struct {
	Title string   `json:"title"`
	About string   `json:"about,omitempty"` // what this part of the flow does, one line
	Files []string `json:"files"`
}

type AssistSkim struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type AssistStandard struct {
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

// AssistFile is one file's note and review. The note and the review are
// made by separate runs (the note first, it's quick), so each keeps the
// fingerprint it was made for.
type AssistFile struct {
	Does    string    `json:"does,omitempty"`
	Change  string    `json:"change,omitempty"`
	NoteFor string    `json:"note_for,omitempty"`
	NoteAt  time.Time `json:"note_at,omitempty"`

	Findings     []*Finding `json:"findings,omitempty"`
	MinorSummary string     `json:"minor_summary,omitempty"`
	ReviewFor    string     `json:"review_for,omitempty"`
	ReviewAt     time.Time  `json:"review_at,omitempty"`
}

// AssistFolder sums up a folder from its files' notes. For fingerprints
// the files and diffs it was made for, so it's remade when they change.
type AssistFolder struct {
	Does   string    `json:"does,omitempty"`
	Change string    `json:"change,omitempty"`
	For    string    `json:"for,omitempty"`
	At     time.Time `json:"at,omitempty"`
}

// Finding is one thing the review found.
type Finding struct {
	ID       string `json:"id"`
	Line     int    `json:"line,omitempty"` // 0: about the whole file
	Side     string `json:"side,omitempty"` // RIGHT or LEFT
	Severity string `json:"severity"`       // blocker, major, minor
	Text     string `json:"text"`
	// Status: "" (open), "dismissed" or "commented" (turned into a comment).
	Status string `json:"status,omitempty"`
	// CommentID: blockers and majors are suggested comments; this is the one.
	CommentID string `json:"comment_id,omitempty"`
}

// Major reports whether a finding is shown in full (blocker or major).
func (f *Finding) Major() bool { return f.Severity == "blocker" || f.Severity == "major" }

// Open reports whether a finding is still to deal with.
func (f *Finding) Open() bool { return f.Status == "" }

// Part states for a file's note or review.
type PartState int

const (
	PartMissing  PartState = iota // never made
	PartReady                     // made for the file's diff as it is now
	PartOutdated                  // made for an older version of the diff
)

func partState(madeFor, now string) PartState {
	switch {
	case madeFor == "":
		return PartMissing
	case madeFor == now:
		return PartReady
	}
	return PartOutdated
}

// NoteState is the state of a file's note for its diff's fingerprint now.
func (a *Assist) NoteState(path, hash string) PartState {
	if f := a.Files[path]; f != nil {
		return partState(f.NoteFor, hash)
	}
	return PartMissing
}

// ReviewState is the state of a file's review for its diff's fingerprint now.
func (a *Assist) ReviewState(path, hash string) PartState {
	if f := a.Files[path]; f != nil {
		return partState(f.ReviewFor, hash)
	}
	return PartMissing
}

// File returns a file's entry, creating it.
func (a *Assist) File(path string) *AssistFile {
	if a.Files == nil {
		a.Files = map[string]*AssistFile{}
	}
	f := a.Files[path]
	if f == nil {
		f = &AssistFile{}
		a.Files[path] = f
	}
	return f
}

// Finding looks a finding up by id.
func (a *Assist) Finding(id string) (string, *Finding) {
	for p, f := range a.Files {
		for _, x := range f.Findings {
			if x.ID == id {
				return p, x
			}
		}
	}
	return "", nil
}

// Keep drops files no longer in the PR.
func (a *Assist) Keep(paths map[string]bool) {
	for p := range a.Files {
		if !paths[p] {
			delete(a.Files, p)
		}
	}
}

// PathsKey fingerprints a PR's file list, so the PR level is remade when
// files are added or removed.
func PathsKey(paths []string) string {
	return strings.Join(paths, "\n")
}

// AssistPath is where a session's Assist data lives.
func (s *Session) AssistPath() string { return filepath.Join(s.dir, "assist.json") }

// AssistMDPath is a readable copy of it, for the chat agent to read.
func (s *Session) AssistMDPath() string { return filepath.Join(s.dir, "assist.md") }

// LoadAssist reads the session's Assist data; a missing file is empty
// (a session from an older peak, or a new one).
func (s *Session) LoadAssist() *Assist {
	a := &Assist{}
	if b, err := os.ReadFile(s.AssistPath()); err == nil {
		_ = json.Unmarshal(b, a)
	}
	return a
}

// SaveAssist writes it atomically.
func (s *Session) SaveAssist(a *Assist) error {
	if s.dir == "" {
		return nil
	}
	if err := s.writable(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.dir, s.AssistPath(), data)
}

// SaveAssistMD writes the readable copy.
func (s *Session) SaveAssistMD(text string) error {
	if s.dir == "" {
		return nil
	}
	if err := s.writable(); err != nil {
		return err
	}
	return writeAtomic(s.dir, s.AssistMDPath(), []byte(text))
}

func writeAtomic(dir, path string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	return os.Rename(tmp.Name(), path)
}
