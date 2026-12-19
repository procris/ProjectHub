package application

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

var batchDrift = errors.New("BATCH_DRIFT")

func BatchLauncher() (string, string, error) {
	path, err := exec.LookPath("opencode")
	if err != nil || !filepath.IsAbs(path) {
		return "", "", errors.New("OpenCode unavailable; install opencode on PATH")
	}
	digest, err := batchFile(path)
	return path, Seal([]string{path, digest}), err
}
func batchFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func BatchDraft(p *Project, task Task, home string, roots map[string]string) (*Draft, error) {
	d := NewDraft(p, task, home)
	d.Mode = "run"
	r := p.Repo(d.Repo)
	if r == nil {
		return nil, batchDrift
	}
	for _, id := range task.Resources {
		for _, doc := range p.Docs() {
			if doc.ID == id {
				path, _ := Reference(doc, roots, r.Dir)
				d.Selected[id] = path
			}
		}
		if d.Selected[id] == "" {
			return nil, batchDrift
		}
	}
	d.Generate(p)
	return d, nil
}

type targetPlan struct {
	target BatchTarget
	plan   command.Plan
	draft  *Draft
	lines  []string
	roots  []string
}

func (a App) planItem(ctx context.Context, b Batch, t BatchTarget, p *Project, message string) (targetPlan, error) {
	x := targetPlan{target: t}
	if p == nil || p.Invalid || p.Stage == "archived" || t.ProjectHash != "" && t.ProjectHash != p.Hash {
		return x, batchDrift
	}
	x.target.ProjectHash = p.Hash
	x.lines = []string{p.ID + " · " + p.Title + " · " + t.Repo}
	r := p.Repo(t.Repo)
	if t.Repo != "" && (r == nil || r.Inactive) {
		return x, batchDrift
	}
	if b.Action != "command" {
		task := b.Child(t)
		x.target.Child = task.ID
		x.target.Plan = Seal(task)
		x.lines = append(x.lines, task.ID+" · todo · "+task.Title)
		if b.Action == "tasks" {
			return x, nil
		}
		if r == nil || r.Dir == "" {
			return x, errors.New("SELECT_REPOSITORY")
		}
		if old := p.Task(task.ID); old != nil {
			if Seal(*old) != Seal(task) {
				return x, batchDrift
			}
			task = *old
		}
		d, err := BatchDraft(p, task, a.Home, a.Load().Machine.Roots)
		if err != nil {
			return x, err
		}
		x.draft = d
		x.lines = append(x.lines, r.Dir, d.Text)
		inputs := []string{Seal(task), d.Text, r.Dir}
		for _, path := range d.Paths(p) {
			digest, e := batchFile(path)
			if e != nil {
				return x, e
			}
			inputs = append(inputs, digest)
		}
		x.target.Plan = Seal(inputs)
		x.roots = []string{r.Dir}
	} else {
		q := command.Request{Project: p.ID, Name: b.Command, Message: message}
		if t.Repo != "" {
			q.Repos = []string{t.Repo}
		}
		plan, err := a.Commands.Plan(ctx, q)
		if err != nil {
			return x, err
		}
		x.plan = plan
		x.lines = append(x.lines, plan.Lines()...)
		if len(plan.Blockers) > 0 {
			return x, errors.New(strings.Join(plan.Blockers, ", "))
		}
		if plan.Command != b.Command || plan.Fingerprint == "" {
			return x, batchDrift
		}
		x.target.Plan = plan.Fingerprint
		for _, part := range plan.Participants {
			if part.Git != nil && part.Git.Commit && message == "" {
				return x, errors.New("MESSAGE_REQUIRED")
			}
			x.roots = append(x.roots, part.Root)
			for _, inv := range part.Programs {
				if inv.Dir != part.Root {
					x.roots = append(x.roots, inv.Dir)
				}
			}
		}
	}
	var trees []string
	for _, root := range x.roots {
		if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
			continue
		}
		tree, err := command.TreeFingerprint(ctx, root)
		if err != nil {
			return x, err
		}
		trees = append(trees, tree)
	}
	x.target.Tree = Seal(trees)
	return x, nil
}
func (a App) batchCatalog(ctx context.Context, b Batch) (Catalog, error) {
	c, err := a.ReadOnly()
	if err != nil {
		return c, err
	}
	if b.Source != "" && b.Source != b.ID {
		tasks, err := a.WorkspaceTasks()
		if err != nil {
			return c, err
		}
		if !slices.ContainsFunc(tasks, func(t WorkspaceTask) bool {
			return t.ID == b.Source && t.Hash == b.Revision && t.Body == b.Body && t.Title == b.Title && t.Priority == b.Priority
		}) {
			return c, batchDrift
		}
	}
	if b.Action == "agent" {
		c = a.inspect(ctx, c, "")
	}
	return c, nil
}
func (a App) PreviewBatch(ctx context.Context, b Batch, message string) (Batch, []string, error) {
	c, err := a.batchCatalog(ctx, b)
	if err != nil {
		return b, nil, err
	}
	b.Targets = slices.Clone(b.Targets)
	b.MessageHash = Seal(message)
	lines := []string{b.Action + " " + b.Command + " " + b.Source + " " + b.Revision, b.Title + " " + b.Priority, b.Body, message}
	if b.Action == "agent" && b.Launcher != "" {
		path, hash, e := BatchLauncher()
		if e != nil || hash != b.Launcher {
			return b, lines, batchDrift
		}
		lines = append(lines, path+" run · "+hash)
	}
	roots := map[string]string{}
	var blockers []error
	for i, t := range b.Targets {
		x, e := a.planItem(ctx, b, t, c.Find(t.Project), message)
		lines = append(lines, x.lines...)
		for _, root := range x.roots {
			real, err := filepath.EvalSymlinks(root)
			if err != nil {
				e = err
				break
			}
			key := strings.ToLower(real)
			if owner := roots[key]; owner != "" && owner != t.Project {
				e = errors.New("SHARED_WORKING_DIRECTORY")
			}
			roots[key] = t.Project
		}
		if e != nil {
			blockers = append(blockers, fmt.Errorf("%s: %w", t.Project, e))
			continue
		}
		b.Targets[i] = x.target
	}
	if len(blockers) > 0 {
		return b, lines, errors.Join(blockers...)
	}
	b.Fingerprint = b.Seal()
	if err := Validate(b.Doc, &b); err != nil {
		return b, lines, err
	}
	return b, lines, nil
}
func (a App) ConfirmBatch(ctx context.Context, b Batch, message string) error {
	fresh, _, err := a.PreviewBatch(ctx, b, message)
	if err != nil {
		return err
	}
	if fresh.Fingerprint != b.Fingerprint || b.Seal() != b.Fingerprint {
		return batchDrift
	}
	return a.PublishBatch(b)
}

func (a App) batchLease(id string) (*lease.Lease, error) {
	if !ID(id) {
		return nil, batchDrift
	}
	return lease.Acquire(filepath.Join(a.Home, "batches", id))
}

// One deliberate continuation per project is the pause boundary. A restart
// never dispatches anything; the operator must first reconcile the intent.
func (a App) BatchStep(ctx context.Context, old BatchView, message string, agent Agent, approve command.Approve, progress func(command.Progress)) error {
	lock, err := a.batchLease(old.ID)
	if err != nil {
		return err
	}
	defer lock.Release()
	v, err := a.Batch(old.ID)
	if err != nil || v.Cursor() != old.Cursor() || v.Next() < 0 {
		return batchDrift
	}
	i := v.Next()
	it, b := v.Items[i], v.Batch
	if it.State != "ready" && !(b.Action == "command" && (it.State == "failed" || it.State == "uncertain")) {
		return errors.New("REVIEW_REQUIRED")
	}
	if b.Action == "agent" {
		if _, real := agent.(OpenCode); real || b.Launcher != "" {
			_, hash, e := BatchLauncher()
			if e != nil || hash != b.Launcher {
				return batchDrift
			}
		}
	}
	if Seal(message) != b.MessageHash {
		return batchDrift
	}
	c, err := a.batchCatalog(ctx, b)
	if err != nil {
		return err
	}
	p := c.Find(it.Project)
	t := b.Targets[i]
	if p == nil || p.Hash != t.ProjectHash || p.Stage == "archived" || p.Invalid {
		return batchDrift
	}
	run := it.Run
	var x targetPlan
	resume := false
	if run != "" {
		r, e := a.Commands.Show(run)
		if e == nil {
			if r.Plan.Fingerprint != t.Plan || r.Project != it.Project || r.State == "succeeded" || r.State == "finished_local" {
				return batchDrift
			}
			resume = true
		} else if it.State != "failed" || !strings.HasPrefix(it.Reason, "before_start:") {
			return errors.New("REVIEW_REQUIRED")
		}
	}
	if !resume {
		x, err = a.planItem(ctx, b, t, p, message)
		if err != nil {
			return err
		}
		if x.target != t {
			return batchDrift
		}
	}
	if run == "" {
		run = markdown.Fresh("run").ID
		if b.Action == "agent" {
			run = "run-" + run
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = a.AdvanceBatch(v, "running", run, ""); err != nil {
		return err
	}
	v, err = a.Batch(old.ID)
	if err != nil {
		return err
	}
	end := func(state, reason string) error { return a.AdvanceBatch(v, state, run, reason) }
	if b.Action == "agent" {
		if agent == nil || it.Status == "missing" {
			return end("uncertain", "CHILD_UNAVAILABLE")
		}
		repo := p.Repo(it.Repo)
		if progress != nil {
			progress(command.Progress{Run: run, Repo: it.Project + "/" + it.Repo, Step: "opencode run"})
		}
		l, e := lease.Acquire(repo.Dir)
		if e != nil {
			return errors.Join(end("uncertain", "BUSY"), e)
		}
		defer l.Release()
		fresh, e := a.planItem(ctx, b, t, p, message)
		if e != nil || fresh.target != t {
			return end("uncertain", "BATCH_DRIFT")
		}
		record, cmd, e := a.beginReserved(ctx, p, x.draft, agent, run)
		if e != nil {
			return end("uncertain", "AGENT_BLOCKED")
		}
		e = cmd.Run()
		record, e = a.FinishRun(context.WithoutCancel(ctx), *repo, record, cmd, e, ctx.Err() != nil)
		if e != nil {
			return end("uncertain", "CHECK_AGENT")
		}
		return end("review", record.Status)
	}
	var result command.Result
	if resume {
		result = a.Commands.Resume(ctx, run, message, approve, progress)
	} else {
		check := func(ctx context.Context, r command.Review) bool {
			if approve == nil || !approve(ctx, r) {
				return false
			}
			if r.Stage == "local" {
				fresh, e := a.planItem(ctx, b, t, p, message)
				return e == nil && fresh.target == t
			}
			return true
		}
		result = a.Commands.ExecuteReserved(ctx, x.plan, run, check, progress)
	}
	switch result.State {
	case "succeeded", "finished_local", "skipped":
		return end("succeeded", result.State)
	case "uncertain", "cancelled":
		return end("uncertain", result.Code)
	default:
		if result.Conflict != nil && !resume && result.ID == "" {
			return errors.Join(end("failed", "before_start:"+result.Code), result.Conflict)
		}
		if result.ID == "" && !resume && result.State == "blocked" && result.Code != "JOURNAL_FAILED" {
			return end("failed", "before_start:"+result.Code)
		}
		return end("failed", result.Code)
	}
}
func (a App) BatchDecision(old BatchView, action, reason string) error {
	l, e := a.batchLease(old.ID)
	if e != nil {
		return e
	}
	defer l.Release()
	v, e := a.Batch(old.ID)
	if e != nil || v.Cursor() != old.Cursor() || v.Next() < 0 {
		return batchDrift
	}
	it := v.Items[v.Next()]
	switch action {
	case "reconcile":
		if it.State != "running" && it.State != "uncertain" {
			return batchDrift
		}
		if v.Action == "command" {
			r, e := a.Commands.Show(it.Run)
			if e == nil && r.Project == it.Project && r.Plan.Fingerprint == v.Batch.Targets[v.Next()].Plan {
				state := "uncertain"
				if r.State == "succeeded" || r.State == "finished_local" {
					state = "succeeded"
				}
				return a.AdvanceBatch(v, state, it.Run, r.State)
			}
		} else if p := a.Load().Find(it.Project); p != nil {
			for _, r := range p.Runs {
				if r.ID == it.Run && r.Task == it.Child && r.Repo == it.Repo && !r.End.IsZero() {
					return a.AdvanceBatch(v, "review", it.Run, r.Status)
				}
			}
		}
		return a.AdvanceBatch(v, "uncertain", it.Run, "INSPECT_CHILD")
	case "review":
		if it.State != "review" {
			return batchDrift
		}
		return a.AdvanceBatch(v, "succeeded", it.Run, "reviewed: "+it.Reason)
	case "skipped":
		return a.AdvanceBatch(v, "skipped", it.Run, strings.TrimSpace(reason))
	case "cancelled":
		for v.Next() >= 0 {
			if e = a.AdvanceBatch(v, "cancelled", v.Items[v.Next()].Run, "operator"); e != nil {
				return e
			}
			v, e = a.Batch(old.ID)
			if e != nil {
				return e
			}
		}
		return nil
	}
	return batchDrift
}
