package command

import (
	"context"
	"errors"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/platform"
	"slices"
	"strings"
)

type execution struct {
	reserved string
	*Service
	ctx                   context.Context
	r                     Result
	approve               Approve
	progress              func(Progress)
	orphan, journalFailed bool
	resume                bool
}

func (x *execution) send(repo, step, output string) {
	if x.progress != nil {
		x.progress(Progress{Run: x.r.ID, Repo: repo, Step: step, Output: output})
	}
}
func (x *execution) ask(stage string, details []string) bool {
	if x.ctx.Err() != nil || x.approve == nil {
		return false
	}
	p := x.r.Plan
	return x.approve(x.ctx, Review{stage, p, details}) && x.ctx.Err() == nil && p.seal() == p.Fingerprint
}
func (x *execution) log(e EventRecord) error {
	if x.journalFailed || x.Service.append(&x.r, e) != nil {
		x.journalFailed = true
		return errors.New("JOURNAL_FAILED")
	}
	x.send(e.Repo, e.Step, e.State+" "+e.Code)
	return nil
}
func (x *execution) last(repo, step string) EventRecord {
	for i := len(x.r.Events) - 1; i >= 0; i-- {
		e := x.r.Events[i]
		if e.Step == step && e.Repo == repo {
			return e
		}
	}
	return EventRecord{}
}
func (x *execution) failed(id, step, code string) error {
	if err := x.log(EventRecord{Repo: id, Step: step, State: "failed", Code: code}); err != nil {
		return err
	}
	return errors.New(code)
}
func (x *execution) finish(state, code string) Result {
	if x.r.ID != "" {
		if err := x.log(EventRecord{Step: "finish", State: state, Code: code}); err != nil {
			state = "uncertain"
			code = "COMMAND_UNCERTAIN"
		}
	}
	x.r.State = state
	x.r.Code = code
	return x.r
}
func (x *execution) stop(err error) Result {
	if !x.journalFailed {
		_ = x.log(EventRecord{Step: "error", State: "failed", Code: err.Error()})
	}
	if x.ctx.Err() != nil {
		return x.finish("cancelled", "COMMAND_UNCERTAIN")
	}
	if strings.HasSuffix(err.Error(), "_DRIFT") {
		return x.finish("blocked", "COMMAND_DRIFT")
	}
	switch err.Error() {
	case "TIMEOUT", "CHILD_UNCERTAIN", "JOURNAL_FAILED", "REMOTE_UNCERTAIN":
		return x.finish("uncertain", "COMMAND_UNCERTAIN")
	case "DRIFT":
		return x.finish("blocked", "COMMAND_DRIFT")
	}
	return x.finish("failed", "COMMAND_PARTIAL")
}
func (s *Service) Execute(ctx context.Context, p Plan, a Approve, progress func(Progress)) Result {
	return s.ExecuteReserved(ctx, p, "", a, progress)
}
func (s *Service) ExecuteReserved(ctx context.Context, p Plan, id string, a Approve, progress func(Progress)) Result {
	r := Result{Schema: 1, Plan: p, Project: p.Project, Command: p.Command, State: "blocked", Code: "COMMAND_DRIFT"}
	if p.Has("internal") || p.Has("prompt") || p.Fingerprint == "" || p.seal() != p.Fingerprint || len(p.Blockers) > 0 {
		return r
	}
	if len(p.Participants) == 0 {
		r.State = "skipped"
		r.Code = ""
		return r
	}
	if id != "" && !domain.ID(id) {
		return r
	}
	x := execution{Service: s, ctx: ctx, r: r, approve: a, progress: progress, reserved: id}
	return x.run()
}
func (s *Service) Resume(ctx context.Context, id, message string, a Approve, progress func(Progress)) Result {
	r, err := s.Show(id)
	if r.Plan.Request.Release != nil {
		r.State = "blocked"
		r.Code = "RECONCILE_CAMPAIGN"
		return r
	}
	if err != nil {
		return Result{State: "blocked", Code: "INVALID_JOURNAL"}
	}
	if r.State == "succeeded" || r.State == "finished_local" {
		return r
	}
	if r.Plan.Has("internal") || r.Plan.Has("prompt") {
		r.State, r.Code = "blocked", "COMMAND_REVIEW_REQUIRED"
		return r
	}
	r.Plan.Request.Message = message
	x := execution{Service: s, ctx: ctx, r: r, approve: a, progress: progress, resume: true}
	return x.run()
}
func (x *execution) resolve(t Participant) (Participant, error) {
	bad := errors.New("DRIFT")
	p := x.r.Plan
	if p.seal() != p.Fingerprint || p.Project != p.Request.Project || p.Command != p.Request.Name || x.busy() {
		return t, bad
	}
	if p.Request.Transfer != nil {
		if p.Copy == nil || len(p.Participants) != 1 || t.Git != nil || len(t.Programs) != 0 || !slices.Equal(p.Steps, []string{"transfer"}) {
			return t, bad
		}
		return t, nil
	}
	c := x.Store.Load()
	pr := c.Find(p.Project)
	if pr == nil {
		return t, bad
	}
	entries := x.List(pr)
	d, err := lookup(entries, p.Command)
	if err != nil || d.Problem != "" || p.Source != source(pr, c, d, p.Request.Task, x.Store.Machine) {
		return t, errors.New("SOURCE_DRIFT")
	}
	if d.Repo != "" && d.Repo != t.ID || d.Def.Cwd == "workspace" && t.ID != "workspace" {
		return t, bad
	}
	if task := p.Request.Task; task != nil && (task.Scope != "project" || task.Owner != p.Project || pr.Task(task.ID) == nil) {
		return t, bad
	}
	var steps []string
	if d.Def.Executor == "process" {
		steps = []string{"process"}
	} else {
		for _, step := range d.Def.Steps {
			steps = append(steps, step.Use)
		}
	}
	if !slices.Equal(steps, p.Steps) {
		return t, bad
	}
	path := x.Store.Home
	if d.Def.mapped() && d.Repo == "" && len(p.Request.Repos) == 0 {
		if t.ID != "custom" {
			return t, bad
		}
		path = d.Def.CwdPath
	} else if d.Def.Cwd != "workspace" {
		repo := pr.Repo(t.ID)
		if repo == nil || repo.Inactive {
			return t, bad
		}
		path = repo.Path
	}
	root, err := platform.Resolve(path, c.Machine.Roots)
	if b := p.Request.Release; b != nil && err == nil {
		root, err = x.boundRoot(x.ctx, *b, pr, root)
	}
	if err != nil || root != t.Root {
		return t, errors.New("ROOT_DRIFT")
	}
	if t.Git != nil {
		conf, err := effective(x.ctx, t.Root)
		if err != nil || conf != t.Git.Config {
			return t, errors.New("GIT_CONFIG_DRIFT")
		}
		if t.Git.Remote != "" {
			url, err := destination(x.ctx, t.Root, t.Git.Remote)
			if err != nil || url != t.Git.URL {
				return t, bad
			}
		}
	}
	t.Programs = slices.Clone(t.Programs)
	for i, v := range t.Programs {
		e, err := lookup(entries, v.Key)
		if err != nil || e.Problem != "" || e.Def.Executor != "process" || e.Repo != "" && e.Repo != t.ID {
			return t, bad
		}
		actual, err := resolve(x.ctx, e, pr, t, p.Request, x.Store.Home, c.Machine.Roots)
		if err != nil || actual.Hash != v.Hash || v.Exe != actual.Exe || v.Dir != actual.Dir {
			return t, errors.New("PROGRAM_DRIFT")
		}
		actual.Stage = v.Stage
		t.Programs[i] = actual
	}
	return t, nil
}
func (x *execution) recheck(t Participant) error {
	if x.ctx.Err() != nil {
		return x.ctx.Err()
	}
	_, err := x.resolve(t)
	return err
}
func (x *execution) run() Result {
	p := &x.r.Plan
	block := func(code string) Result { r := x.r; r.State = "blocked"; r.Code = code; return r }
	if x.approve == nil {
		return block("APPROVAL_REQUIRED")
	}
	var roots []string
	for i, t := range p.Participants {
		if t.Git != nil && t.Git.Commit && x.last(t.ID, "commit").State != "succeeded" {
			if strings.TrimSpace(p.Request.Message) == "" {
				return block("MESSAGE_REQUIRED")
			}
			if p.MessageHash != digest([]byte(p.Request.Message)) {
				return block("MESSAGE_MISMATCH")
			}
		}
		resolved, err := x.resolve(t)
		if err != nil {
			r := block("COMMAND_DRIFT")
			r.Detail = t.ID + ":" + err.Error()
			return r
		}
		p.Participants[i] = resolved
		roots = append(roots, t.Root)
		for _, v := range resolved.Programs {
			roots = append(roots, v.Dir)
			if v.worktree != "" {
				roots = append(roots, v.worktree, v.common)
			}
		}
	}
	for _, t := range p.Participants {
		for _, v := range t.Programs {
			key := fingerprint([]string{v.Hash, p.Source, p.Project, t.ID})
			x.mu.Lock()
			known := x.trusted[key]
			x.mu.Unlock()
			if !known || x.resume {
				if !x.ask("trust", []string{v.Key, v.Hash}) {
					return block("TRUST_REQUIRED")
				}
				x.mu.Lock()
				x.trusted[key] = true
				x.mu.Unlock()
			}
		}
	}
	if p.Request.Transfer != nil {
		if !x.ask("trust", []string{p.Fingerprint}) {
			return block("TRUST_REQUIRED")
		}
		for _, f := range p.Copy.Files {
			if f.Kind == "replace" && !x.ask("overwrite", []string{f.Destination, f.Before, f.After}) {
				return block("APPROVAL_REQUIRED")
			}
		}
		x.mu.Lock()
		x.trusted[p.Fingerprint] = true
		x.mu.Unlock()
	}
	if !x.ask("local", []string{p.Fingerprint}) {
		return block("APPROVAL_REQUIRED")
	}
	l, err := lease.Acquire(roots...)
	if err != nil {
		r := block("ROOT_BUSY")
		r.Detail = err.Error()
		errors.As(err, &r.Conflict)
		return r
	}
	defer func() {
		if !x.orphan {
			l.Release()
		}
	}()
	if p.Request.Transfer != nil && x.verifyTransfer() != nil {
		return block("COMMAND_DRIFT")
	}
	if !x.resume {
		for _, t := range p.Participants {
			if err := x.check(t, false); err != nil {
				r := block("COMMAND_DRIFT")
				r.Detail = t.ID + ":" + err.Error()
				return r
			}
		}
		now, err := x.Plan(x.ctx, p.Request)
		if err != nil || now.Fingerprint != p.Fingerprint || p.seal() != p.Fingerprint {
			return block("COMMAND_DRIFT")
		}
		if b := now.Request.Release; b != nil && x.Correlated(now.Project, b.Attempt) != "" {
			return block("RECONCILE_CAMPAIGN")
		}
		r, err := x.start(now, x.reserved)
		if err != nil {
			return block("JOURNAL_FAILED")
		}
		x.r = r
	} else {
		current, err := x.Show(x.r.ID)
		if err != nil || current.Plan.Fingerprint != p.Fingerprint || fingerprint(current.Events) != fingerprint(x.r.Events) {
			return block("COMMAND_DRIFT")
		}
	}
	if err := x.log(EventRecord{Step: "local", State: "approved"}); err != nil {
		return x.stop(err)
	}
	if p.Request.Transfer != nil {
		if err := x.transfer(); err != nil {
			return x.stop(err)
		}
		return x.finish("succeeded", "")
	}
	if err := x.local(); err != nil {
		return x.stop(err)
	}
	if x.ctx.Err() != nil {
		return x.stop(x.ctx.Err())
	}
	if !x.r.Plan.Has("push") {
		return x.finish("succeeded", "")
	}
	return x.push()
}
