package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/platform"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Supervisor struct {
	*Coordinator
	Executable string
}
type Ticket struct {
	Job       Job
	Binding   string
	Plan      command.Plan
	Prompt    string
	AgentPath string
	AgentHash string
	Original  string
	Nonce     string
}

func (s *Supervisor) List(project string) []Job {
	var jobs []Job
	for _, p := range s.Load().Projects {
		if project == "" || p.ID == project {
			for _, j := range s.Ledger(p).Jobs {
				jobs = append(jobs, s.live(j))
			}
		}
	}
	return jobs
}
func (s *Supervisor) live(j Job) Job {
	if j.State == "running" || j.State == "cancelling" || j.State == "starting" || j.State == "cleaning" {
		if j.Machine != s.Machine || j.Worker == "" || workerIdentity(j.PID) != j.Worker || s.Now().Sub(j.Heartbeat) > 15*time.Second {
			j.State = "unknown"
		}
	}
	return j
}
func (s *Supervisor) Get(id string) (Job, error) {
	for _, j := range s.List("") {
		if j.ID == id {
			return j, nil
		}
	}
	return Job{}, invalid
}
func (s *Supervisor) update(j Job, fn func(*Job) error) error {
	return s.Coordinate(j.Project, func(l *markdown.Ledger) error {
		for _, curr := range l.Jobs {
			if curr.ID == j.ID && curr.Machine == s.Machine {
				if curr.Root != j.Root || curr.SHA != j.SHA || curr.Common != j.Common || curr.Attempt != j.Attempt || curr.Project != j.Project || curr.Repo != j.Repo || curr.Task != j.Task || curr.Campaign != j.Campaign || curr.Item != j.Item {
					return blocked
				}
				if e := fn(&curr); e != nil {
					return e
				}
				return l.SaveJob(curr)
			}
		}
		return invalid
	})
}
func (s *Supervisor) Cancel(id string) error {
	j, e := s.Get(id)
	if e != nil {
		return e
	}
	return s.update(j, func(j *Job) error {
		if s.live(*j).State != "running" {
			return blocked
		}
		j.State = "cancelling"
		return nil
	})
}
func (s *Supervisor) Location(ctx context.Context, j Job) (Job, string, error) {
	cat := s.Load()
	p := cat.Find(j.Project)
	if p == nil || p.Repo(j.Repo) == nil || p.Repo(j.Repo).Inactive || !SHA(j.SHA) || !ID(j.ID) {
		return j, "", invalid
	}
	original, e := platform.Resolve(p.Repo(j.Repo).Path, cat.Machine.Roots)
	if e != nil {
		return j, "", e
	}
	if _, e = gitcli.Resolve(ctx, original, j.SHA); e != nil {
		return j, "", e
	}
	j.Root, e = command.ManagedPath(j.ID)
	if e != nil {
		return j, "", e
	}
	j.Common, e = command.Common(ctx, original)
	if e != nil {
		return j, "", e
	}
	for _, dir := range []string{s.Home, original, j.Common} {
		rel, e := filepath.Rel(dir, j.Root)
		if e == nil && filepath.IsLocal(rel) {
			return j, "", blocked
		}
	}
	j.Machine = s.Machine
	j.State = "queued"
	j.Heartbeat = s.Now()
	return j, original, nil
}
func (s *Supervisor) ForAttempt(ctx context.Context, ev Observation) (Job, string, error) {
	v, e := s.Show(ev.Campaign)
	if e != nil {
		return Job{}, "", e
	}
	d := v.Find(ev.Item)
	if d == nil || v.Cancelled || d.Attempt != ev.Attempt || d.State != "uncertain" || d.Job != ev.Job || d.Method == "manual" {
		return Job{}, "", blocked
	}
	return s.Location(ctx, Job{Doc: Doc{ID: ev.Job, Kind: "release_job", Schema: 1}, Project: d.Project, Repo: d.Repo, Campaign: ev.Campaign, Item: d.ID, Attempt: d.Attempt, SHA: d.SHA, Task: v.Plan.Task})
}
func (s *Supervisor) ForTask(ctx context.Context, p *Project, d *Draft) (Job, string, error) {
	if _, before, e := s.validateTask(ctx, p, d); e != nil {
		return Job{}, "", e
	} else if before.NoGit {
		return Job{}, "", errors.New(i18n.T("Background jobs require a Git worktree. Use L to run in the source folder"))
	} else if before.Head != p.Repo(d.Repo).Head {
		return Job{}, "", blocked
	}
	return s.Location(ctx, Job{Doc: markdown.Fresh("release_job"), Project: p.ID, Task: d.Task.ID, Repo: d.Repo, SHA: p.Repo(d.Repo).Head})
}
func worktree(ctx context.Context, original string, args ...string) error {
	if filters, e := gitcli.Evidence(ctx, original, "checkout-filters"); e != nil || filters != "" {
		return blocked
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "submodule.recurse=false", "worktree"}, args...)...)
	cmd.Dir = original
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return errors.New("WORKTREE_OPERATION_FAILED")
	}
	return nil
}

// Setup owns a short administration phase. Execution takes its own lease.
func (s *Supervisor) Setup(ctx context.Context, j Job) error {
	fresh, original, e := s.Location(ctx, j)
	if e != nil || fresh.Root != j.Root || fresh.Common != j.Common || j.Machine != s.Machine {
		return blocked
	}
	held, e := lease.Acquire(original)
	if e != nil {
		return e
	}
	defer held.Release()
	if j.Campaign != "" {
		checked, _, e := s.ForAttempt(ctx, Observation{Campaign: j.Campaign, Item: j.Item, Attempt: j.Attempt, Job: j.ID})
		if e != nil || checked.Project != j.Project || checked.Repo != j.Repo || checked.SHA != j.SHA || checked.Task != j.Task {
			return blocked
		}
	} else if p := s.Load().Find(j.Project); p == nil || p.Task(j.Task) == nil {
		return invalid
	}
	base := filepath.Dir(j.Root)
	if e = os.MkdirAll(base, 0700); e != nil {
		return e
	}
	if real, e := filepath.EvalSymlinks(base); e != nil || real != base {
		return blocked
	}
	if _, e = os.Lstat(j.Root); !os.IsNotExist(e) {
		return blocked
	}
	if e = s.Coordinate(j.Project, func(l *markdown.Ledger) error {
		if j.Hash != "" || j.State != "queued" {
			return blocked
		}
		for _, other := range l.Jobs {
			if other.ID == j.ID || other.Task != "" && other.Task == j.Task && other.Campaign == "" && j.Campaign == "" && other.State != "cleaned" {
				return blocked
			}
		}
		return l.SaveJob(j)
	}); e != nil {
		return e
	}
	args := []string{"add", "--detach", j.Root, j.SHA}
	if j.Campaign == "" {
		args = []string{"add", "-b", "phub/" + j.ID, j.Root, j.SHA}
	}
	if e = worktree(ctx, original, args...); e == nil {
		e = command.CheckTree(ctx, j, original, true)
	}
	if e == nil {
		e = s.ownership(j, true)
	}
	if e != nil {
		_ = s.update(j, func(v *Job) error { v.State = "unknown"; return nil })
	}
	return e
}

// Ownership is local. Imported Markdown cannot authorize removal of a checkout.
func (s *Supervisor) ownership(j Job, create bool) error {
	expected, e := command.ManagedPath(j.ID)
	if e != nil || expected != j.Root {
		return blocked
	}
	path := expected + ".owner"
	key := Seal([]string{s.Home, s.Machine, j.Project, j.Repo, j.Campaign, j.Attempt, j.Item, j.Task, j.Root, j.Common, j.SHA})
	if !create {
		data, e := os.ReadFile(path)
		if e != nil || string(data) != key {
			return blocked
		}
		return nil
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString(key)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	return e
}
func (s *Supervisor) Cleanup(ctx context.Context, id string) error {
	j, e := s.Get(id)
	if e != nil {
		return e
	}
	if j.State != "failed" && j.State != "succeeded" && j.State != "cancelled" && j.State != "queued" {
		return blocked
	}
	fresh, original, e := s.Location(ctx, j)
	if e != nil || fresh.Root != j.Root || j.Machine != s.Machine || fresh.Common != j.Common {
		return blocked
	}
	held, e := lease.Acquire(original)
	if e != nil {
		return e
	}
	defer held.Release()
	if e = command.CheckTree(ctx, j, original, true); e != nil || s.ownership(j, false) != nil {
		return errors.New("PRESERVE_WORKTREE")
	}
	if e = s.update(j, func(v *Job) error {
		if v.State != j.State {
			return blocked
		}
		v.State = "cleaning"
		return nil
	}); e != nil {
		return e
	}
	e = worktree(ctx, original, "remove", j.Root)
	state := "cleaned"
	if e != nil {
		state = "unknown"
	} else {
		_ = os.Remove(j.Root + ".owner")
	}
	if err := s.update(j, func(v *Job) error { v.State = state; return nil }); err != nil {
		return err
	}
	return e
}
func (s *Supervisor) Review(ctx context.Context, id, prompt string) (Ticket, error) {
	j, e := s.Get(id)
	if e != nil {
		return Ticket{}, e
	}
	t := Ticket{Job: j, Prompt: prompt}
	cat := s.Load()
	p := cat.Find(j.Project)
	if p == nil || p.Repo(j.Repo) == nil || j.Machine != s.Machine || j.Task != "" && p.Task(j.Task) == nil {
		return t, invalid
	}
	t.Original, e = platform.Resolve(p.Repo(j.Repo).Path, cat.Machine.Roots)
	if e != nil || command.CheckTree(ctx, j, t.Original, true) != nil || s.ownership(j, false) != nil {
		return t, blocked
	}
	var taskHash string
	if j.Task != "" {
		taskHash = p.Task(j.Task).Hash
	}
	t.Binding = Seal([]string{cat.Machine.Hash, cat.Workspace.Hash, p.Hash, taskHash, t.Original})
	if j.Campaign != "" {
		v, e := s.Show(j.Campaign)
		if e != nil {
			return t, e
		}
		d := v.Find(j.Item)
		if d == nil || v.Cancelled || d.Attempt != j.Attempt || d.Job != j.ID || d.State != "uncertain" || d.SHA != j.SHA || d.Repo != j.Repo || v.Plan.Task != j.Task || d.Run != "" {
			return t, blocked
		}
		h, e := s.binding(cat, p, d.ReleaseItem, j.Task)
		if e != nil || d.Binding != h {
			return t, blocked
		}
		if d.Method != "opencode" {
			b := &command.ReleaseBinding{Stream: d.Stream, Campaign: j.Campaign, Item: d.ID, Attempt: d.Attempt, Job: j.ID, SHA: d.SHA, Root: j.Root, Common: j.Common, Method: d.Method, PlanHash: v.Plan.Fingerprint, Artifact: d.Artifact}
			q := command.Request{Project: j.Project, Name: d.Method, Repos: []string{d.Repo}, Release: b}
			if j.Task != "" {
				q.Task = &command.TaskRef{Scope: "project", Owner: j.Project, ID: j.Task}
			}
			t.Plan, e = s.Commands.Plan(ctx, q)
			if e != nil || len(t.Plan.Blockers) > 0 {
				return t, blocked
			}
			return t, nil
		}
		t.Prompt = fmt.Sprintf("Project %s, repository %s, component %s, target %s, criterion %s. Scope: only this approved deployment at %s. Do not change revisions. Report the actual outcome using: phub release report --campaign %s --item %s --attempt %s --source agent --event-id EVENT_ID --result RESULT --sha ACTUAL_SHA --version BUILD_ID --occurred-at RFC3339 --evidence EVIDENCE_URL", d.Project, d.Repo, d.Component, d.Target, d.Criterion, d.SHA, j.Campaign, d.ID, j.Attempt)
		if d.Artifact != "" {
			t.Prompt += " --artifact ACTUAL_ARTIFACT\nExpected artifact: " + d.Artifact
		}
		if j.Task != "" {
			task := p.Task(j.Task)
			t.Prompt += "\nTask: " + task.ID + "\nSelected resource IDs: " + strings.Join(task.Resources, ", ")
		}
		t.Prompt += "\nUse success only for a verified external outcome. Otherwise report started, failed or cancelled. Do not confirm, change plans or run other ProjectHub operations."
	} else if strings.TrimSpace(prompt) == "" {
		return t, invalid
	}
	t.AgentPath, e = exec.LookPath("opencode")
	if e != nil || !filepath.IsAbs(t.AgentPath) {
		return t, errors.New("OPENCODE_UNAVAILABLE")
	}
	t.AgentPath, e = filepath.EvalSymlinks(t.AgentPath)
	if e != nil {
		return t, e
	}
	b, e := os.ReadFile(t.AgentPath)
	if e != nil {
		return t, e
	}
	t.AgentHash = Seal(b)
	return t, nil
}
func (t Ticket) Seal() string {
	return Seal([]string{t.Job.ID, t.Job.Project, t.Job.Repo, t.Job.Task, t.Job.Attempt, t.Job.Root, t.Job.Common, t.Job.SHA, t.Binding, t.Plan.Fingerprint, t.AgentPath, t.AgentHash, t.Prompt})
}
func (t Ticket) Lines() []string {
	lines := []string{t.Job.ID, t.Job.Root, t.Job.SHA, t.Seal()}
	if t.AgentPath != "" {
		return append(lines, t.AgentPath, t.Prompt)
	}
	return append(lines, t.Plan.Lines()...)
}
func tokenFile(id string) (string, error) {
	if !ID(id) {
		return "", invalid
	}
	cache, e := os.UserCacheDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(cache, "projecthub", "grants", id), nil
}

// A private pipe carries the prompt; portable job files contain no grant.
func (s *Supervisor) Launch(ctx context.Context, t Ticket, background bool) error {
	if t.Job.State != "queued" {
		return blocked
	}
	if background && runtime.GOOS != "linux" {
		return errors.New("UNSUPPORTED_SUPERVISION")
	}
	if e := s.update(t.Job, func(v *Job) error {
		if v.State != "queued" {
			return blocked
		}
		v.State = "starting"
		return nil
	}); e != nil {
		return e
	}
	if !background {
		return s.run(ctx, t)
	}
	t.Nonce = markdown.Fresh("nonce").ID
	grant, e := tokenFile(t.Nonce)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(grant), 0700); e != nil {
		return e
	}
	b, e := json.Marshal(t)
	if e != nil || len(b) > 1<<20 {
		return invalid
	}
	f, e := os.OpenFile(grant, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString(Seal([]any{s.Home, s.Machine, b}))
	f.Close()
	if e != nil {
		return e
	}
	exe := s.Executable
	if exe == "" {
		exe, e = os.Executable()
		if e != nil {
			return e
		}
	}
	cmd := exec.Command(exe, "--home", s.Home, "_worker")
	cmd.Stdin = bytes.NewReader(b)
	detach(cmd)
	if e = cmd.Start(); e != nil {
		os.Remove(grant)
		return e
	}
	go func() { _ = cmd.Wait() }()
	// Keep the launching terminal alive until the worker has consumed its grant.
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-timer.C:
			os.Remove(grant)
			return blocked
		case <-ctx.Done():
			os.Remove(grant)
			return ctx.Err()
		case <-tick.C:
			if _, e := os.Stat(grant); os.IsNotExist(e) {
				return nil
			}
		}
	}
}
func (s *Supervisor) Worker(ctx context.Context, r io.Reader) error {
	if r == nil || runtime.GOOS != "linux" {
		return blocked
	}
	b, e := io.ReadAll(io.LimitReader(r, 1<<20+1))
	var t Ticket
	if e != nil || len(b) > 1<<20 || json.Unmarshal(b, &t) != nil {
		return invalid
	}
	path, e := tokenFile(t.Nonce)
	if e != nil {
		return e
	}
	expected, e := os.ReadFile(path)
	if e != nil || string(expected) != Seal([]any{s.Home, s.Machine, b}) || os.Remove(path) != nil {
		return blocked
	}
	err := s.run(ctx, t)
	if cfg, e := s.Settings(); e == nil && cfg.Notifications.Desktop {
		a := App{Store: s.Store, Commands: s.Commands, Delivery: s.Coordinator, Jobs: s, Config: cfg}
		if e = a.Notify(ctx, a.Scan(ctx, t.Job.Project), time.Now()); e != nil && err == nil {
			return e
		}
	}
	return err
}
func (s *Supervisor) run(parent context.Context, t Ticket) error {
	j := t.Job
	pid := os.Getpid()
	worker := workerIdentity(pid)
	if worker == "" {
		return blocked
	}
	if e := s.update(j, func(v *Job) error {
		if v.State != "starting" {
			return blocked
		}
		v.State = "running"
		v.Worker = worker
		v.PID = pid
		v.Heartbeat = s.Now()
		return nil
	}); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Hour)
	defer cancel()
	var wg sync.WaitGroup
	// Command preflight refuses a busy Markdown store. Do not contend with
	// our own read-only binding checks by writing heartbeats before spawn.
	var started atomic.Bool
	done := make(chan struct{})
	wg.Go(func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !started.Load() {
					curr, e := s.Get(j.ID)
					if e != nil || curr.Worker != worker || curr.State != "running" {
						cancel()
						return
					}
					continue
				}
				if e := s.update(j, func(v *Job) error {
					if v.Worker != worker || v.State != "running" {
						return blocked
					}
					v.Heartbeat = s.Now()
					return nil
				}); e != nil {
					cancel()
					return
				}
			}
		}
	})
	fresh, e := s.Review(ctx, j.ID, t.Prompt)
	state := "failed"
	runID := ""
	agentID := ""
	if e == nil && fresh.Seal() == t.Seal() {
		if fresh.AgentPath != "" {
			var held *lease.Lease
			held, e = lease.Acquire(j.Root)
			if e == nil {
				check, err := s.Review(ctx, j.ID, t.Prompt)
				e = err
				if e == nil && check.Seal() != t.Seal() {
					e = blocked
				}
				stopped := true
				if e == nil {
					var cmd *exec.Cmd
					cmd, e = (OpenCode{}).Command(ctx, j.Root, "run", fresh.Prompt)
					if e == nil {
						cmd.Path = fresh.AgentPath
						cmd.Env = append(os.Environ(), "PHUB_HOME="+s.Home)
					}
					var agent AgentRun
					if e == nil && j.Campaign == "" {
						agent = AgentRun{Doc: markdown.Fresh("run"), Task: j.Task, Project: j.Project, Repo: j.Repo, Tool: "opencode", Mode: "run", Start: s.Now(), Status: "unverified", Before: j.SHA}
						agent.ID = "run-" + agent.ID
						agentID = agent.ID
						e = s.Save(&agent)
					}
					if e == nil {
						started.Store(true)
						e, stopped = command.RunChild(ctx, cmd, time.Hour)
						if agentID != "" && stopped {
							agent.End = s.Now()
							agent.Status = "success"
							if e != nil {
								agent.Status = "failed"
							}
							if ctx.Err() != nil {
								agent.Status = "cancelled"
							}
							agent.After, _ = gitcli.Evidence(context.Background(), j.Root, "head", "HEAD")
							if err := s.Save(&agent); err != nil {
								e = err
							}
						}
					}
				}
				if stopped {
					held.Release()
				} else {
					state = "unknown"
					e = blocked
				}
			}
		} else {
			allowed := map[string]bool{"trust": true, "local": true}
			r := s.Commands.Execute(ctx, fresh.Plan, func(_ context.Context, v command.Review) bool {
				if !allowed[v.Stage] || v.Plan.Fingerprint != t.Plan.Fingerprint || v.Plan.Request.Release == nil || v.Plan.Request.Release.Job != j.ID {
					return false
				}
				delete(allowed, v.Stage)
				return true
			}, func(p command.Progress) {
				if p.Started {
					started.Store(true)
				}
			})
			runID = r.ID
			if r.State != "succeeded" {
				e = fmt.Errorf("%w: %s %s", blocked, r.State, r.Code)
			}
			if r.State == "uncertain" {
				state = "unknown"
			}
		}
	} else {
		e = blocked
	}
	close(done)
	wg.Wait()
	if e == nil {
		state = "succeeded"
	} else if ctx.Err() != nil && state != "unknown" {
		state = "cancelled"
	}
	head, _ := gitcli.Evidence(context.Background(), j.Root, "head", "HEAD")
	if err := s.update(j, func(v *Job) error {
		if v.Worker != worker {
			return blocked
		}
		v.State = state
		v.Head = head
		v.Run = runID
		v.Agent = agentID
		v.Heartbeat = s.Now()
		return nil
	}); err != nil {
		return err
	}
	if j.Campaign != "" {
		if err := s.Coordinate(j.Project, func(l *markdown.Ledger) error {
			raw := l.Find(j.Campaign)
			if raw == nil {
				return invalid
			}
			d := projectView(l.Project, *raw).Find(j.Item)
			if d == nil {
				return invalid
			}
			ev := s.observation(*d, j.Campaign, "process")
			ev.Job = j.ID
			ev.Attempt = j.Attempt
			ev.Command = runID
			ev.Result = state
			return l.Observe(ev)
		}); err != nil {
			return err
		}
	}
	return e
}
