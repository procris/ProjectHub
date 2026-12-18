package main

import (
	"context"
	"github.com/charmbracelet/x/term"
	"github.com/procris/ProjectHub/internal/cli"
	"github.com/procris/ProjectHub/internal/terminal"
	"github.com/procris/ProjectHub/internal/tui"
	"os"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == terminal.HelperFlag {
		os.Exit(terminal.Helper(os.Args[2]))
	}
	os.Exit(cli.RunInput(context.Background(), os.Args[1:], os.Stdin, term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()), os.Stdout, os.Stderr, tui.Run))
}
