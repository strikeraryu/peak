package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/config"
)

// App switches between the session picker and the review screen.
type App struct {
	cfg    *config.Config
	opts   Options
	picker *pickerModel
	review *reviewModel
	width  int
	height int
}

// NewApp builds the root model.
func NewApp(cfg *config.Config, opts Options) *App {
	return &App{cfg: cfg, opts: opts, picker: newPicker(cfg, opts)}
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	if a.opts.PR != "" && a.picker.repoRoot != "" {
		return a.picker.submit()
	}
	return nil
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := extendedKey(msg); ok {
		msg = k // shift+enter and friends, reported as modified keys
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.picker.width, a.picker.height = msg.Width, msg.Height
		if a.review != nil {
			a.review.resize(msg.Width, msg.Height)
		}
		return a, nil
	case sessionReadyMsg:
		if msg.isNew {
			// Remember the repo and its review.md for next time.
			rc := a.cfg.Repo(msg.sess.Repo)
			rc.Path = msg.sess.RepoPath
			if msg.sess.ReviewMDPath != "" {
				rc.ReviewMD = msg.sess.ReviewMDPath
			}
			a.cfg.SetRepo(msg.sess.Repo, rc)
			_ = a.cfg.Save()
		}
		r := newReviewModel(a.cfg, msg.sess, msg.files, msg.isNew)
		r.resize(a.width, a.height)
		if msg.sess.CursorFile != "" {
			if fi := r.fileIndex(msg.sess.CursorFile); fi >= 0 {
				if row := r.rowOfFile(fi); row >= 0 {
					r.cursor, r.top = row, row
					r.ensureVisible()
				}
			}
		}
		r.syncExplorer()
		if msg.warn != "" {
			r.flashErr(msg.warn)
		} else if msg.isNew {
			r.flash("explorer and diffs are ready · the agent is reading the PR in the background")
		}
		a.review = r
		a.picker.mode = pmList
		return a, r.init(msg.isNew)
	}
	if a.review != nil {
		cmd := a.review.update(msg)
		if fi := a.review.cursorFile(); fi >= 0 {
			a.review.sess.CursorFile = a.review.files[fi].Path()
		}
		switch a.review.exit {
		case exitQuit:
			a.shutdown()
			return a, tea.Quit
		case exitPicker:
			a.shutdown()
			a.review = nil
			a.picker.reload()
			a.picker.mode = pmList
			return a, nil
		}
		return a, cmd
	}
	return a, a.picker.update(msg)
}

// shutdown cancels running agent processes and saves.
func (a *App) shutdown() {
	if a.review == nil {
		return
	}
	if r := a.review.run; r != nil && r.cancel != nil {
		r.cancel()
	}
	a.review.save()
}

// Shutdown is called after the program exits (e.g. on a signal).
func (a *App) Shutdown() { a.shutdown() }

// View implements tea.Model.
func (a *App) View() string {
	if a.width == 0 {
		return ""
	}
	var lines []string
	if a.review != nil {
		lines = a.review.viewLines()
	} else {
		lines = a.picker.view()
	}
	if len(lines) > a.height {
		lines = lines[:a.height]
	}
	return strings.Join(lines, "\n")
}
