// Command peak is a keyboard-driven terminal tool for reviewing GitHub pull
// requests with an AI agent.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"peak/internal/config"
	"peak/internal/gh"
	"peak/internal/ui"
)

func main() {
	var opts ui.Options
	flag.StringVar(&opts.ReviewMD, "review", "", "path to your review.md")
	flag.StringVar(&opts.ReviewMD, "r", "", "path to your review.md (shorthand)")
	flag.StringVar(&opts.Agent, "agent", "", "agent to use: claude or codex")
	flag.StringVar(&opts.Agent, "a", "", "agent (shorthand)")
	flag.StringVar(&opts.Dir, "C", "", "run as if started in this directory")
	noMouse := flag.Bool("no-mouse", false, "disable mouse support")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: peak [flags] [PR link | owner/repo#N | N]\n\nRun it inside the repo you are reviewing.\n\nFlags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nConfig: %s\n", config.Path())
	}
	flag.Parse()
	if flag.NArg() > 0 {
		opts.PR = flag.Arg(0)
	}
	if opts.Agent != "" && opts.Agent != "claude" && opts.Agent != "codex" {
		fmt.Fprintln(os.Stderr, "peak: --agent must be claude or codex")
		os.Exit(2)
	}
	if missing := gh.CheckDeps(); len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "peak: missing required tools: %v\n", missing)
		os.Exit(1)
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "peak: config %s: %v\n", config.Path(), err)
		os.Exit(1)
	}

	app := ui.NewApp(cfg, opts)
	popts := []tea.ProgramOption{tea.WithAltScreen()}
	if !*noMouse {
		popts = append(popts, tea.WithMouseCellMotion())
	}
	p := tea.NewProgram(app, popts...)
	ui.SetProgram(p)
	_, runErr := p.Run()
	app.Shutdown()
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "peak:", runErr)
		os.Exit(1)
	}
}
