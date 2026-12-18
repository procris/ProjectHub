package main

import (
	"context"
	"example.com/projecthub/internal/cli"
	"example.com/projecthub/internal/tui"
	"github.com/charmbracelet/x/term"
	"os"
)

func main() {
	os.Exit(cli.RunInput(context.Background(), os.Args[1:], os.Stdin, term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()), os.Stdout, os.Stderr, tui.Run))
}
