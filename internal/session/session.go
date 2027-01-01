// Package session holds everything about one PR review and saves it under
// <repo root>/.peak/sessions/<id>/.
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Dir is the name of peak's folder: ~/.peak (and, before, <repo>/.peak).
const Dir = ".peak"

// Home is where peak keeps everything: ~/.peak, or $PEAK_HOME.
func Home() string {
	if h := os.Getenv("PEAK_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, Dir)
}

// Root is the folder holding every review session: ~/.peak/sessions.
func Root() string { return filepath.Join(Home(), "sessions") }

// File review states.
const (
	Unreviewed = "unreviewed"
	Reviewed   = "reviewed"
	Watch      = "watch" // looked at, expected to change (waiting on the author)
)

// FileState is the reviewer's state for one file.
type FileState struct {
	State     string    `json:"state"`
	PatchHash string    `json:"patch_hash"` // fingerprint when the state was set
	UpdatedAt time.Time `json:"updated_at"`
	// WatchSHA is the PR's head commit when the file was watched: in Watch
	// its diff is from there to the latest ("since watched").
	WatchSHA string `json:"watch_sha,omitempty"`
}

// Scope is what the reviewer is focused on.
type Scope struct {
	Kind string `json:"kind"` // "pr", "dir", "file"
	Path string `json:"path"`
}

// Label renders the scope for chips.
func (s Scope) Label() string {
	switch s.Kind {
	case "dir":
		return "dir " + s.Path
	case "file":
		return "file " + s.Path
	}
	return "PR"
}

// Contains reports whether a file path is inside the scope.
func (s Scope) Contains(p string) bool {
	switch s.Kind {
	case "dir":
		return strings.HasPrefix(p, strings.TrimSuffix(s.Path, "/")+"/")
	case "file":
		return p == s.Path
	}
	return true
}

// Filters is the active noise filter.
type Filters struct {
	Presets    map[string]bool `json:"presets"`
	Globs      []string        `json:"globs"`
	ShowHidden bool            `json:"show_hidden"`
	Off        bool            `json:"off,omitempty"` // filters paused: every file is shown normally
}

// Ref points the agent at what the reviewer is looking at.
type Ref struct {
	Kind  string `json:"kind"` // "pr", "dir", "file", "comment"
	Path  string `json:"path,omitempty"`
	Start int    `json:"start,omitempty"` // first line (0 = whole file)
	End   int    `json:"end,omitempty"`   // last line
	Side  string `json:"side,omitempty"`  // RIGHT (new) or LEFT (old)
	// Comment is the review comment a "comment" ref is about (its id).
	Comment string `json:"comment,omitempty"`
}

// Label renders the reference like "@src/auth/login.go:12-20".
func (r Ref) Label() string {
	switch r.Kind {
	case "dir":
		return "@" + strings.TrimSuffix(r.Path, "/") + "/"
	case "file":
		l := "@" + r.Path
		if r.Start > 0 {
			if r.End > r.Start {
				l += fmt.Sprintf(":%d-%d", r.Start, r.End)
			} else {
				l += fmt.Sprintf(":%d", r.Start)
			}
			if r.Side == "LEFT" {
				l += " (old)"
			}
		}
		return l
	case "comment":
		return fmt.Sprintf("comment @%s:%d", r.Path, r.Start)
	}
	return "@PR"
}

// Comment lifecycle states.
const (
	CSuggested = "suggested"
	CEdited    = "edited"
	CApproved  = "approved" // queued for the next review submission
	CPosting   = "posting"
	CPosted    = "posted"
	CDismissed = "dismissed"
)

// Comment is a review comment attached to a file and line.
type Comment struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Line      int       `json:"line"`
	StartLine int       `json:"start_line,omitempty"`
	Side      string    `json:"side"` // RIGHT (new) or LEFT (old)
	Body      string    `json:"body"`
	Original  string    `json:"original,omitempty"` // agent's first draft
	Proposed  string    `json:"proposed,omitempty"` // pending rewrite awaiting accept/reject
	Rewriting bool      `json:"rewriting,omitempty"`
	Severity  string    `json:"severity,omitempty"`
	Status    string    `json:"status"`
	Source    string    `json:"source"` // review, chat, manual
	TurnID    string    `json:"turn_id,omitempty"`
	URL       string    `json:"url,omitempty"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Active reports whether the comment is still in play (not dismissed).
func (c *Comment) Active() bool { return c.Status != CDismissed }

// Turn statuses.
const (
	TQueued    = "queued"
	TRunning   = "running"
	TDone      = "done"
	TError     = "error"
	TCancelled = "cancelled"
)

// Turn kinds.
const (
	KReview   = "review"   // first turn: overview + review.md pass
	KChat     = "chat"     // a question from the reviewer
	KComments = "comments" // turn an answer into comment suggestions
	KRewrite  = "rewrite"  // rewrite a comment
)

// Turn is one message from the reviewer and the agent's reply, in the
// single review conversation.
type Turn struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Ref      *Ref   `json:"ref,omitempty"`
	Question string `json:"question"`
	// Title names a quick ask ("How it works?"): the chat shows it instead
	// of the prompt it sent.
	Title      string    `json:"title,omitempty"`
	Answer     string    `json:"answer"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	Activity   string    `json:"-"`
	TargetID   string    `json:"target_id,omitempty"` // comment (rewrite) or turn (comments)
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	// Interrupted: the tool closed while this was running or waiting; it
	// is queued again when the session is reopened.
	Interrupted bool `json:"-"`
}

// Chat is the one conversation with the agent for this review.
type Chat struct {
	// SessionID is the agent CLI's own session id, used to resume it so
	// every message continues the same conversation.
	SessionID string  `json:"session_id"`
	Turns     []*Turn `json:"turns"`
	// After a refresh: the head commit the agent last saw and the files
	// that changed since. They go with the next message, then are cleared.
	KnownHead  string   `json:"known_head,omitempty"`
	StalePaths []string `json:"stale_paths,omitempty"`
}

// Session is one PR review.
type Session struct {
	ID           string `json:"id"`
	Repo         string `json:"repo"` // owner/name
	RepoPath     string `json:"repo_path"`
	Number       int    `json:"number"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Body         string `json:"body"`
	Author       string `json:"author"`
	BaseRef      string `json:"base_ref"`
	HeadRef      string `json:"head_ref"`
	BaseSHA      string `json:"base_sha"`
	HeadSHA      string `json:"head_sha"`
	ReviewMDPath string `json:"review_md_path"`
	ReviewMD     string `json:"review_md"`
	Agent        string `json:"agent"`
	RepoAccess   bool   `json:"repo_access"`
	// OpeningReview: on start, the agent writes a summary and runs
	// review.md as the chat's first message.
	OpeningReview bool `json:"opening_review,omitempty"`
	// AssistOff: no Summary in the background for this review (chosen when
	// it was started). Older sessions have it off, so they get one.
	AssistOff  bool      `json:"assist_off,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	LastOpened time.Time `json:"last_opened"`

	Files map[string]*FileState `json:"files"`
	// Updated lists files that changed in a new push since they were
	// marked: Reviewed ones are back in To review, Watch ones stay in Watch
	// (showing what changed since watched). Tagged until marked again.
	Updated map[string]bool `json:"updated,omitempty"`
	// FullDiff lists Watch files switched (t) to the full PR diff instead
	// of the changes since watched.
	FullDiff map[string]bool `json:"full_diff,omitempty"`
	// SeenHead is the PR's head the last time this session was open: the
	// Commits page marks the commits after it as new.
	SeenHead string `json:"seen_head,omitempty"`
	// Range is the commits chosen on the Commits page (nil: the whole PR).
	Range        *Range          `json:"range,omitempty"`
	Filters      Filters         `json:"filters"`
	Scopes       []Scope         `json:"scopes"` // focus stack, last is current
	Layout       string          `json:"layout"` // "", "split", "unified"
	Folded       map[string]bool `json:"folded"` // explicit per-file fold overrides
	HideReviewed bool            `json:"hide_reviewed"`
	CursorFile   string          `json:"cursor_file"`
	UI           UI              `json:"ui"`

	Comments []*Comment `json:"comments"`
	Chat     Chat       `json:"chat"`

	// Progress snapshot for the session picker.
	ProgressDone  int `json:"progress_done"`
	ProgressTotal int `json:"progress_total"`

	NextID int `json:"next_id"`

	dir string
	mu  sync.Mutex
	// saved: the folder was made (a first save, or loaded from disk); a
	// later save never makes it again, so a deleted session stays deleted.
	saved bool
	lock  string // this window's lock token, once it holds the session
	gone  error  // ErrDeleted or ErrTaken: nothing more is saved
}

// Scope returns the current focus scope.
func (s *Session) Scope() Scope {
	if len(s.Scopes) == 0 {
		return Scope{Kind: "pr"}
	}
	return s.Scopes[len(s.Scopes)-1]
}

// NewID returns a short id unique within the session.
func (s *Session) NewID(prefix string) string {
	s.NextID++
	return fmt.Sprintf("%s%d", prefix, s.NextID)
}

// State returns the review state for a path.
func (s *Session) State(path string) string {
	if fs, ok := s.Files[path]; ok && (fs.State == Reviewed || fs.State == Watch) {
		return fs.State
	}
	return Unreviewed
}

// SetState sets a file's review state.
func (s *Session) SetState(path, state, hash string) {
	if state != Unreviewed {
		delete(s.Updated, path)
	}
	if s.Files == nil {
		s.Files = map[string]*FileState{}
	}
	if state == Unreviewed {
		delete(s.Files, path)
		return
	}
	s.Files[path] = &FileState{State: state, PatchHash: hash, UpdatedAt: time.Now()}
}

// CommentCount returns the number of active comments on a path.
func (s *Session) CommentCount(path string) int {
	n := 0
	for _, c := range s.Comments {
		if c.Path == path && c.Active() {
			n++
		}
	}
	return n
}

// Turn finds a turn by id.
func (s *Session) Turn(id string) *Turn {
	for _, t := range s.Chat.Turns {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// FirstReview returns the opening overview/review.md turn, if any.
func (s *Session) FirstReview() *Turn {
	for _, t := range s.Chat.Turns {
		if t.Kind == KReview {
			return t
		}
	}
	return nil
}

// Comment finds a comment by id.
func (s *Session) Comment(id string) *Comment {
	for _, c := range s.Comments {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Path returns the session directory.
func (s *Session) Path() string { return s.dir }

// DiffPath is where the cached PR diff lives.
func (s *Session) DiffPath() string { return filepath.Join(s.dir, "pr.diff") }

// PRStatus is the PR's state on GitHub as last seen by the session list.
// It lives in its own file (status.json) so the list never rewrites a
// session another peak might have open.
type PRStatus struct {
	State     string    `json:"state"`    // OPEN, CLOSED, MERGED
	Draft     bool      `json:"draft"`    //
	Decision  string    `json:"decision"` // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, ""
	Head      string    `json:"head"`     // head commit on GitHub
	CIPassed  int       `json:"ci_passed"`
	CIFailed  int       `json:"ci_failed"`
	CIRunning int       `json:"ci_running"`
	CheckedAt time.Time `json:"checked_at"`
}

func (s *Session) statusPath() string { return filepath.Join(s.dir, "status.json") }

// LoadStatus returns the last saved PR status, or nil.
func (s *Session) LoadStatus() *PRStatus {
	b, err := os.ReadFile(s.statusPath())
	if err != nil {
		return nil
	}
	var st PRStatus
	if json.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

// SaveStatus stores the PR status for next time.
func (s *Session) SaveStatus(st PRStatus) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(s.statusPath(), b, 0o644)
}

// UI is how you left the screen: which panels were open, which tab, where
// the focus was, and the folders folded in Explore.
type UI struct {
	Saved     bool     `json:"saved,omitempty"` // false: never stored, use defaults
	Explorer  bool     `json:"explorer"`
	Agent     bool     `json:"agent"`
	Tab       string   `json:"tab,omitempty"`   // "agent" or "comments"
	Focus     string   `json:"focus,omitempty"` // "explore", "diff" or "agent"
	View      string   `json:"view,omitempty"`  // "summary" or "diff"
	Maximized bool     `json:"maximized,omitempty"`
	Collapsed []string `json:"collapsed,omitempty"` // folded folders in Explore
	Order     bool     `json:"order,omitempty"`     // Explore shows the review order, not folders
}

// HeadDir is peak's own checkout of the PR branch, where the agent runs.
func (s *Session) HeadDir() string { return filepath.Join(s.dir, "head") }

// BaseDir is peak's own checkout of the branch the PR targets.
func (s *Session) BaseDir() string { return filepath.Join(s.dir, "base") }

// Save writes the session atomically.
func (s *Session) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	s.saved = true
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".session-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	return os.Rename(tmp.Name(), filepath.Join(s.dir, "session.json"))
}

// SaveDiff caches the raw PR diff.
func (s *Session) SaveDiff(diff string) error {
	if err := s.writable(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.DiffPath(), []byte(diff), 0o644)
}

// LoadDiff reads the cached PR diff.
func (s *Session) LoadDiff() (string, error) {
	b, err := os.ReadFile(s.DiffPath())
	return string(b), err
}

// New creates a session in the repo.
func New(repoPath, repo string, number int) *Session {
	id := fmt.Sprintf("%s-%s-%d", strings.ReplaceAll(repo, "/", "-"), "pr", number)
	now := time.Now()
	return &Session{
		ID: id, Repo: repo, RepoPath: repoPath, Number: number,
		CreatedAt: now, LastOpened: now,
		Files:   map[string]*FileState{},
		Folded:  map[string]bool{},
		Filters: Filters{Presets: map[string]bool{}},
		dir:     filepath.Join(Root(), id),
	}
}

// Exists reports whether a session with this id already exists.
func Exists(id string) bool {
	_, err := os.Stat(filepath.Join(Root(), id, "session.json"))
	return err == nil
}

// Load reads a session from its directory.
func Load(dir string) (*Session, error) {
	data, err := os.ReadFile(filepath.Join(dir, "session.json"))
	if err != nil {
		return nil, err
	}
	s := &Session{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	s.dir, s.saved = dir, true
	if s.Files == nil {
		s.Files = map[string]*FileState{}
	}
	if s.Folded == nil {
		s.Folded = map[string]bool{}
	}
	if s.Filters.Presets == nil {
		s.Filters.Presets = map[string]bool{}
	}
	for _, c := range s.Comments {
		c.Rewriting = false
		if c.Status == CPosting {
			// Unknown outcome; keep it approved but flag it so it is checked
			// before resubmitting.
			c.Status = CApproved
			c.Error = "posting was interrupted; check the PR before submitting again"
		}
	}
	// Anything running or waiting when the tool closed runs again.
	for _, t := range s.Chat.Turns {
		if t.Status == TRunning || t.Status == TQueued {
			t.Status, t.Answer, t.Error = TQueued, "", ""
			t.Interrupted = true
			if t.Kind == KRewrite {
				if c := s.Comment(t.TargetID); c != nil {
					c.Rewriting = true
				}
			}
		}
	}
	return s, nil
}

// List returns the sessions for a repo (by its GitHub name, or failing
// that its local path), most recently opened first.
func List(repo, repoPath string) ([]*Session, error) {
	root := Root()
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Session
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		s, err := Load(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		if !(repo != "" && strings.EqualFold(s.Repo, repo)) && s.RepoPath != repoPath {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastOpened.After(out[j].LastOpened) })
	return out, nil
}

// Delete removes a session from disk.
func Delete(s *Session) error {
	if s.dir == "" || filepath.Dir(s.dir) != Root() {
		return fmt.Errorf("refusing to delete %q", s.dir)
	}
	return os.RemoveAll(s.dir)
}

// Range is a way of looking at part of the PR: the changes from a commit
// on (the commit and everything after it), only that commit's own changes,
// or (After) the changes after it, not including it: "since your last
// review".
type Range struct {
	Commit string `json:"commit"`
	Parent string `json:"parent,omitempty"` // Commit's first parent
	Only   bool   `json:"only,omitempty"`
	After  bool   `json:"after,omitempty"`
	Title  string `json:"title,omitempty"` // the commit's subject, for labels
}

// FromTo are the two commits the range compares, given the PR's head.
func (r *Range) FromTo(head string) (string, string) {
	parent := r.Parent
	if parent == "" {
		parent = r.Commit // no parent known: what comes after it
	}
	switch {
	case r.Only:
		return parent, r.Commit
	case r.After:
		return r.Commit, head
	}
	return parent, head
}
