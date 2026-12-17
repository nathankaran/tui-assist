package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/nathankaran/tui-assist/internal/ta"
	"github.com/nathankaran/tui-assist/internal/ui"
)

var version = "0.1.0"

func main() {
	var (
		demoFlag    bool
		logoutFlag  bool
		versionFlag bool
	)

	fs := flag.NewFlagSet("tui-assist", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	fs.BoolVar(&demoFlag, "demo", false, "Launch in Demo Mode with sample Ontario courses (no credentials or cache touched)")
	fs.BoolVar(&logoutFlag, "logout", false, "Clear saved credentials and local grade cache, then exit")
	fs.BoolVar(&versionFlag, "version", false, "Print version and exit")
	fs.Usage = func() {
		fmt.Fprintf(os.Stdout, `tui-assist %s — fast terminal client for YRDSB TeachAssist

Usage:
  tui-assist [flags]

Flags:
  --demo       Launch in Demo Mode with realistic sample courses
  --logout     Clear saved credentials and local grade cache, then exit
  --version    Print version and exit
  -h, --help   Show this help message

Environment:
  TA_USERNAME  Optional TeachAssist student number (overrides keyring/file)
  TA_PASSWORD  Optional TeachAssist password (overrides keyring/file)

Keybindings:
  Login:    Tab switch field · Enter sign in · Ctrl+D demo · Esc quit
  Courses:  ↑/↓ or j/k navigate · Enter open · [/] switch term · r refresh · L logout · q quit
  Detail:   ↑/↓ or j/k scroll · PgUp/PgDn page · g/G top/bottom · Esc/h back · r refresh · L logout · q quit
`, version)
	}

	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		os.Exit(2)
	}

	if versionFlag {
		fmt.Printf("tui-assist %s\n", version)
		os.Exit(0)
	}

	if logoutFlag {
		var errs []error
		if err := ta.ClearCredentials(); err != nil {
			errs = append(errs, fmt.Errorf("clear credentials: %w", err))
		}
		if err := ta.ClearCache(); err != nil {
			errs = append(errs, fmt.Errorf("clear cache: %w", err))
		}
		if len(errs) > 0 {
			for _, e := range errs {
				fmt.Fprintf(os.Stderr, "tui-assist: %v\n", e)
			}
			os.Exit(1)
		}
		fmt.Println("Cleared saved TeachAssist credentials and local grade cache.")
		os.Exit(0)
	}

	opts := ui.DefaultOptions()
	opts.DemoMode = demoFlag
	opts.Version = version

	m := ui.NewModel(opts)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tui-assist: %v\n", err)
		os.Exit(1)
	}
}
