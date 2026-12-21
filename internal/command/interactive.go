package command

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"github.com/procris/ProjectHub/internal/terminal"
)

// Interactive plans deliberately keep rendered values out of the run journal.
// Only the digests and the exact target identity survive a restart.
type Interactive struct {
	ID, Action, Prompt, Dir, Profile, Mode, Executable, Pin string
	Args                                                    map[string]string
	plan                                                    Plan
	launch                                                  terminal.Plan
	seal                                                    string
}

func (s *Service) ProfilePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "projecthub", Seal([]string{s.Store.Home, s.Store.Machine}), "terminal"), nil
}
func (s *Service) Profile() (string, error) {
	path, err := s.ProfilePath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}
func (s *Service) SetProfile(name string) error {
	path, err := s.ProfilePath()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "terminal-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(name)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

// An empty pin never executes even a capability probe.
func (s *Service) InteractivePlan(q Request, mode, pin string) (Interactive, error) {
	var x Interactive
	bad := errors.New("INVALID_INTERACTIVE_REQUEST")
	if q.Transfer != nil || q.Release != nil || len(q.Repos) > 1 || len(q.Files)+len(q.Branches)+len(q.SkipBump) > 0 || q.Message != "" || s.busy() {
		return x, bad
	}
	c := s.Store.Load()
	p := c.Find(q.Project)
	if p == nil || p.Invalid || p.Stage == "archived" {
		return x, bad
	}
	if q.Task != nil && (q.Task.Scope != "project" || q.Task.Owner != p.ID || p.Task(q.Task.ID) == nil) {
		return x, errors.New("INVALID_TASK")
	}
	e, err := lookup(s.List(p), q.Name)
	if err != nil || e.Key != q.Name || e.Problem != "" {
		return x, bad
	}
	d := e.Def
	id := e.Repo
	if len(q.Repos) == 1 {
		if q.Repos[0] == "" || id != "" && id != q.Repos[0] {
			return x, bad
		}
		id = q.Repos[0]
	}
	var repo *Repo
	if id != "" {
		repo = p.Repo(id)
		if repo == nil || repo.Inactive {
			return x, errors.New("INVALID_TARGET")
		}
		repo.Dir, err = platform.Resolve(repo.Path, c.Machine.Roots)
		if err != nil || !directory(repo.Dir) {
			return x, errors.New("INVALID_CWD")
		}
		x.Dir = repo.Dir
		repo.Path = x.Dir
	}
	values := Values(p, repo, q.Task)
	var configuredProfile string
	switch d.Executor {
	case "internal":
		a, ok := actions.Lookup(d.Action)
		if !ok || !a.Saved {
			return x, bad
		}
		x.Action = a.Phrase
		x.Args = map[string]string{}
		for _, arg := range a.Args {
			if arg.Default != "" {
				x.Args[arg.Name] = arg.Default
			}
		}
		for k, v := range d.Arguments {
			x.Args[k], err = Render(v, values)
			if err != nil {
				return x, err
			}
		}
		if err = actions.Validate(a, x.Args, false); err != nil {
			return x, err
		}
		if x.Args["project"] != "" && x.Args["project"] != p.ID {
			return x, bad
		}
		if (x.Action == "create task" || x.Action == "create workspace-task") && strings.TrimSpace(x.Args["title"]) == "" {
			return x, errors.New("Title is required")
		}
	case "prompt":
		switch d.Cwd {
		case "workspace":
			if repo != nil {
				return x, bad
			}
			x.Dir, err = filepath.EvalSymlinks(s.Store.Home)
		case "custom":
			x.Dir, err = customDir(d, x.Dir, c.Machine.Roots)
		case "repo":
			if repo == nil {
				return x, errors.New("SELECT_REPOSITORY")
			}
		default:
			return x, bad
		}
		if err != nil || !filepath.IsAbs(x.Dir) || !directory(x.Dir) || Safe(x.Dir) != x.Dir {
			return x, errors.New("INVALID_CWD")
		}
		x.Prompt, err = Render(Body(e.Text), values)
		if err != nil {
			return x, err
		}
		if strings.TrimSpace(x.Prompt) == "" {
			return x, bad
		}
		if len(x.Prompt) > 12000 {
			return x, errors.New("Shorten the prompt to 12000 UTF-8 bytes and the executable path to 4000 bytes")
		}
		x.Mode = mode
		x.Profile, err = s.Profile()
		configuredProfile = x.Profile
		if err != nil {
			return x, err
		}
		x.Executable, err = binary("opencode", x.Dir)
		if err != nil {
			return x, err
		}
		x.Pin, err = fileHash(x.Executable)
		if err != nil {
			return x, err
		}
		if pin != "" {
			if pin != x.Pin {
				return x, errors.New("EXECUTABLE_CHANGED")
			}
			x.launch, err = terminal.Prepare(x.Profile, mode, x.Executable, x.Dir, x.Prompt, repo != nil)
			if err != nil {
				return x, err
			}
			x.Profile = x.launch.Profile
		}
	default:
		return x, bad
	}
	if id == "" {
		id = "workspace"
	}
	x.ID = markdown.Fresh("command_run").ID
	x.plan = Plan{Schema: 1, Request: q, Project: p.ID, Command: e.Key, Title: redact(e.Title), Steps: []string{d.Executor}, Participants: []Participant{{ID: id}}, Source: Seal([]any{p.Hash, c.Machine.Roots, e.Hash, x.Args, x.Action, x.Dir, configuredProfile, x.Profile, x.Mode, x.Pin, x.launch.Digest, x.Prompt})}
	x.plan.Fingerprint = x.plan.seal()
	x.seal = Seal([]any{x, x.plan.Fingerprint})
	return x, nil
}

func (s *Service) ConfirmInteractive(ctx context.Context, x Interactive) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if x.seal == "" || x.seal != Seal([]any{x, x.plan.seal()}) || x.plan.Has("prompt") && x.launch.Digest == "" {
		return "", errors.New("INVALID_APPROVAL")
	}
	if old, err := s.Show(x.ID); err == nil {
		if old.Plan.Fingerprint != x.plan.Fingerprint {
			return "", errors.New("COMMAND_DRIFT")
		}
		return s.ReconcileInteractive(old.ID)
	}
	fresh, err := s.InteractivePlan(x.plan.Request, x.Mode, x.Pin)
	if err != nil {
		return "", err
	}
	if fresh.plan.Fingerprint != x.plan.Fingerprint || fresh.Executable != x.Executable {
		return "", errors.New("COMMAND_DRIFT")
	}
	if x.plan.Has("prompt") {
		if err := lease.Check(x.Dir); err != nil {
			return "", err
		}
	}
	run, err := s.start(x.plan, x.ID)
	if err != nil {
		return "", err
	}
	event := func(step, state string) error {
		return s.append(&run, EventRecord{Step: step, State: state, Repo: x.plan.Participants[0].ID})
	}
	if err = event(x.plan.Steps[0], "planned"); err != nil {
		return "", err
	}
	if x.plan.Has("prompt") {
		if err = event("launch", "requested"); err != nil {
			return "", err
		}
		var startedErr error
		err = fresh.launch.Launch(ctx, func() { startedErr = event("launch", "started") })
		if errors.Is(err, terminal.ErrUncertain) || startedErr != nil {
			return "", errors.New("COMMAND_UNCERTAIN")
		}
		if err == nil {
			if err = event("launch", "exited"); err != nil {
				return "", err
			}
		}
	} else if x.Action == "create task" || x.Action == "create workspace-task" {
		if err = event(x.Action, "intent"); err != nil {
			return "", err
		}
		at := s.Now().UTC()
		meta := Meta{Doc: Doc{ID: x.ID, Schema: 1, Kind: "task", Body: x.Args["body"]}, Title: x.Args["title"], Created: at, Updated: at}
		status, priority := x.Args["status"], x.Args["priority"]
		if status == "" {
			status = "todo"
		}
		if priority == "" {
			priority = "normal"
		}
		if x.Action == "create task" {
			err = s.Store.Save(&Task{Meta: meta, Project: x.plan.Project, Status: status, Priority: priority})
		} else {
			meta.Kind = "workspace_task"
			err = s.Store.SaveWorkspaceTask(&WorkspaceTask{Meta: meta, Status: status, Priority: priority})
		}
		if err != nil {
			return "", err
		}
	}
	if err != nil {
		return "", errors.Join(err, event("finish", "failed"))
	}
	return x.ID, event("finish", "succeeded")
}

// Reconcile only positive publication evidence. Never start a child here.
func (s *Service) ReconcileInteractive(id string) (string, error) {
	r, err := s.Show(id)
	if err != nil {
		return "", err
	}
	if r.State == "succeeded" {
		return id, nil
	}
	if r.Plan.Has("internal") && len(r.Events) > 0 {
		last := r.Events[len(r.Events)-1]
		found := false
		if last.State == "intent" && last.Step == "create task" {
			p := s.Store.Load().Find(r.Project)
			found = p != nil && p.Task(id) != nil
		} else if last.State == "intent" && last.Step == "create workspace-task" {
			rows, e := s.Store.WorkspaceTasks()
			if e != nil {
				return "", e
			}
			for _, row := range rows {
				if row.ID == id {
					found = true
				}
			}
		}
		if found {
			return id, s.append(&r, EventRecord{Step: "finish", State: "succeeded"})
		}
	}
	return "", fmt.Errorf("COMMAND_REVIEW_REQUIRED: %s", id)
}
