// Command peak is a keyboard-driven terminal tool for reviewing GitHub pull
// requests with an AI agent.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/strikeraryu/peak/internal/config"
	"github.com/strikeraryu/peak/internal/gh"
	"github.com/strikeraryu/peak/internal/ui"
	"github.com/strikeraryu/peak/internal/update"
	"github.com/strikeraryu/peak/internal/version"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update":
			os.Exit(runUpdate(os.Args[2:]))
		case "version", "--version", "-version", "-v":
			fmt.Println(version.String())
			return
		}
	}
	var opts ui.Options
	flag.StringVar(&opts.ReviewMD, "review", "", "path to your review.md")
	flag.StringVar(&opts.ReviewMD, "r", "", "path to your review.md (shorthand)")
	flag.StringVar(&opts.Agent, "agent", "", "agent to use: claude or codex")
	flag.StringVar(&opts.Agent, "a", "", "agent (shorthand)")
	flag.StringVar(&opts.Dir, "C", "", "run as if started in this directory")
	flag.BoolVar(&opts.Summary, "summary", false, "new session: let Assist read the PR in the background (on unless assist = false in the config)")
	noMouse := flag.Bool("no-mouse", false, "disable mouse support")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: peak [flags] [PR link | owner/repo#N | N]\n       peak update [--check]   update to the latest release\n       peak --version\n\nRun it inside the repo you are reviewing.\n\nFlags:\n")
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
	// Focus reports let peak show when its pane isn't the active one (in
	// tmux this needs: set -g focus-events on).
	popts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithReportFocus()}
	if !*noMouse {
		popts = append(popts, tea.WithMouseCellMotion())
	}
	p := tea.NewProgram(app, popts...)
	ui.SetProgram(p)
	// Ask for distinct shift+enter (and other modified keys), like Claude
	// Code; switched back off when peak quits.
	fmt.Fprint(os.Stdout, ui.ExtKeysOn)
	_, runErr := p.Run()
	fmt.Fprint(os.Stdout, ui.ExtKeysOff)
	app.Shutdown()
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "peak:", runErr)
		os.Exit(1)
	}
}

// runUpdate is `peak update [--check] [--yes]`.
func runUpdate(args []string) int {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only say whether a newer version exists")
	yes := fs.Bool("yes", false, "don't ask before updating")
	fs.BoolVar(yes, "y", false, "don't ask (shorthand)")
	fs.Parse(args)

	cur := version.Current()
	r, err := update.Latest(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "peak:", err)
		return 1
	}
	if !update.Newer(r.Tag, cur) {
		fmt.Printf("peak %s is the latest\n", cur)
		return 0
	}
	fmt.Printf("peak %s is available (you have %s)\n  %s\n", r.Tag, cur, r.URL)
	if *check {
		return 0
	}
	if version.GoInstalled() {
		fmt.Println("this peak came from go install; update it the same way:\n  go install github.com/" + update.Repo + "/cmd/peak@latest")
		return 0
	}
	exe, err := update.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "peak: can't find the running binary:", err)
		return 1
	}
	if !*yes {
		fmt.Printf("Update %s → %s at %s? [y/N] ", cur, r.Tag, exe)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("not updated")
			return 0
		}
	}
	if err := update.Install(context.Background(), r, exe); err != nil {
		fmt.Fprintln(os.Stderr, "peak: update failed, your current version is untouched:", err)
		return 1
	}
	fmt.Printf("updated to %s\n", r.Tag)
	return 0
}
