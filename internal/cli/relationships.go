package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/reuse"
	"io"
)

func relationships(ctx context.Context, a application.App, args []string, out, diag io.Writer) int {
	fail := func() int { fmt.Fprintln(diag, i18n.T("Check project, relationship and options")); return 2 }
	if len(args) == 0 {
		return fail()
	}
	op := args[0]
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := fs.String("project", "", "")
	machine := fs.Bool("json", false, "")
	direction, link, basis := "outgoing", "", "reviewed"
	switch op {
	case "list":
		fs.StringVar(&direction, "direction", direction, "")
	case "diff":
		fs.StringVar(&basis, "since", basis, "")
		fallthrough
	case "show":
		fs.StringVar(&link, "link", "", "")
	default:
		return fail()
	}
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || direction != "incoming" && direction != "outgoing" || basis != "applied" && basis != "reviewed" {
		return fail()
	}
	c := a.Load()
	p := c.Find(*id)
	if p == nil || len(p.LinkProblems) > 0 {
		return fail()
	}
	rows := p.Uses
	if direction == "incoming" {
		rows = p.UsedBy
	}
	if op != "list" {
		r := p.Relationship(link)
		if r == nil {
			return fail()
		}
		rows = []*Relationship{r}
	}
	x := reuse.New(c)
	if !*machine && len(rows) == 0 {
		fmt.Fprintln(out, i18n.T("No records"))
	}
	for _, r := range rows {
		x.Evaluate(ctx, r, basis, a.Commands.Now())
		if !*machine {
			fmt.Fprintln(out, r.ID, r.Consumer, "←", r.Source, r.Label(direction == "incoming"), i18n.T(r.State), i18n.T(r.Problem))
			fmt.Fprintln(out, i18n.T("Reviewed"), r.Reviewed, i18n.T("Applied"), r.Applied, i18n.T("Observed"), r.Observed)
			for _, d := range r.Changes {
				fmt.Fprintln(out, i18n.T(d.Kind), Safe(d.Old), Safe(d.Path))
			}
		}
	}
	if *machine {
		var data any = map[string]any{"schema": 1, "relationships": append([]*Relationship{}, rows...)}
		if op != "list" {
			data = rows[0]
		}
		if json.NewEncoder(out).Encode(data) != nil {
			return fail()
		}
	}
	return 0
}
