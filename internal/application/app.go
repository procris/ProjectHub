package application

import (
	"context"
	"errors"
	"example.com/projecthub/internal/command"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/gitcli"
	"example.com/projecthub/internal/i18n"
	"example.com/projecthub/internal/platform"
	"example.com/projecthub/internal/storage/markdown"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type App struct {
	Commands *command.Service
	markdown.Store
	Config         Settings
	Packs          []i18n.Pack
	ConfigProblems []string
}

func (a *App) Configure() {
	a.LoadConfig()
	a.ApplyLanguage()
}
func (a *App) LoadConfig() {
	cfg, err := a.Settings()
	a.Config = cfg
	a.Packs, a.ConfigProblems = i18n.Load(a.Home)
	if err != nil {
		a.ConfigProblems = append(a.ConfigProblems, err.Error())
	}
}
func (a *App) ApplyLanguage() {
	if err := i18n.Select(a.Packs, a.Config.Language); err != nil {
		a.ConfigProblems = append(a.ConfigProblems, err.Error())
	}
}

func New(home string) (App, error) {
	if home == "" {
		home = os.Getenv("PHUB_HOME")
	}
	if home == "" {
		dir, e := os.UserHomeDir()
		if e != nil {
			return App{}, e
		}
		home = filepath.Join(dir, ".projecthub")
	}
	home, e := filepath.Abs(home)
	if e != nil {
		return App{}, e
	}
	machine := os.Getenv("PHUB_MACHINE")
	if machine == "" {
		name, _ := os.Hostname()
		machine = regexp.MustCompile(`[^a-z0-9_-]`).ReplaceAllString(strings.ToLower(name), "-")
		machine = strings.Trim(machine, "-_")
		machine = machine[:min(64, len(machine))]
		if !ID(machine) {
			machine = "local"
		}
	}
	if !ID(machine) {
		return App{}, errors.New(i18n.T("Invalid PHUB_MACHINE"))
	}
	store := markdown.Store{Home: home, Machine: machine}
	return App{Store: store, Commands: command.New(store), Config: DefaultSettings()}, nil
}
func (a App) Scan(ctx context.Context, only string) Catalog {
	err := a.Recover()
	c := a.Load()
	if err != nil {
		c.Diagnostics = append(c.Diagnostics, err.Error())
	}
	if c.Missing {
		c.Diagnostics = append(c.Diagnostics, i18n.T("Workspace not initialized: phub init"))
	}
	if only != "" {
		p := c.Find(only)
		c.Projects = nil
		if p != nil {
			c.Projects = []*Project{p}
		} else {
			c.Diagnostics = append(c.Diagnostics, i18n.T("Project not found: ")+Safe(only))
		}
	}
	var wg sync.WaitGroup
	for _, p := range c.Projects {
		seen := map[string]bool{}
		for i := range p.Repos {
			r := &p.Repos[i]
			if r.Inactive {
				continue
			}
			dir, e := platform.Resolve(r.Path, c.Machine.Roots)
			r.Dir = dir
			if e == nil && seen[dir] {
				e = errors.New(i18n.T("Working tree already linked"))
			}
			if e != nil {
				r.Problem = Safe(e.Error())
				r.State = "unknown"
				continue
			}
			seen[dir] = true
			last, conflict := p.Latest(*r)
			wg.Go(func() { r.Scan = gitcli.Inspect(ctx, *r, last, conflict || p.Invalid) })
		}
		for i := range p.Resources {
			d := &p.Resources[i]
			if d.Inactive {
				continue
			}
			addr, e := platform.Address(*d, c.Machine.Roots)
			d.Address = addr
			if e == nil && d.Type != "url" && d.Path != "" {
				var path string
				path, e = platform.DocumentPath(*d, c.Machine.Roots)
				if e == nil {
					var st os.FileInfo
					st, e = os.Stat(path)
					if e == nil {
						if (d.Type == "directory") != st.IsDir() {
							e = errors.New(i18n.T("Resource type mismatch"))
						} else if st.Mode().IsRegular() && st.ModTime().After(p.Activity) {
							p.Activity = st.ModTime()
						}
					}
				}
			}
			if e != nil {
				d.Problem = Safe(e.Error())
			}
		}
	}
	wg.Wait()
	for _, summary := range a.Commands.History("") {
		if p := c.Find(summary.Project); p != nil {
			p.Commands = append(p.Commands, summary)
			if summary.At.After(p.Activity) {
				p.Activity = summary.At
			}
		}
	}
	for _, p := range c.Projects {
		for _, r := range p.Active() {
			if r.Problem != "" {
				c.Diagnostics = append(c.Diagnostics, p.ID+"/"+r.ID+": "+r.Problem)
			}
			if len(r.Log) > 0 && r.Log[0].At.After(p.Activity) {
				p.Activity = r.Log[0].At
			}
		}
		p.Explain()
		p.Reminders(time.Now())
		p.CommandReasons()
	}
	slices.SortStableFunc(c.Projects, func(x, y *Project) int {
		if !x.Activity.Equal(y.Activity) {
			return y.Activity.Compare(x.Activity)
		}
		if x.Title != y.Title {
			return strings.Compare(x.Title, y.Title)
		}
		return strings.Compare(x.ID, y.ID)
	})
	c.Checked = time.Now().UTC()
	return c
}
func Prepare(ctx context.Context, p *Project, roots map[string]string, ev Event) (Event, Commit, error) {
	var cm Commit
	r := p.Repo(ev.Repo)
	if r == nil || r.Inactive || !r.Release.Enabled || r.Release.Target != ev.Target {
		return ev, cm, errors.New(i18n.T("Check the repository and release target"))
	}
	dir, e := platform.Resolve(r.Path, roots)
	if e != nil {
		return ev, cm, e
	}
	cm, e = gitcli.Resolve(ctx, dir, ev.SHA)
	if e != nil {
		return ev, cm, e
	}
	ev.Doc.Kind = "release"
	ev.Project = p.ID
	ev.SHA = cm.SHA
	ev.Source = "manual"
	ev.Criterion = r.Release.Criterion
	ev.Released = ev.Released.UTC()
	ev.Recorded = time.Now().UTC()
	if ev.Released.After(ev.Recorded) {
		return ev, cm, errors.New(i18n.T("Release time is in the future"))
	}
	return ev, cm, Validate(ev.Doc, &ev)
}
func (a App) Record(ctx context.Context, p *Project, roots map[string]string, ev Event) (string, error) {
	if p == nil {
		return "", errors.New(i18n.T("Project not found"))
	}
	if ev.Kind == "release_void" {
		ev.Recorded = time.Now().UTC()
		ev.Project = p.ID
		if err := Validate(ev.Doc, &ev); err != nil {
			return "", err
		}
	} else {
		var e error
		ev, _, e = Prepare(ctx, p, roots, ev)
		if e != nil {
			return "", e
		}
	}
	return a.Append(ev, p.Hash)
}
func History(p *Project, repo string) []Event {
	a := []Event{}
	for _, e := range p.Events {
		if repo == "" || e.Repo == repo || e.Kind == "release_void" && slices.ContainsFunc(p.Events, func(q Event) bool { return q.ID == e.ReleaseID && q.Repo == repo }) {
			a = append(a, e)
		}
	}
	slices.SortStableFunc(a, func(x, y Event) int { return y.Recorded.Compare(x.Recorded) })
	return a
}
func Describe(e Event) string {
	if e.Kind == "release_void" {
		return fmt.Sprintf(i18n.T("%s · voids %s · %s · %s"), e.ID, e.ReleaseID, e.Reason, e.Recorded.Local().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s · %s · %s · %s · %s · %s · %s · %s %s", e.ID, e.Repo, e.Target, e.Criterion, e.Version, e.SHA, e.Released.Local().Format(time.RFC3339), e.Evidence, e.Body)
}
