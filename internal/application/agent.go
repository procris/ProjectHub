package application

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"github.com/procris/ProjectHub/internal/terminal"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Agent interface {
	Command(context.Context, string, string, string) (*exec.Cmd, error)
}
type OpenCode struct{ Resume bool }

func (o OpenCode) Command(ctx context.Context, dir, mode, prompt string) (*exec.Cmd, error) {
	if !filepath.IsAbs(dir) || strings.TrimSpace(prompt) == "" || strings.ContainsRune(prompt, 0) {
		return nil, errors.New(i18n.T("Invalid directory or prompt"))
	}
	var cmd *exec.Cmd
	switch mode {
	case "interactive":
		cmd = interactiveCommand(ctx, dir)
	case "run":
		cmd = exec.CommandContext(ctx, "opencode", "run")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(prompt)
		cmd.WaitDelay = time.Second
	default:
		return nil, errors.New(i18n.T("Copy only"))
	}
	if o.Resume {
		args, err := terminal.SessionArgs(ctx, cmd.Path, dir)
		if err != nil {
			return nil, err
		}
		cmd.Args = append(cmd.Args, args...)
	}
	return cmd, nil
}

// BeginRun rechecks the selected workspace snapshot before releasing control.
func (a App) BeginRun(ctx context.Context, p *Project, d *Draft, agent Agent) (AgentRun, *exec.Cmd, error) {
	return a.beginReserved(ctx, p, d, agent, "")
}
func (a App) beginReserved(ctx context.Context, p *Project, d *Draft, agent Agent, id string) (AgentRun, *exec.Cmd, error) {
	dir, before, err := a.Delivery.validateTask(ctx, p, d)
	if err != nil {
		return AgentRun{}, nil, err
	}
	r := p.Repo(d.Repo)
	cmd, err := agent.Command(ctx, dir, d.Mode, d.Text)
	if err != nil {
		return AgentRun{}, nil, err
	}
	run := AgentRun{Doc: markdown.Fresh("run"), Task: d.Task.ID, Repo: r.ID, Project: p.ID, Tool: "opencode", Mode: d.Mode, Status: "unverified", Start: time.Now().UTC(), Before: before.Head, DirtyBefore: before.Dirty}
	run.ID = "run-" + run.ID
	if id != "" {
		run.ID = id
	}
	if err = a.Save(&run); err != nil {
		return AgentRun{}, nil, err
	}
	return run, cmd, nil
}
func (a *Coordinator) validateTask(ctx context.Context, p *Project, d *Draft) (string, Scan, error) {
	c := a.Load()
	fresh := c.Find(p.ID)
	if fresh != nil && d.Task.Origin != "" {
		if s := fresh.Starter(d.Task.Origin); s != nil {
			app := App{Store: a.Store, Commands: a.Commands}
			if err := app.checkStarter(ctx, fresh, *s); err != nil {
				return "", Scan{}, err
			}
		}
	}
	bad := errors.New(i18n.T("Context changed; refresh and prepare the task again"))
	if fresh == nil || fresh.Hash != p.Hash || fresh.Task(d.Task.ID) == nil || fresh.Task(d.Task.ID).Hash != d.Task.Hash {
		return "", Scan{}, bad
	}
	r := p.Repo(d.Repo)
	if r == nil || r.Inactive || r.Dir == "" {
		return "", Scan{}, bad
	}
	dir, e := platform.Resolve(r.Path, c.Machine.Roots)
	if e != nil || dir != r.Dir {
		return "", Scan{}, bad
	}
	for id, path := range d.Selected {
		found := false
		for _, doc := range fresh.Docs() {
			if doc.ID == id {
				actual, _ := Reference(doc, c.Machine.Roots, dir)
				found = actual != "" && path == actual
				break
			}
		}
		if !found {
			return "", Scan{}, bad
		}
	}
	before, ok := recheckSources(ctx, *r)
	if !ok {
		return "", Scan{}, bad
	}
	return dir, before, nil
}

func recheckSources(ctx context.Context, r Repo) (Scan, bool) {
	if r.WithoutGit() {
		info, err := os.Stat(r.Dir)
		ok := r.Problem == "" && err == nil && info.IsDir() && (r.Unversioned || platform.PlainSourceDir(r.Dir))
		return Scan{Dir: r.Dir, NoGit: true, Dirty: -1}, ok
	}
	before := gitcli.Inspect(ctx, r, r.Last, false)
	return before, before.Head != "" && before.Branch == r.Branch
}

func (a App) FinishRun(ctx context.Context, r Repo, run AgentRun, cmd *exec.Cmd, err error, cancelled bool) (AgentRun, error) {
	run.End = time.Now().UTC()
	if cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		run.Exit = &code
	}
	switch {
	case cancelled:
		run.Status = "cancelled"
	case run.Exit == nil:
		run.Status = "launch_failed"
	case *run.Exit < 0 || *run.Exit == 130:
		run.Status = "interrupted"
	case err != nil || *run.Exit != 0:
		run.Status = "failed"
	default:
		run.Status = "success"
	}
	run.DirtyAfter = -1
	if !r.WithoutGit() {
		after := gitcli.Inspect(ctx, r, r.Last, false)
		run.After = after.Head
		if after.Head != "" {
			run.DirtyAfter = after.Dirty
		}
	}
	e := a.Save(&run)
	return run, e
}
