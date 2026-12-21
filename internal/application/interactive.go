package application

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"

	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/terminal"
)

func interactiveCommand(ctx context.Context, dir string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "opencode")
	cmd.Dir = dir
	return cmd
}

// Interactive deliberately has no task, prompt or argument inputs.
func (OpenCode) Interactive(ctx context.Context, dir string) (*exec.Cmd, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New(i18n.T("Repository directory unavailable"))
	}
	cmd := interactiveCommand(ctx, dir)
	if cmd.Err != nil || !filepath.IsAbs(cmd.Path) {
		return nil, errors.New(i18n.T("OpenCode unavailable; install opencode on PATH"))
	}
	return cmd, nil
}

// BeginInteractive returns a lease the caller must release after terminal handoff.
func (a App) BeginInteractive(ctx context.Context, p *domain.Project, r domain.Repo, executable string) (*exec.Cmd, *lease.Lease, error) {
	changed := errors.New(i18n.T("Repository or executable changed; refresh and try again"))
	if r.Inactive || r.Head == "" || !filepath.IsAbs(r.Dir) {
		return nil, nil, changed
	}
	held, err := lease.Acquire(r.Dir)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*exec.Cmd, *lease.Lease, error) {
		held.Release()
		return nil, nil, err
	}
	c, err := a.ReadOnly()
	if err != nil {
		return fail(err)
	}
	fresh := c.Find(p.ID)
	if fresh == nil || fresh.Invalid || fresh.Hash != p.Hash {
		return fail(changed)
	}
	repo := fresh.Repo(r.ID)
	if repo == nil || repo.Inactive || repo.Path != r.Path {
		return fail(changed)
	}
	dir, err := platform.Resolve(repo.Path, c.Machine.Roots)
	if err != nil || dir != r.Dir {
		return fail(changed)
	}
	repo.Dir = dir
	scan := gitcli.Inspect(ctx, *repo, r.Last, false)
	if scan.Head == "" || scan.Branch != r.Branch {
		return fail(changed)
	}
	cmd, err := (OpenCode{}).Interactive(ctx, dir)
	if err != nil {
		return fail(err)
	}
	if cmd.Path != executable {
		return fail(changed)
	}
	args, err := terminal.SessionArgs(ctx, cmd.Path, dir)
	if err != nil {
		return fail(err)
	}
	cmd.Args = append(cmd.Args, args...)
	return cmd, held, nil
}
