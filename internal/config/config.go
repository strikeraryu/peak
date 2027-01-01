// Package config loads the user's peak configuration from
// ~/.config/peak/config.toml (or $PEAK_CONFIG).
package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the user-level configuration.
type Config struct {
	DefaultAgent    string   `toml:"default_agent"`     // "claude" or "codex"
	DefaultReviewMD string   `toml:"default_review_md"` // pre-filled in the new-session form
	RepoAccess      bool     `toml:"repo_access"`       // let the agent read the local repo
	Layout          string   `toml:"layout"`            // "auto", "split", "unified"
	AgentPanelWidth int      `toml:"agent_panel_width"` // percent of the terminal width
	ExplorerWidth   int      `toml:"explorer_width"`    // columns
	FoldReviewed    bool     `toml:"fold_reviewed"`     // fold diffs in the Reviewed section
	ScrollLines     int      `toml:"scroll_lines"`      // lines per mouse-wheel tick
	Theme           string   `toml:"theme"`             // chroma style name
	DiffBudgetChars int      `toml:"diff_budget_chars"` // max diff characters sent per prompt
	ClaudeModel     string   `toml:"claude_model"`      // empty = peak's default; "default" = the CLI's own
	ClaudeEffort    string   `toml:"claude_effort"`     // low, medium, high, xhigh, max; "default" = the CLI's own
	CodexModel      string   `toml:"codex_model"`
	CodexEffort     string   `toml:"codex_effort"` // model_reasoning_effort
	ClaudeArgs      []string `toml:"claude_args"`
	AllowTools      []string `toml:"allow_tools"` // more Claude permission rules, e.g. "Bash(npm test:*)"
	CodexArgs       []string `toml:"codex_args"`
	ClipboardCmd    string   `toml:"clipboard_cmd"` // overrides clipboard detection
	UpdateCheck     bool     `toml:"update_check"`  // look for a new peak release once a day
	WrapLines       bool     `toml:"wrap_lines"`    // wrap long diff lines (false: cut at the edge)
	// Assist: make the Summary (each file's note and review, the PR's
	// brief and review order) in the background. false: never.
	Assist bool `toml:"assist"`
	// Buddy: Peeker, the small head in the top right corner that shows
	// what peak is doing. false: hide it.
	Buddy bool `toml:"buddy"`

	// QuickQuestions replace the built-in quick asks (1, 2, 3 in the Assist
	// box) when set: [[quick_question]] name = "…" prompt = "…".
	QuickQuestions []QuickQuestion `toml:"quick_question"`

	// Filter presets switched on in new sessions.
	DefaultPresets []string `toml:"default_presets"`

	// Per-repo settings keyed by "owner/name".
	Repos map[string]RepoConfig `toml:"repos"`

	// Keybinding overrides: action name -> list of keys.
	Keys map[string][]string `toml:"keys"`

	path string
}

// QuickQuestion is one quick ask: its name in the hint line and the
// question sent. peak adds what you're looking at around it.
type QuickQuestion struct {
	Name   string `toml:"name"`
	Prompt string `toml:"prompt"`
}

// RepoConfig holds per-repository settings.
type RepoConfig struct {
	Path        string   `toml:"path"`
	FilterGlobs []string `toml:"filter_globs"`
	ReviewMD    string   `toml:"review_md"`
}

// Models peak uses unless the config says otherwise.
const (
	DefaultClaudeModel  = "claude-opus-5-5"
	DefaultClaudeEffort = "default"
	DefaultCodexModel   = "gpt-6.2-sol"
	DefaultCodexEffort  = "medium"
)

// orDefault fills an empty setting with peak's default and turns "default"
// into "" (meaning: don't pass anything, let the CLI decide).
func orDefault(v, def string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		v = def
	}
	if v == "default" {
		return ""
	}
	return v
}

// Agent returns the model and effort to pass to the given agent CLI; empty
// means the CLI's own default.
func (c *Config) Agent(agent string) (model, effort string) {
	if agent == "codex" {
		return orDefault(c.CodexModel, DefaultCodexModel), orDefault(c.CodexEffort, DefaultCodexEffort)
	}
	return orDefault(c.ClaudeModel, DefaultClaudeModel), orDefault(c.ClaudeEffort, DefaultClaudeEffort)
}

// Default returns the built-in configuration.
func Default() *Config {
	return &Config{
		DefaultAgent:    "codex",
		UpdateCheck:     true,
		WrapLines:       true,
		Assist:          true,
		Buddy:           true,
		RepoAccess:      true,
		Layout:          "auto",
		AgentPanelWidth: 34,
		ExplorerWidth:   34,
		FoldReviewed:    true,
		ScrollLines:     2,
		Theme:           "monokai",
		DiffBudgetChars: 160000,
		ClaudeModel:     DefaultClaudeModel,
		ClaudeEffort:    DefaultClaudeEffort,
		CodexModel:      DefaultCodexModel,
		CodexEffort:     DefaultCodexEffort,
		DefaultPresets:  []string{"tests", "lockfiles", "generated", "snapshots", "vendored"},
		Repos:           map[string]RepoConfig{},
		Keys:            map[string][]string{},
	}
}

// Path returns the config file location, the first that applies:
//
//  1. $PEAK_CONFIG
//  2. ~/.config/peak/config.toml (or $XDG_CONFIG_HOME/peak), if it exists,
//     e.g. linked from a dotfiles repo
//  3. ~/.peak/config.toml (or $PEAK_HOME/config.toml), the default
func Path() string {
	if p := os.Getenv("PEAK_CONFIG"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	if p := filepath.Join(dir, "peak", "config.toml"); exists(p) {
		return p
	}
	home := os.Getenv("PEAK_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".peak")
	}
	return filepath.Join(home, "config.toml")
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Load reads the config file, falling back to defaults for missing values.
func Load() (*Config, error) {
	c := Default()
	c.path = Path()
	data, err := os.ReadFile(c.path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(data), c); err != nil {
		return c, err
	}
	if c.ScrollLines <= 0 {
		c.ScrollLines = 2
	}
	if c.AgentPanelWidth < 15 || c.AgentPanelWidth > 70 {
		c.AgentPanelWidth = 34
	}
	if c.ExplorerWidth < 16 {
		c.ExplorerWidth = 34
	}
	if c.Repos == nil {
		c.Repos = map[string]RepoConfig{}
	}
	if c.Keys == nil {
		c.Keys = map[string][]string{}
	}
	if c.DiffBudgetChars <= 0 {
		c.DiffBudgetChars = 160000
	}
	return c, nil
}

// Save writes the config back to disk.
func (c *Config) Save() error {
	if c.path == "" {
		c.path = Path()
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.path), ".config-*.toml")
	if err != nil {
		return err
	}
	if err := toml.NewEncoder(f).Encode(c); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	f.Close()
	return os.Rename(f.Name(), c.path)
}

// Repo returns the settings for a repo, creating an empty entry if needed.
func (c *Config) Repo(name string) RepoConfig {
	return c.Repos[name]
}

// SetRepo stores settings for a repo.
func (c *Config) SetRepo(name string, rc RepoConfig) {
	if c.Repos == nil {
		c.Repos = map[string]RepoConfig{}
	}
	c.Repos[name] = rc
}
