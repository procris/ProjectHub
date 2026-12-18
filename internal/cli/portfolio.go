package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/portfolio"
	"io"
)

func previewOutput(out io.Writer, machine bool, data any, lines []string, complete bool) int {
	if machine {
		if json.NewEncoder(out).Encode(data) != nil {
			return 2
		}
	} else {
		for _, line := range lines {
			fmt.Fprintln(out, Safe(line))
		}
	}
	if !complete {
		return 1
	}
	return 0
}
func usage(diag io.Writer) int {
	fmt.Fprintln(diag, i18n.T("Check project ID and arguments"))
	return 2
}
func searchCLI(ctx context.Context, a application.App, args []string, out, diag io.Writer) int {
	if len(args) == 0 {
		return usage(diag)
	}
	f := flag.NewFlagSet("search", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	project := f.String("project", "", "")
	machine := f.Bool("json", false, "")
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return usage(diag)
	}
	q, e := portfolio.Parse(args[0], "")
	if e != nil {
		fmt.Fprintln(diag, e)
		return 2
	}
	c, e := a.ReadOnly()
	if e != nil {
		fmt.Fprintln(diag, e)
		return 2
	}
	if *project != "" {
		p := c.Find(*project)
		if p == nil {
			return usage(diag)
		}
		c.Projects = []*Project{p}
	}
	x := portfolio.Index{}
	lim := portfolio.Defaults()
	if q.Code() {
		x = portfolio.Refresh(ctx, c, x, lim)
	}
	if q.Text != "" {
		x.ReadDocuments(ctx, c, lim)
	}
	r := q.Search(c, x, "", *project)
	lines := []string{fmt.Sprintf(i18n.T("Matches %d · Unresolved %d"), r.Count, r.Unknown)}
	for i, group := range [][]portfolio.Result{r.Results, r.Unresolved} {
		for _, row := range group {
			prefix := ""
			if i == 1 {
				prefix = "? "
			}
			lines = append(lines, prefix+row.ID+" · "+c.Find(row.ID).Title)
			for _, ev := range row.Matches {
				lines = append(lines, "  "+portfolio.Describe(ev))
			}
		}
	}
	return previewOutput(out, *machine, r, append(lines, r.Coverage.Unavailable...), r.Coverage.Complete)
}
