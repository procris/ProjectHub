package application

import (
	"context"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
)

func inspectStreams(ctx context.Context, p *Project, r Repo) []Repo {
	streams := r.Streams()
	if len(streams) == 0 {
		streams = []Repo{r}
	}
	cache := map[string]Scan{}
	for i, v := range streams {
		last, conflict := p.Latest(v)
		if r.Problem != "" {
			if conflict {
				v.Problem += " · CONFLICTING_RELEASES"
				last = Event{}
			}
			v.Last = last
			streams[i] = v
			continue
		}
		scan, ok := cache[last.SHA]
		if !ok || conflict {
			scan = gitcli.Inspect(ctx, v, last, conflict || p.Invalid)
			if !conflict {
				cache[last.SHA] = scan
			}
		}
		scan.Last = last
		if len(v.Components) > 0 && scan.State == "pending" {
			paths := scan.Paths
			scan.Paths = nil
			scan.Plus = 0
			scan.Minus = 0
			for _, f := range paths {
				if v.Component.Match(f.Path) || v.Component.Match(f.Old) {
					scan.Paths = append(scan.Paths, f)
					scan.Plus += f.Plus
					scan.Minus += f.Minus
				}
			}
			scan.Files = len(scan.Paths)
			if scan.Files == 0 {
				scan.State = "equivalent"
			}
		}
		streams[i].Scan = scan
	}
	return streams
}
