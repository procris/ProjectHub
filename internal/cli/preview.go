package cli

import (
	"context"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/backlog"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"io"
)

func previewCLI(ctx context.Context, a application.App, cmd string, args []string, out, diag io.Writer) int {
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	machine := flags.Bool("json", false, "")
	var source, dest, project string
	var roots, exclude []string
	var depth int
	switch cmd {
	case "import":
		if len(args) == 0 || args[0] != "backlog" {
			return usage(diag)
		}
		args = args[1:]
		flags.StringVar(&source, "source", "", "")
		flags.StringVar(&dest, "destination", "", "")
	case "resume":
		flags.StringVar(&project, "project", "", "")
	case "discover":
		flags.Func("root", "", func(s string) error { roots = append(roots, s); return nil })
		flags.Func("exclude", "", func(s string) error { exclude = append(exclude, s); return nil })
		flags.IntVar(&depth, "depth", portfolio.Defaults().Depth, "")
	}
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return usage(diag)
	}
	fail := func(e error) int { fmt.Fprintln(diag, i18n.T(e.Error())); return 2 }
	switch cmd {
	case "resume":
		if project == "" {
			return usage(diag)
		}
		r, e := a.Resume(ctx, project)
		if e != nil {
			return fail(e)
		}
		return previewOutput(out, *machine, r, r.Lines, r.Complete)
	case "discover":
		if len(roots) == 0 || depth < 1 || depth > portfolio.Defaults().Depth {
			return usage(diag)
		}
		r, e := a.Discover(ctx, roots, depth, exclude)
		if e != nil {
			return fail(e)
		}
		return previewOutput(out, *machine, r, r.Lines, r.Complete)
	default:
		if source == "" || dest == "" {
			return usage(diag)
		}
		if _, e := a.ReadOnly(); e != nil {
			return fail(e)
		}
		r, e := backlog.Preview(ctx, a.Home, source, dest, nil)
		if e != nil {
			return fail(e)
		}
		return previewOutput(out, *machine, r, r.Lines, r.Complete)
	}
}
