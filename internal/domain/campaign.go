package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

func Seal(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type Stream struct {
	Project   string `yaml:"project_id" json:"project_id"`
	Repo      string `yaml:"repo_id" json:"repo_id"`
	Component string `yaml:"component_id" json:"component_id"`
	Target    string `json:"target"`
	Criterion string `json:"criterion"`
}

func (s Stream) Key() string { return s.Repo + "/" + s.Component }
func (s Stream) Valid() bool {
	return ID(s.Project) && ID(s.Repo) && ID(s.Component) && s.Target != "" && policy(s.Target, s.Criterion)
}
func (s Stream) Matches(e Event) bool {
	return e.Project == s.Project && e.Repo == s.Repo && DefaultComponent(e.Component) == s.Component && e.Target == s.Target && e.Criterion == s.Criterion
}
func (r Repo) Stream(project string) Stream {
	return Stream{project, r.ID, DefaultComponent(r.Component.ID), r.Release.Target, r.Release.Criterion}
}

type ReleaseItem struct {
	Stream   `yaml:",inline"`
	ID       string       `json:"item_id"`
	SHA      string       `yaml:"expected_sha" json:"expected_sha"`
	Base     string       `json:"base_sha"`
	Artifact string       `json:"artifact"`
	Method   string       `json:"method"`
	Binding  string       `json:"binding"`
	Paths    []FileChange `json:"paths"`
}
type Campaign struct {
	Doc         `yaml:",inline"`
	Project     string            `yaml:"project_id" json:"project_id"`
	Target      string            `json:"target"`
	Created     time.Time         `yaml:"created_at" json:"created_at"`
	Creator     string            `yaml:"created_by" json:"created_by"`
	Task        string            `json:"task,omitempty"`
	Previous    string            `json:"previous,omitempty"`
	Items       []ReleaseItem     `json:"items"`
	Excluded    map[string]string `json:"excluded"`
	Fingerprint string            `json:"fingerprint"`
	Blockers    []string          `yaml:"-" json:"blockers,omitempty"`
}

func (c Campaign) Seal() string {
	c.Doc = Doc{}
	c.Created = time.Time{}
	c.Creator = ""
	c.Fingerprint = ""
	c.Blockers = nil
	c.Items = append([]ReleaseItem(nil), c.Items...)
	for i := range c.Items {
		c.Items[i].ID = ""
		if len(c.Items[i].Paths) == 0 {
			c.Items[i].Paths = nil
		}
	}
	return Seal(c)
}

type Observation struct {
	Verifier string `yaml:"verifier_fingerprint,omitempty" json:"verifier_fingerprint,omitempty"`
	Doc      `yaml:",inline"`
	Stream   `yaml:",inline"`
	Campaign string    `yaml:"campaign_id" json:"campaign_id"`
	Item     string    `yaml:"item_id" json:"item_id"`
	Attempt  string    `yaml:"attempt_id" json:"attempt_id"`
	Action   string    `json:"action"`
	Source   string    `json:"source,omitempty"`
	External string    `yaml:"event_id" json:"event_id,omitempty"`
	Result   string    `json:"result,omitempty"`
	SHA      string    `json:"actual_sha,omitempty"`
	Artifact string    `json:"artifact,omitempty"`
	Version  string    `json:"version,omitempty"`
	Evidence string    `json:"evidence,omitempty"`
	Occurred time.Time `json:"occurred_at"`
	Received time.Time `json:"received_at"`
	Released time.Time `json:"released_at"`
	Report   string    `json:"report_id,omitempty"`
	Fact     string    `json:"fact_id,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Command  string    `json:"command_run_id,omitempty"`
	Job      string    `json:"job_id,omitempty"`
	Sequence int       `json:"sequence"`
}
type Delivery struct {
	ReleaseItem `yaml:",inline"`
	State       string `json:"state"`
	Next        string `json:"next_action"`
	Actual      string `json:"actual_sha"`
	Tip         string `json:"current_tip"`
	Attempt     string `json:"attempt_id"`
	Report      string `json:"report_id"`
	Fact        string `json:"fact_id"`
	Run         string `json:"command_run_id"`
	Job         string `json:"job_id"`
	Rollback    string `json:"rollback"`
}
type CampaignView struct {
	Schema      int           `json:"schema"`
	Plan        Campaign      `json:"plan"`
	Items       []Delivery    `json:"items"`
	Events      []Observation `json:"events"`
	Confirmed   int           `json:"confirmed"`
	Total       int           `json:"total"`
	Superseded  int           `json:"superseded"`
	Skipped     int           `json:"skipped"`
	Outstanding int           `json:"outstanding"`
	Cancelled   bool          `json:"cancelled"`
}

func (v CampaignView) Summary() string {
	return fmt.Sprintf("%s %d/%d", v.Plan.Target, v.Confirmed, v.Total)
}
func (v CampaignView) Find(id string) *Delivery {
	for i := range v.Items {
		if v.Items[i].ID == id {
			return &v.Items[i]
		}
	}
	return nil
}
func (v CampaignView) Event(id string) *Observation {
	for i := range v.Events {
		if v.Events[i].ID == id {
			return &v.Events[i]
		}
	}
	return nil
}

type Job struct {
	Doc       `yaml:",inline"`
	Project   string    `yaml:"project_id" json:"project_id"`
	Repo      string    `yaml:"repo_id" json:"repo_id"`
	Campaign  string    `json:"campaign_id,omitempty"`
	Item      string    `json:"item_id,omitempty"`
	Attempt   string    `json:"attempt_id,omitempty"`
	Task      string    `json:"task_id,omitempty"`
	SHA       string    `json:"expected_sha"`
	Root      string    `json:"root"`
	Common    string    `json:"common"`
	Machine   string    `json:"machine"`
	State     string    `json:"state"`
	Worker    string    `json:"worker"`
	PID       int       `json:"pid"`
	Heartbeat time.Time `json:"heartbeat"`
	Head      string    `json:"head"`
	Run       string    `json:"command_run_id,omitempty"`
	Agent     string    `json:"agent_run_id,omitempty"`
}
