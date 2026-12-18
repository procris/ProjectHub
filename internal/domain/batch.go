package domain

import (
	"strings"
	"time"
)

// Batch stores only the reviewed inputs needed to reconstruct a target.
// Execution details and output belong to the child journals.
type Batch struct {
	Doc                                                                       `yaml:",inline"`
	Action, Command, Source, Revision, Title, Priority, MessageHash, Launcher string
	Created, Due, Remind                                                      time.Time
	Targets                                                                   []BatchTarget
	Fingerprint                                                               string
}
type BatchTarget struct {
	Project, Repo, ProjectHash, Child, Plan, Tree, References string
}
type BatchEvent struct {
	Doc                                                 `yaml:",inline"`
	Batch, Previous, Project, Child, Run, State, Reason string
	Attempt, Sequence                                   int
	At                                                  time.Time
}
type BatchItem struct {
	Project string `json:"project_id"`
	Repo    string `json:"repo_id,omitempty"`
	Child   string `json:"task_id,omitempty"`
	Status  string `json:"task_status,omitempty"`
	Run     string `json:"run_id,omitempty"`
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Reason  string `json:"reason,omitempty"`
}
type BatchView struct {
	Batch   Batch          `json:"-"`
	Schema  int            `json:"schema"`
	ID      string         `json:"id"`
	Source  string         `json:"source_id,omitempty"`
	Action  string         `json:"action"`
	Created time.Time      `json:"created_at"`
	Items   []BatchItem    `json:"items"`
	Counts  map[string]int `json:"counts"`
	Events  []BatchEvent   `json:"-"`
}

func (b Batch) Seal() string { b.Fingerprint = ""; return Seal(b) }
func (b Batch) Child(t BatchTarget) Task {
	id := "t-" + Seal([]string{b.ID, b.Source, b.Revision, t.Project})[:32]
	task := Task{Meta: Meta{Doc: Doc{ID: id, Kind: "task", Schema: 1, Body: b.Body}, Title: b.Title, Created: b.Created, Updated: b.Created}, Project: t.Project, Batch: b.ID, Priority: b.Priority, Status: "todo", Due: b.Due, Remind: b.Remind, Rank: b.Created.UnixMilli()}
	task.Repositories = []string{}
	task.Resources = []string{}
	if t.Repo != "" {
		task.Repositories = []string{t.Repo}
	}
	task.Resources = strings.Fields(t.References)
	if task.Resources == nil {
		task.Resources = []string{}
	}
	return task
}
func (b Batch) Valid() bool {
	if b.Kind != "batch" || b.Created.IsZero() || b.Fingerprint != b.Seal() || len(b.Targets) == 0 || !one(b.Action, "tasks agent command") {
		return false
	}
	if b.Action == "command" {
		if b.Command != "builtin/push-git" && (!strings.HasPrefix(b.Command, "workspace/") || !ID(strings.TrimPrefix(b.Command, "workspace/"))) {
			return false
		}
	} else if !ID(b.Source) || b.Revision == "" {
		return false
	}
	seen := map[string]bool{}
	for _, t := range b.Targets {
		if seen[t.Project] || !ID(t.Project) || t.ProjectHash == "" || t.Repo != "" && !ID(t.Repo) || t.Plan == "" {
			return false
		}
		seen[t.Project] = true
		if b.Action == "command" {
			if t.Child != "" {
				return false
			}
		} else {
			task := b.Child(t)
			if task.ID != t.Child || Validate(task.Doc, &task) != nil || b.Action == "agent" && t.Repo == "" {
				return false
			}
		}
	}
	return true
}
func (e BatchEvent) Valid() bool {
	return e.Kind == "batch_event" && ID(e.Batch) && ID(e.Project) && e.Sequence > 0 && e.Attempt > 0 && !e.At.IsZero() && (e.Run == "" || ID(e.Run)) && one(e.State, "running succeeded failed skipped cancelled review uncertain") && Safe(e.Reason) == e.Reason && len(e.Reason) <= 256 && (e.State != "skipped" || strings.TrimSpace(e.Reason) != "")
}
func (v BatchView) Next() int {
	for i, it := range v.Items {
		if !one(it.State, "succeeded skipped cancelled") {
			return i
		}
	}
	return -1
}
func (v BatchView) Cursor() string {
	if len(v.Events) == 0 {
		return v.Batch.Fingerprint
	}
	return Seal(v.Events[len(v.Events)-1])
}
func (v *BatchView) Apply(e BatchEvent) bool {
	i := v.Next()
	if i < 0 || !e.Valid() || e.Batch != v.ID || e.Previous != v.Cursor() || e.Sequence != len(v.Events)+1 {
		return false
	}
	it := &v.Items[i]
	if e.Project != it.Project || e.Child != it.Child {
		return false
	}
	switch e.State {
	case "running":
		if !one(it.State, "ready failed uncertain") || e.Run == "" || it.Run != "" && it.Run != e.Run || e.Attempt != it.Attempt+1 || it.State == "uncertain" && v.Action != "command" {
			return false
		}
	case "skipped", "cancelled":
		if it.State == "running" || e.Attempt != max(1, it.Attempt) || e.Run != it.Run {
			return false
		}
	default:
		if !one(it.State, "running uncertain review") || it.Run != e.Run || e.Attempt != it.Attempt {
			return false
		}
	}
	it.State, it.Attempt, it.Run, it.Reason = e.State, e.Attempt, e.Run, e.Reason
	v.Events = append(v.Events, e)
	return true
}
