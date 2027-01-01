package ui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/update"
	"github.com/strikeraryu/peak/internal/version"
	"github.com/strikeraryu/peak/internal/whatsnew"
)

// App switches between the session picker and the review screen.
type App struct {
	cfg    *config.Config
	opts   Options
	picker *pickerModel
	review *reviewModel
	news   *newsBox // What's New after an update, until closed
	width  int
	height int
}

// NewApp builds the root model.
func NewApp(cfg *config.Config, opts Options) *App {
	a := &App{cfg: cfg, opts: opts, picker: newPicker(cfg, opts)}
	if whatsnew.NewUser() {
		a.news = &newsBox{welcome: whatsnew.Welcome()} // first time: the basics, not a changelog
	} else if es := whatsnew.Pending(); len(es) > 0 {
		a.news = &newsBox{entries: es}
	}
	if checkUpdates(cfg) {
		a.picker.setLatest(update.Known()) // from the last check: no waiting
	}
	return a
}

// checkUpdates: release builds look for new versions unless turned off.
// Dev builds never do.
func checkUpdates(cfg *config.Config) bool {
	return cfg.UpdateCheck && whatsnew.Release(version.Current())
}

// updateFoundMsg is the latest release, from the background check.
type updateFoundMsg struct{ tag string }

// lookForUpdate asks GitHub for the latest release, at most once a day, in
// the background. Offline or failing, it says nothing.
func (a *App) lookForUpdate() tea.Cmd {
	if !checkUpdates(a.cfg) || !update.Due(time.Now()) {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tag, err := update.Check(ctx, time.Now())
		if err != nil {
			return nil
		}
		return updateFoundMsg{tag}
	}
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	if a.opts.PR != "" && a.picker.repoRoot != "" {
		return tea.Batch(a.picker.submit(), a.lookForUpdate())
	}
	return tea.Batch(a.picker.refreshStatuses(), a.lookForUpdate())
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := extendedKey(msg); ok {
		msg = k // shift+enter and friends, reported as modified keys
	}
	if k, ok := msg.(tea.KeyMsg); ok && a.news != nil && k.String() != "ctrl+c" {
		if a.news.key(k) {
			a.news = nil
		}
		return a, nil
	}
	switch msg := msg.(type) {
	case updateFoundMsg:
		a.picker.setLatest(msg.tag)
		return a, nil
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.picker.width, a.picker.height = msg.Width, msg.Height
		if a.review != nil {
			a.review.resize(msg.Width, msg.Height)
		}
		return a, nil
	case sessionReadyMsg:
		if !msg.takeover && msg.sess.OpenElsewhere() {
			a.picker.askTakeover(msg) // open here? the other window stops saving
			return a, nil
		}
		if err := msg.sess.Lock(); err != nil && msg.warn == "" {
			msg.warn = "couldn't mark the session as open here: " + err.Error()
		}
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
		} else if msg.isNew && r.assistOn() {
			r.flash("explorer and diffs are ready · Assist is reading the PR in the background")
		} else if msg.isNew {
			r.flash("explorer and diffs are ready · ask the agent anything in the chat")
		}
		a.review = r
		a.picker.mode = pmList
		return a, r.init(msg.isNew)
	}
	if a.review != nil {
		cmd := a.review.update(msg)
		cmd = tea.Batch(cmd, a.review.buddySync())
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
			return a, a.picker.refreshStatuses()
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
	a.review.assistStop()
	a.review.save()
	a.review.sess.Unlock()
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
	if a.news != nil {
		// What's New is shown on its own; the screen behind it comes after.
		lines = make([]string, a.height)
		box := a.news.view(a.width, a.height)
		bw := 0
		for _, l := range box {
			bw = max(bw, width(l))
		}
		lines = placeOver(lines, box, max((a.width-bw)/2, 0), max((a.height-len(box))/2, 0))
	}
	if len(lines) > a.height {
		lines = lines[:a.height]
	}
	return strings.Join(lines, "\n")
}
