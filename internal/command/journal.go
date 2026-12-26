package command

import (
	"encoding/json"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

type EventRecord struct {
	Sequence                   int       `json:"sequence"`
	Run                        string    `json:"run_id"`
	Repo                       string    `json:"repo_id,omitempty"`
	Step                       string    `json:"step"`
	Attempt                    int       `json:"attempt"`
	State                      string    `json:"state"`
	Code                       string    `json:"code,omitempty"`
	At                         time.Time `json:"at"`
	Head, Tree, Parent, Remote string
}
type Result struct {
	Conflict *lease.Conflict `json:"-"`
	Detail   string          `json:"detail,omitempty"`
	Schema   int             `json:"schema"`
	ID       string          `json:"run_id"`
	Project  string          `json:"project_id"`
	Command  string          `json:"command_id"`
	State    string          `json:"state"`
	Code     string          `json:"code"`
	Plan     Plan            `json:"plan"`
	Events   []EventRecord   `json:"events"`
	At       time.Time       `json:"at"`
}

func (r Result) NeedsMessage() bool {
	for _, p := range r.Plan.Participants {
		if p.Git == nil || !p.Git.Commit {
			continue
		}
		done := false
		for _, e := range r.Events {
			if e.Repo == p.ID && e.Step == "commit" && e.State == "succeeded" {
				done = true
			}
		}
		if !done {
			return true
		}
	}
	return false
}
func (r Result) Summary() CommandSummary {
	s := CommandSummary{ID: r.ID, Title: r.Plan.Title, Project: r.Project, State: r.State, Code: r.Code, At: r.At}
	if (r.State == "failed" || r.State == "cancelled") && r.Plan.Request.Release == nil && r.Plan.Copy == nil && r.Plan.Request.Transfer == nil {
		s.FailureRevision = Seal([]any{r.Plan.Fingerprint, r.Events})
	}
	if plan := r.Plan.Copy; plan != nil {
		s.Transfers = map[string]string{}
		for _, row := range plan.Inputs {
			if row.Link.Mode != "reference" {
				s.Transfers[row.ID] = Seal([]any{row.Link.Generation, row.Link.Initial, row.Link.InitialRelease})
			}
		}
	}
	for _, e := range r.Events {
		if e.Repo != "" {
			s.Repo = e.Repo
			s.Step = e.Step
		}
		if e.State == "succeeded" {
			s.Evidence = e.Step + " " + Short(e.Head)
		}
		if e.Code != "" {
			s.Evidence += " · " + e.Code
		}
	}
	return s
}
func (r Result) Lines() []string {
	lines := []string{r.ID + " · " + r.Project + " · " + r.Command, r.State + " " + r.Code}
	lines = append(lines, r.Plan.Skipped...)
	if r.Detail != "" {
		lines = append(lines, r.Detail)
	}
	for _, e := range r.Events {
		lines = append(lines, fmt.Sprintf("%d · %s %s %s %s %s", e.Sequence, e.Repo, e.Step, e.State, e.Code, e.Head))
	}
	return lines
}
func record(kind, id string, data any) string {
	b, _ := json.Marshal(data)
	return "---\nschema: 1\nkind: " + kind + "\nid: " + id + "\n---\n" + string(b) + "\n"
}
func readRecord(root *os.Root, path, kind, id string, dst any) error {
	b, e := root.ReadFile(path)
	if e != nil {
		return e
	}
	head, body, e := markdown.SplitDocument(b)
	var d Doc
	if e != nil || yaml.Unmarshal([]byte(head), &d) != nil || d.Kind != kind || d.Schema != 1 || d.ID != id || json.Unmarshal([]byte(body), dst) != nil {
		return errors.New("INVALID_JOURNAL")
	}
	return nil
}
func (s *Service) start(p Plan, reserved ...string) (Result, error) {
	r := Result{Schema: 1, ID: markdown.Fresh("command_run").ID, Project: p.Project, Command: p.Command, State: "running", Plan: p, At: s.Now()}
	if len(reserved) > 0 && reserved[0] != "" {
		r.ID = reserved[0]
	}
	err := s.Store.StartCommandRun(r.ID, record("command_run", r.ID, r), definitionPath(p.Command))
	return r, err
}
func (r *Result) apply(e EventRecord) {
	r.Events = append(r.Events, e)
	r.At = e.At
	r.State = "uncertain"
	r.Code = "COMMAND_UNCERTAIN"
	if e.Step == "finish" {
		r.State = e.State
		r.Code = e.Code
	}
}
func (s *Service) append(r *Result, e EventRecord) error {
	e.Sequence = len(r.Events) + 1
	e.Run = r.ID
	e.At = s.Now()
	for _, prior := range r.Events {
		if prior.Repo == e.Repo && prior.Step == e.Step && prior.State == "intent" {
			e.Attempt++
		}
	}
	if e.State == "intent" || e.Attempt == 0 {
		e.Attempt++
	}
	if s.beforeJournal != nil {
		if err := s.beforeJournal(e); err != nil {
			return err
		}
	}
	id := fmt.Sprintf("%08d", e.Sequence)
	if err := s.Store.WriteCommandFile("runs/"+r.ID+"/events/"+id+".md", "", record("command_step", id, e)); err != nil {
		return err
	}
	r.apply(e)
	return nil
}
func (s *Service) Show(id string) (Result, error) {
	root, err := os.OpenRoot(s.Store.Home)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	return show(root, id)
}

func show(root *os.Root, id string) (Result, error) {
	var r Result
	bad := errors.New("INVALID_JOURNAL")
	if !ID(id) {
		return r, bad
	}
	base := "runs/" + id + "/"
	if readRecord(root, base+"run.md", "command_run", id, &r) != nil || r.Schema != 1 || r.Plan.Schema != 1 || r.ID != id || !ID(r.Project) || r.Project != r.Plan.Project || r.Project != r.Plan.Request.Project || r.Command != r.Plan.Command || r.Plan.Fingerprint != r.Plan.seal() || len(r.Events) != 0 || len(r.Plan.Participants) == 0 || len(r.Plan.Blockers) > 0 {
		return Result{}, bad
	}
	seen := map[string]bool{}
	for _, t := range r.Plan.Participants {
		if !ID(t.ID) || seen[t.ID] || r.Plan.Has("push") && t.Git == nil {
			return Result{}, bad
		}
		seen[t.ID] = true
		if g := t.Git; g != nil && (!SHA(g.Head) || !Ref(g.Branch) || g.Remote != "" && (!remoteName.MatchString(g.Remote) || !Ref(g.Ref))) {
			return Result{}, bad
		}
	}
	r.State = "uncertain"
	r.Code = "COMMAND_UNCERTAIN"
	files, err := fs.ReadDir(root.FS(), base+"events")
	if err != nil && !os.IsNotExist(err) {
		return Result{}, bad
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".md") {
			continue
		}
		key := fmt.Sprintf("%08d", len(r.Events)+1)
		var e EventRecord
		if file.Name() != key+".md" || readRecord(root, base+"events/"+file.Name(), "command_step", key, &e) != nil || e.Sequence != len(r.Events)+1 || e.Run != id || e.Repo != "" && !seen[e.Repo] || e.Attempt < 1 || Safe(e.Step) != e.Step || Safe(e.Code) != e.Code || Safe(e.State) != e.State {
			return Result{}, bad
		}
		r.apply(e)
	}
	return r, nil
}
func (s *Service) DeleteFailure(project, id, revision string) error {
	return s.Store.DeleteCommandRun(id, func(root *os.Root) error {
		r, err := show(root, id)
		if err != nil || r.Project != project || revision == "" || r.Summary().FailureRevision != revision {
			return errors.New(i18n.T("Write conflict: press Esc and reload with R"))
		}
		batches, err := s.Store.Batches()
		if err != nil {
			return err
		}
		for _, batch := range batches {
			for _, event := range batch.Events {
				if event.Run == id {
					return errors.New(i18n.T("Write conflict: press Esc and reload with R"))
				}
			}
		}
		return validateRemoval(root, r)
	})
}

func validateRemoval(root *os.Root, r Result) error {
	if len(r.Events) == 0 || r.Events[len(r.Events)-1].Step != "finish" {
		return fmt.Errorf(i18n.T("Command run is unfinished: %s"), r.ID)
	}
	// Only remove directories containing exactly the validated journal.
	base := "runs/" + r.ID
	files, err := fs.ReadDir(root.FS(), base)
	if err != nil || len(files) != 2 || files[0].Name() != "events" || !files[0].IsDir() || files[1].Name() != "run.md" || !files[1].Type().IsRegular() {
		return errors.New("INVALID_JOURNAL")
	}
	events, err := fs.ReadDir(root.FS(), base+"/events")
	if err != nil || len(events) != len(r.Events) {
		return errors.New("INVALID_JOURNAL")
	}
	for _, event := range events {
		if !event.Type().IsRegular() {
			return errors.New("INVALID_JOURNAL")
		}
	}
	return nil
}

func (s *Service) deleteWithHistory(key, path, before string) error {
	return s.Store.DeleteCommandFile(path, before, func(root *os.Root) ([]string, error) {
		info, err := root.Lstat("runs")
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil || !info.IsDir() {
			return nil, errors.New("INVALID_JOURNAL")
		}
		runs, err := fs.ReadDir(root.FS(), "runs")
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, dir := range runs {
			id := dir.Name()
			if !dir.IsDir() || !ID(id) {
				continue
			}
			base := "runs/" + id
			var header struct {
				Command string `json:"command_id"`
			}
			if readRecord(root, base+"/run.md", "command_run", id, &header) != nil || header.Command != key {
				continue
			}
			r, err := show(root, id)
			if err != nil || r.Command != key {
				return nil, errors.New("INVALID_JOURNAL")
			}
			if err := validateRemoval(root, r); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		return ids, nil
	})
}
func (s *Service) History(project string) []CommandSummary {
	out := []CommandSummary{}
	root, err := os.OpenRoot(s.Store.Home)
	if err != nil {
		return out
	}
	defer root.Close()
	files, _ := fs.ReadDir(root.FS(), "runs")
	for _, f := range files {
		if f.IsDir() {
			if r, e := show(root, f.Name()); e == nil && (project == "" || r.Project == project) {
				out = append(out, r.Summary())
			}
		}
	}
	slices.SortStableFunc(out, func(a, b CommandSummary) int { return b.At.Compare(a.At) })
	return out
}
