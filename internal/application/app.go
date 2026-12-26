package application

import (
	"context"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/reuse"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type App struct {
	Desktop  func(context.Context, string) error
	Jobs     *Supervisor
	Delivery *Coordinator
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
	commands := command.New(store)
	delivery := &Coordinator{Store: store, Commands: commands, Now: commands.Now}
	return App{Store: store, Commands: commands, Delivery: delivery, Jobs: &Supervisor{Coordinator: delivery}, Config: DefaultSettings()}, nil
}
func (a App) Scan(ctx context.Context, only string) Catalog {
	err := a.Recover()
	c := a.Load()
	if err != nil {
		c.Diagnostics = append(c.Diagnostics, err.Error())
	}
	return a.inspect(ctx, c, only)
}

// ReadOnly never completes an interrupted transaction. Reject a mixed
// snapshot even when the writer appeared during Load.
func (a App) ReadOnly() (Catalog, error) {
	check := func() error {
		for _, name := range []string{".phub-pending", ".phub-lock", ".backlog-pending"} {
			if _, err := os.Lstat(filepath.Join(a.Home, name)); !os.IsNotExist(err) {
				return errors.New(i18n.T("Workspace busy or recovery pending"))
			}
		}
		return nil
	}
	if err := check(); err != nil {
		return Catalog{}, err
	}
	c := a.Load()
	if c.Missing {
		return Catalog{}, errors.New(i18n.T("Workspace not initialized: phub init"))
	}
	return c, check()
}
func (a App) inspect(ctx context.Context, c Catalog, only string) Catalog {
	c.WorkspaceReasons = a.WorkspaceAlerts()
	if !c.Missing {
		views, err := a.Batches()
		if err != nil {
			c.Diagnostics = append(c.Diagnostics, err.Error())
		}
		for _, v := range views {
			for _, it := range v.Items {
				if p := c.Find(it.Project); p != nil {
					p.Batches = append(p.Batches, v)
				}
				if it.State == "failed" || it.State == "uncertain" || it.State == "running" || it.State == "review" || it.Status == "missing" {
					c.WorkspaceReasons = append(c.WorkspaceReasons, Reason{Revision: Seal(it), Project: it.Project, Code: "BATCH_REVIEW", Severity: "warning", Message: v.ID + " · " + it.Project + " · " + it.State, Short: i18n.T("Batches"), Action: i18n.T("Review"), Facts: map[string]any{"batch_id": v.ID}})
				}
			}
		}
	}
	index := reuse.New(c)
	if c.Missing {
		c.Diagnostics = append(c.Diagnostics, i18n.T("Workspace not initialized: phub init"))
	}
	if only != "" {
		c.Diagnostics = slices.DeleteFunc(c.Diagnostics, func(d string) bool {
			for _, owner := range c.Projects {
				if owner.ID != only && slices.Contains(owner.LinkProblems, d) {
					return true
				}
			}
			return false
		})
		p := c.Find(only)
		c.Projects = nil
		if p != nil {
			c.Projects = []*Project{p}
		} else {
			c.Diagnostics = append(c.Diagnostics, i18n.T("Project not found: ")+Safe(only))
		}
	}
	var wg sync.WaitGroup
	sets := map[*Repo]*[]Repo{}
	for _, p := range c.Projects {
		seen := map[string]bool{}
		endpoints, err := a.Environments(p.ID)
		if err != nil {
			c.Diagnostics = append(c.Diagnostics, err.Error())
		}
		for _, e := range endpoints {
			if e.Active {
				p.Endpoints = append(p.Endpoints, e)
			}
		}
		for i := range p.Repos {
			r := &p.Repos[i]
			if r.Inactive {
				continue
			}
			report := platform.Diagnose(r.Path, c.Machine.Roots)
			dir, e := report.Resolved, report.Err
			r.Dir = dir
			if e == nil {
				if info, err := os.Stat(dir); err != nil || !info.IsDir() {
					e = errors.New(i18n.T("Repository directory unavailable"))
				}
			}
			if e == nil && seen[dir] {
				e = errors.New(i18n.T("Working tree already linked"))
			}
			if e != nil {
				r.Problem = Safe(e.Error())
				if report.Err != nil {
					r.Problem = report.Category + " · " + report.Suggestion
				}
				r.State = "unknown"
				streams := inspectStreams(ctx, p, *r)
				sets[r] = &streams
				r.Scan = streams[0].Scan
				continue
			}
			seen[dir] = true
			if r.Unversioned || platform.PlainSourceDir(dir) {
				r.Scan = Scan{Dir: dir, State: "disabled", NoGit: true}
				continue
			}
			var streams []Repo
			sets[r] = &streams
			wg.Go(func() { streams = inspectStreams(ctx, p, *r); r.Scan = streams[0].Scan })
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
		for i := range p.Repos {
			r := &p.Repos[i]
			if r.Inactive {
				continue
			}
			if set := sets[r]; set != nil {
				p.Streams = append(p.Streams, (*set)...)
			} else {
				p.Streams = append(p.Streams, *r)
			}
		}
		for _, r := range p.DeliveryRepos() {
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
		if a.Delivery != nil {
			c.Diagnostics = append(c.Diagnostics, a.Delivery.Join(p)...)
		}
	}
	a.observeLinks(ctx, &c, index)
	c.ApplyWarningPreferences()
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
	if !cleanValue(ev.Artifact) {
		return ev, cm, invalid
	}
	r := p.Repo(ev.Repo)
	if r == nil || r.Inactive || !r.Release.Enabled {
		return ev, cm, errors.New(i18n.T("Check the repository and release target"))
	}
	var matches []Repo
	for _, v := range r.Streams() {
		if v.Release.Target == ev.Target && (ev.Component == "" || v.Component.ID == ev.Component) && (ev.Criterion == "" || ev.Criterion == v.Release.Criterion) {
			matches = append(matches, v)
		}
	}
	if len(matches) != 1 {
		return ev, cm, errors.New("AMBIGUOUS_OR_UNKNOWN_STREAM")
	}
	if len(r.Components) > 0 {
		ev.Component = matches[0].Component.ID
	}
	if ev.Evidence != "" {
		ev.Evidence = CleanEvidence(ev.Evidence)
		if ev.Evidence == "" {
			return ev, cm, errors.New("INVALID_EVIDENCE")
		}
	}
	report := platform.Diagnose(r.Path, roots)
	if report.Err != nil {
		return ev, cm, fmt.Errorf("%s · %s · %s: %w", i18n.T("Repository path"), report.Category, report.Suggestion, report.Err)
	}
	dir := report.Resolved
	identity, e := os.Stat(dir)
	if e != nil {
		return ev, cm, fmt.Errorf("%s: %w", i18n.T("Repository path"), e)
	}
	cm, e = gitcli.Resolve(ctx, dir, ev.SHA)
	if e != nil {
		return ev, cm, fmt.Errorf("%s: %w", i18n.T("Git commit"), e)
	}
	tip, e := gitcli.BranchTip(ctx, dir, r.Ref)
	if e != nil {
		return ev, cm, e
	}
	ev.Doc.Kind = "release"
	ev.Project = p.ID
	ev.SHA = cm.SHA
	ev.Source = "manual"
	ev.Criterion = matches[0].Release.Criterion
	ev.Released = ev.Released.UTC()
	ev.Recorded = time.Time{}
	ev.Preview = Seal([]any{p.Hash, dir, roots, r.Ref, tip, ev})
	ev.PreviewRoot = identity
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
		current := a.Load()
		fresh := current.Find(p.ID)
		if fresh != nil && ev.Preview != "" {
			// A lost acknowledgement must be recoverable even after the
			// source directory goes offline. Only match the exact prior fact.
			for _, prior := range fresh.Events {
				if prior.ID == ev.ID && prior.Kind == "release" {
					prior.Recorded = ev.Recorded
					if Seal(prior) == Seal(ev) {
						return prior.ID, nil
					}
					return "", errors.New(i18n.T("Release preview changed. Review again"))
				}
			}
		}
		if fresh == nil || fresh.Hash != p.Hash {
			return "", errors.New(i18n.T("Project changed or history corrupted; reload the workspace"))
		}
		preview, identity := ev.Preview, ev.PreviewRoot
		ev, _, e = Prepare(ctx, fresh, current.Machine.Roots, ev)
		if e != nil {
			return "", e
		}
		if preview != "" && (ev.Preview != preview || identity == nil || !os.SameFile(identity, ev.PreviewRoot)) {
			return "", errors.New(i18n.T("Release preview changed. Review again"))
		}
	}
	id, err := a.Append(ev, p.Hash)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("Cannot write release history. Check workspace permissions"), err)
	}
	return id, nil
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
	return fmt.Sprintf("%s · %s/%s · %s · %s · %s · %s · %s · %s %s", e.ID, e.Repo, DefaultComponent(e.Component), e.Target, e.Criterion, e.Version, e.SHA, e.Released.Local().Format(time.RFC3339), CleanEvidence(e.Evidence), e.Body)
}
