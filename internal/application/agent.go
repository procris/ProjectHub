package application

import (
	"context"
	"errors"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/gitcli"
	"example.com/projecthub/internal/i18n"
	"example.com/projecthub/internal/platform"
	"example.com/projecthub/internal/storage/markdown"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Agent interface {
	Command(context.Context, string, string, string) (*exec.Cmd, error)
}
type OpenCode struct{}

func (OpenCode) Command(ctx context.Context, dir, mode, prompt string) (*exec.Cmd, error) {
	if !filepath.IsAbs(dir) || strings.TrimSpace(prompt) == "" || strings.ContainsRune(prompt, 0) {
		return nil, errors.New(i18n.T("Invalid directory or prompt"))
	}
	switch mode {
	case "interactive":
		cmd := exec.CommandContext(ctx, "opencode")
		cmd.Dir = dir
		return cmd, nil
	case "run":
		cmd := exec.CommandContext(ctx, "opencode", "run")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(prompt)
		cmd.WaitDelay = time.Second
		return cmd, nil
	}
	return nil, errors.New(i18n.T("Copy only"))
}

// BeginRun rechecks the selected workspace snapshot before releasing control.
func (a App) BeginRun(ctx context.Context, p *Project, d *Draft, agent Agent) (AgentRun, *exec.Cmd, error) {
	c := a.Load()
	fresh := c.Find(p.ID)
	bad := errors.New(i18n.T("Context changed; refresh and prepare the task again"))
	if fresh == nil || fresh.Hash != p.Hash || fresh.Task(d.Task.ID) == nil || fresh.Task(d.Task.ID).Hash != d.Task.Hash {
		return AgentRun{}, nil, bad
	}
	r := p.Repo(d.Repo)
	if r == nil || r.Inactive || r.Dir == "" {
		return AgentRun{}, nil, bad
	}
	dir, e := platform.Resolve(r.Path, c.Machine.Roots)
	if e != nil || dir != r.Dir {
		return AgentRun{}, nil, bad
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
			return AgentRun{}, nil, bad
		}
	}
	before := gitcli.Inspect(ctx, *r, r.Last, false)
	if before.Head == "" || before.Branch != r.Branch {
		return AgentRun{}, nil, bad
	}
	cmd, err := agent.Command(ctx, dir, d.Mode, d.Text)
	if err != nil {
		return AgentRun{}, nil, err
	}
	run := AgentRun{Doc: markdown.Fresh("run"), Task: d.Task.ID, Repo: r.ID, Project: p.ID, Tool: "opencode", Mode: d.Mode, Status: "unverified", Start: time.Now().UTC(), Before: before.Head, DirtyBefore: before.Dirty}
	run.ID = "run-" + run.ID
	if err = a.Save(&run); err != nil {
		return AgentRun{}, nil, err
	}
	return run, cmd, nil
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
	after := gitcli.Inspect(ctx, r, r.Last, false)
	run.After = after.Head
	run.DirtyAfter = after.Dirty
	if after.Head == "" {
		run.DirtyAfter = -1
	}
	e := a.Save(&run)
	return run, e
}
