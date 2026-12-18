package main

import (
	"context"
	"example.com/projecthub/internal/cli"
	"example.com/projecthub/internal/tui"
	"os"
)

func main() { os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, tui.Run)) }
