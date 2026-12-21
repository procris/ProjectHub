package command

import (
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type TaskRef struct {
	Scope string `json:"scope"`
	Owner string `json:"owner"`
	ID    string `json:"id"`
}
type Request struct {
	Transfer *Transfer         `json:"transfer,omitempty"`
	Release  *ReleaseBinding   `json:"release,omitempty"`
	Project  string            `json:"project_id"`
	Name     string            `json:"command"`
	Repos    []string          `json:"repositories,omitempty"`
	Task     *TaskRef          `json:"task,omitempty"`
	Files    []string          `json:"files,omitempty"`
	SkipBump []string          `json:"skip_bump,omitempty"`
	Branches map[string]string `json:"branches,omitempty"`
	Message  string            `json:"-"`
}
type Plan struct {
	Copy         *Starter      `json:"copy,omitempty"`
	Schema       int           `json:"schema"`
	Request      Request       `json:"request"`
	Project      string        `json:"project_id"`
	Command      string        `json:"command_id"`
	Title        string        `json:"title"`
	Source       string        `json:"source_hash"`
	MessageHash  string        `json:"message_hash,omitempty"`
	Steps        []string      `json:"steps"`
	Participants []Participant `json:"participants"`
	Skipped      []string      `json:"skipped"`
	Excluded     []Participant `json:"excluded,omitempty"`
	Blockers     []string      `json:"blockers"`
	Fingerprint  string        `json:"fingerprint"`
}
type Participant struct {
	ID       string       `json:"repo_id"`
	Title    string       `json:"title"`
	Root     string       `json:"root"`
	Tracked  string       `json:"release_ref,omitempty"`
	Git      *Evidence    `json:"git,omitempty"`
	Programs []Invocation `json:"programs,omitempty"`
	Changes  []Edit       `json:"versions,omitempty"`
	Current  string       `json:"current,omitempty"`
	Next     string       `json:"next,omitempty"`
	Policy   string       `json:"policy,omitempty"`
}
type Review struct {
	Stage   string
	Plan    Plan
	Details []string
}
type Progress struct {
	Run, Repo, Step, Output string
	Started                 bool
}

func (r Review) Lines() []string {
	if r.Stage == "danger" {
		return append(r.Details, r.Plan.Lines()...)
	}
	if r.Plan.Copy != nil {
		question := i18n.T("Approve these local file writes? No staging or commit.")
		switch r.Stage {
		case "trust":
			question = i18n.T("Trust these source pins and this destination?")
		case "overwrite":
			question = i18n.T("Replace this existing file?")
		}
		lines := append([]string{question}, r.Details...)
		return append(lines, r.Plan.Lines()...)
	}
	lines := []string{i18n.T("Approve stage") + ": " + r.Stage, i18n.T("Programs and hooks run with your permissions and may access the network.")}
	switch r.Stage {
	case "local":
		lines = append(lines, i18n.T("Approve this local plan and the displayed commit message."))
	case "trust":
		lines = append(lines, i18n.T("Trust this program for this session?"))
	case "retry":
		lines = append(lines, i18n.T("Inspect the previous attempt first. Run this process again?"))
	case "commit":
		lines = append(lines, i18n.T("Review the staged diff and create local commits?"))
	case "verify":
		lines = append(lines, i18n.T("Contact the listed remotes to verify their tips?"))
	case "push":
		lines = append(lines, i18n.T("Push these exact commits? Deployment may still be pending."))
	}
	lines = append(lines, r.Plan.Lines()...)
	return append(lines, r.Details...)
}
func (p Plan) seal() string         { p.Fingerprint = ""; return fingerprint(p) }
func (p Plan) Has(step string) bool { return slices.Contains(p.Steps, step) }
func (s *Service) busy() bool {
	for _, name := range []string{".phub-pending", ".phub-lock"} {
		if _, e := os.Lstat(filepath.Join(s.Store.Home, name)); !os.IsNotExist(e) {
			return true
		}
	}
	return false
}
func (s *Service) Plan(ctx context.Context, q Request) (Plan, error) {
	if q.Transfer != nil {
		return s.transferPlan(ctx, q, nil)
	}
	// A later edit to an input form must not retarget an existing preview.
	q.Repos = slices.Clone(q.Repos)
	q.Files = slices.Clone(q.Files)
	q.SkipBump = slices.Clone(q.SkipBump)
	q.Branches = maps.Clone(q.Branches)
	if q.Task != nil {
		task := *q.Task
		q.Task = &task
	}
	p := Plan{Schema: 1, Project: q.Project, Request: q, Steps: []string{}, Participants: []Participant{}, Blockers: []string{}, Skipped: []string{}}
	if !ID(q.Project) || strings.TrimSpace(q.Name) == "" {
		return p, errors.New("INVALID_PROJECT_OR_COMMAND")
	}
	if Safe(q.Message) != q.Message || strings.TrimSpace(q.Message) != q.Message {
		return p, errors.New("INVALID_MESSAGE")
	}
	if s.busy() {
		p.Blockers = append(p.Blockers, "WORKSPACE_BUSY")
		return p, nil
	}
	c := s.Store.Load()
	project := c.Find(q.Project)
	if project == nil || project.Invalid {
		return p, errors.New("INVALID_PROJECT")
	}
	entries := s.List(project)
	e, err := lookup(entries, q.Name)
	if err != nil {
		return p, err
	}
	p.Command = e.Key
	p.Request.Name = e.Key
	p.Title = redact(e.Title)
	if e.Problem != "" {
		p.Blockers = append(p.Blockers, e.Problem)
		return p, nil
	}
	if q.Task != nil && (q.Task.Scope != "project" || q.Task.Owner != project.ID || project.Task(q.Task.ID) == nil) {
		return p, errors.New("INVALID_TASK")
	}
	p.Source = source(project, c, e, q.Task, s.Store.Machine)
	if q.Message != "" {
		p.MessageHash = digest([]byte(q.Message))
	}
	d := e.Def
	if d.Executor == "internal" || d.Executor == "prompt" {
		return p, errors.New("INTERACTIVE_PREVIEW_REQUIRED")
	}
	if q.Release != nil {
		b := *q.Release
		q.Release = &b
		p.Request.Release = &b
		if d.Executor != "process" || d.Cwd != "repo" || !slices.Equal(q.Repos, []string{b.Repo}) || b.Project != q.Project || b.Method != e.Key {
			return p, errors.New("INVALID_RELEASE_BINDING")
		}
	}
	if d.Executor == "process" {
		p.Steps = append(p.Steps, "process")
	} else {
		for _, st := range d.Steps {
			p.Steps = append(p.Steps, st.Use)
		}
	}
	workspace := d.Cwd == "workspace"
	ids := slices.Clone(q.Repos)
	if e.Repo != "" {
		if len(ids) > 0 && !slices.Equal(ids, []string{e.Repo}) {
			return p, errors.New("INVALID_TARGET")
		}
		ids = []string{e.Repo}
	}
	if d.mapped() && len(ids) == 0 {
		ids = []string{"custom"}
	} else if d.Cwd == "custom" && len(ids) != 1 {
		p.Blockers = append(p.Blockers, "SELECT_REPOSITORY")
		return p, nil
	} else if workspace {
		if len(ids) > 0 {
			return p, errors.New("INVALID_TARGET")
		}
		ids = []string{"workspace"}
	} else if len(ids) == 0 {
		for _, r := range project.Active() {
			ids = append(ids, r.ID)
		}
		if d.Select != "changed_repositories" && len(ids) != 1 {
			p.Blockers = append(p.Blockers, "SELECT_REPOSITORY")
			return p, nil
		}
	}
	slices.Sort(ids)
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return p, errors.New("DUPLICATE_TARGET")
	}
	for _, file := range q.Files {
		id, path, ok := strings.Cut(file, ":")
		if !ok || !slices.Contains(ids, id) || !filepath.IsLocal(path) || filepath.ToSlash(filepath.Clean(path)) != path || Safe(path) != path {
			return p, errors.New("INVALID_SELECTION")
		}
	}
	for _, id := range q.SkipBump {
		if !slices.Contains(ids, id) {
			return p, errors.New("INVALID_SELECTION")
		}
	}
	for id, v := range q.Branches {
		branch, remote, ref := splitBranch(v)
		if !slices.Contains(ids, id) || !Ref(branch) || !Ref(ref) || !remoteName.MatchString(remote) {
			return p, errors.New("INVALID_SELECTION")
		}
	}
	var roots []string
	for _, id := range ids {
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		r := project.Repo(id)
		if workspace {
			r = &Repo{ID: id, Title: id, Path: s.Store.Home}
		} else if d.mapped() && e.Repo == "" && len(q.Repos) == 0 {
			r = &Repo{ID: id, Title: id, Path: d.CwdPath}
		}
		if r == nil || r.Inactive || !ID(id) {
			return p, errors.New("INVALID_TARGET")
		}
		root, err := platform.Resolve(r.Path, c.Machine.Roots)
		if err == nil && q.Release != nil {
			root, err = s.boundRoot(ctx, *q.Release, project, root)
		}
		if err != nil || !directory(root) || Safe(root) != root {
			p.Blockers = append(p.Blockers, id+":INVALID_ROOT")
			continue
		}
		for _, other := range roots {
			if inside(root, other) || inside(other, root) {
				p.Blockers = append(p.Blockers, id+":OVERLAPPING_ROOT")
			}
		}
		roots = append(roots, root)
		t := Participant{ID: id, Title: redact(r.Title), Root: root, Tracked: r.Ref}
		if p.Has("bump") {
			t.Policy = r.Commands.Version.Adapter
			if slices.Contains(q.SkipBump, id) {
				t.Policy = "skip"
			}
		}
		if d.Executor == "workflow" && (p.Has("preflight") || p.Has("bump") || p.Has("commit") || p.Has("push") || d.Select == "changed_repositories") {
			if r.Unversioned || platform.PlainSourceDir(root) {
				p.Skipped = append(p.Skipped, id+":NO_GIT")
				p.Excluded = append(p.Excluded, t)
				continue
			}
			reason := planGit(ctx, &p, &t, *r)
			if reason != "" {
				p.Skipped = append(p.Skipped, id+":"+reason)
				p.Excluded = append(p.Excluded, t)
				continue
			}
		}
		refs := []string{}
		var stages []string
		if d.Executor == "process" {
			refs = append(refs, e.Key)
		}
		for _, st := range d.Steps {
			before := len(refs)
			switch st.Use {
			case "process":
				refs = append(refs, st.Command)
			case "validate":
				if t.Git == nil || t.Git.Commit {
					refs = append(refs, r.Commands.Validate...)
				}
			case "bump":
				if t.Next != "" && r.Commands.Version.Adapter == "external" {
					refs = append(refs, r.Commands.Version.Command)
				}
			}
			for range len(refs) - before {
				stages = append(stages, st.Use)
			}
		}
		for i, ref := range refs {
			pr, err := lookup(entries, ref)
			if err != nil || pr.Key != ref || pr.Problem != "" || pr.Def.Executor != "process" || pr.Repo != "" && pr.Repo != id {
				p.Blockers = append(p.Blockers, id+":INVALID_REFERENCE")
				continue
			}
			if pr.Def.mapped() && len(ids) > 1 {
				p.Blockers = append(p.Blockers, id+":AMBIGUOUS_CWD")
				continue
			}
			if pr.Def.Cwd == "custom" && !pr.Def.mapped() && len(q.Repos) == 0 && e.Repo == "" && pr.Repo == "" {
				p.Blockers = append(p.Blockers, id+":SELECT_REPOSITORY")
				continue
			}
			call, err := resolve(ctx, pr, project, t, p.Request, s.Store.Home, c.Machine.Roots)
			if err != nil {
				p.Blockers = append(p.Blockers, id+":"+err.Error())
				continue
			}
			call.Stage = "process"
			if i < len(stages) {
				call.Stage = stages[i]
			}
			t.Programs = append(t.Programs, call)
		}
		p.Participants = append(p.Participants, t)
	}
	if s.busy() {
		p.Blockers = append(p.Blockers, "WORKSPACE_BUSY")
	}
	p.Fingerprint = p.seal()
	return p, nil
}
func source(p *Project, c Catalog, e Entry, task *TaskRef, machine string) string {
	h := ""
	if task != nil {
		if t := p.Task(task.ID); t != nil {
			h = t.Hash
		}
	}
	return fingerprint([]string{p.Hash, c.Machine.Hash, c.Workspace.Hash, e.Hash, h, machine})
}
func directory(path string) bool { info, e := os.Stat(path); return e == nil && info.IsDir() }
func inside(root, path string) bool {
	rel, e := filepath.Rel(root, path)
	return e == nil && filepath.IsLocal(rel)
}
func (p Plan) Lines() []string {
	lines := []string{p.Project + " · " + p.Command + " · " + p.Title, strings.Join(p.Steps, " → ")}
	lines = append(lines, p.Blockers...)
	if c := p.Copy; c != nil {
		for _, row := range c.Inputs {
			lines = append(lines, row.ID+" · "+row.Link.Source+" "+row.Link.Initial)
		}
		for _, f := range c.Files {
			lines = append(lines, fmt.Sprintf("%s %s → %s (%d B) %s → %s %s", i18n.T(f.Kind), Safe(f.Key()), Safe(f.Destination), f.Size, f.Before, f.After, Safe(f.Reason)))
		}
	}
	lines = append(lines, p.Skipped...)
	if slices.Contains(p.Blockers, "WORKSPACE_BUSY") {
		lines = append(lines, i18n.T("Finish workspace recovery and refresh before previewing."))
	}
	if p.Request.Task != nil {
		lines = append(lines, i18n.T("Task")+": "+p.Request.Task.ID)
	}
	if p.Request.Message != "" {
		lines = append(lines, i18n.T("Commit message")+": "+redact(p.Request.Message))
	}
	for _, t := range slices.Concat(p.Participants, p.Excluded) {
		lines = append(lines, t.ID+" · "+t.Title+" · "+t.Root)
		if g := t.Git; g != nil {
			lines = append(lines, g.Branch+" · "+g.Head+" · "+t.Tracked, g.Remote+" "+g.URL+" → "+g.Ref+" · "+i18n.T("Cached upstream")+": "+g.Cached, g.Range)
			if t.Policy != "" {
				lines = append(lines, i18n.T("Version policy")+": "+t.Policy)
			}
			for _, edit := range t.Changes {
				lines = append(lines, edit.Path+" "+edit.Before+" → "+edit.After)
			}
			for _, f := range g.Files {
				lines = append(lines, fmt.Sprintf("%s %s %s %s", f.Status, f.Path, f.Old, f.Reason))
			}
			if t.Next != "" {
				lines = append(lines, t.Current+" → "+t.Next)
			}
		}
		for _, v := range t.Programs {
			lines = append(lines, v.Stage+" · "+v.Key+" · "+v.Dir, v.Exe+" "+fmt.Sprintf("%q", v.Display), v.Script+" · "+strings.Join(v.Allow, ", "))
			if v.ExeHash != "" {
				lines = append(lines, v.Exe+" · SHA-256 "+v.ExeHash)
			}
			if v.ScriptHash != "" {
				lines = append(lines, v.Script+" · SHA-256 "+v.ScriptHash)
			}
		}
	}
	return lines
}
