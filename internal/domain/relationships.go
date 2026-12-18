package domain

import (
	"github.com/procris/ProjectHub/internal/i18n"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
)

func (l Link) Label(inverse bool) string {
	labels := map[string][2]string{"design_system": {"Design system", "Provides design system"}, "stack": {"Stack", "Provides stack"}, "authentication": {"Authentication", "Provides authentication"}, "library": {"Library", "Provides library"}, "template": {"Template", "Provides template"}, "api_contract": {"API contract", "Provides API contract"}}
	if l.Type == "custom" {
		if inverse {
			return Safe(l.Reverse)
		}
		return Safe(l.Forward)
	}
	i := 0
	if inverse {
		i = 1
	}
	return i18n.T(labels[l.Type][i])
}

type Watch struct {
	Kind      string `json:"kind"`
	Ref       string `json:"ref,omitempty"`
	Component string `yaml:"component_id" json:"component_id,omitempty"`
	Target    string `json:"target,omitempty"`
	Criterion string `json:"criterion,omitempty"`
}
type Link struct {
	Doc             `yaml:",inline" json:"-"`
	Consumer        string    `yaml:"consumer_project_id" json:"consumer_project_id"`
	DestinationRepo string    `yaml:"consumer_repo_id" json:"consumer_repo_id"`
	Source          string    `yaml:"source_project_id" json:"source_project_id"`
	Repo            string    `yaml:"source_repo_id" json:"source_repo_id"`
	Resource        string    `yaml:"source_resource_id" json:"source_resource_id"`
	Type            string    `json:"type"`
	Custom          string    `yaml:"custom_key" json:"custom_key"`
	Forward         string    `json:"forward"`
	Reverse         string    `json:"reverse"`
	Mode            string    `json:"mode"`
	Generation      int       `json:"generation"`
	Watch           Watch     `json:"watch"`
	Include         []string  `json:"include"`
	Exclude         []string  `json:"exclude"`
	Destination     string    `json:"destination"`
	Initial         string    `yaml:"initial_revision" json:"initial_revision"`
	InitialRelease  string    `yaml:"initial_release_id" json:"initial_release_id"`
	Choice          string    `yaml:"initial_state" json:"initial_state"`
	Active          bool      `json:"active"`
	Created         time.Time `yaml:"created_at" json:"created_at"`
	Updated         time.Time `yaml:"updated_at" json:"updated_at"`
}

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func Revision(s string) bool { return SHA(s) || digestPattern.MatchString(s) }
func Relative(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.ContainsAny(s, ":\\") && Safe(s) == s
}
func (l Link) Scope() string {
	return Seal([]any{l.Consumer, l.DestinationRepo, l.Source, l.Repo, l.Resource, l.Type, l.Custom, l.Mode, l.Watch, strings.Join(l.Include, "\x00"), strings.Join(l.Exclude, "\x00"), l.Destination})
}
func (l Link) Valid() bool {
	if !ID(l.Consumer) || !ID(l.Source) || l.Consumer == l.Source || l.Generation < 1 || l.Created.IsZero() || l.Updated.IsZero() || l.DestinationRepo != "" && !ID(l.DestinationRepo) || l.Destination != "" && !Relative(l.Destination) || l.Repo != "" && !ID(l.Repo) || l.Resource != "" && (!ID(l.Resource) || l.Repo != "") || !ValidPatterns(l.Include, l.Exclude) {
		return false
	}
	if !one(l.Type, "design_system stack authentication library template api_contract custom") || l.Type == "custom" && (!ID(l.Custom) || strings.TrimSpace(l.Forward) == "" || strings.TrimSpace(l.Reverse) == "" || Safe(l.Forward) != l.Forward || Safe(l.Reverse) != l.Reverse) {
		return false
	}
	if l.Mode == "reference" {
		return l.Initial == "" && l.InitialRelease == "" && l.Choice == "" && l.Watch == (Watch{})
	}
	if l.Watch.Kind != "release" && l.InitialRelease != "" {
		return false
	}
	if !one(l.Mode, "track snapshot") || !one(l.Choice, "pending reviewed applied") || l.Initial != "" && !Revision(l.Initial) || l.Initial == "" && (l.Watch.Kind != "release" || l.Choice != "pending" || l.Mode == "snapshot") {
		return false
	}
	w := l.Watch
	switch w.Kind {
	case "resource":
		return l.Resource != "" && digestPattern.MatchString(l.Initial) && w == (Watch{Kind: "resource"})
	case "branch":
		return l.Repo != "" && Ref(w.Ref) && SHA(l.Initial) && w == (Watch{Kind: "branch", Ref: w.Ref})
	case "release":
		return l.Repo != "" && ID(w.Component) && policy(w.Target, w.Criterion) && Safe(w.Target) == w.Target && w.Ref == "" && (l.Initial == "" && l.InitialRelease == "" || SHA(l.Initial) && ID(l.InitialRelease))
	}
	return false
}

type LinkFact struct {
	Doc                                                   `yaml:",inline"`
	Consumer                                              string `yaml:"consumer_project_id"`
	LinkID                                                string `yaml:"link_id"`
	Generation                                            int
	Sequence                                              int
	At                                                    time.Time
	Action, Actor, Previous, Revision, Summary, Rationale string
	Observation                                           string `yaml:"observation_id"`
	Release                                               string `yaml:"release_id"`
	Task                                                  string `yaml:"task_id"`
	Run                                                   string `yaml:"command_run_id"`
	Starter                                               string `yaml:"starter_id"`
	Commit                                                string `yaml:"consumer_commit"`
	Until                                                 time.Time
	Included, Outstanding                                 []string
	Payload                                               string
	Definition                                            *Link `yaml:",omitempty"`
}

func (f LinkFact) Valid() bool {
	if !ID(f.Consumer) || !ID(f.LinkID) || f.Generation < 1 || f.Sequence < 1 || f.At.IsZero() || !ID(f.Actor) || !one(f.Action, "define edit archive restore skip adopt partial task snooze rebaseline transfer starter") || f.Commit != "" && !SHA(f.Commit) || f.Revision != "" && !Revision(f.Revision) {
		return false
	}
	for _, id := range []string{f.Previous, f.Task, f.Run, f.Release, f.Starter} {
		if id != "" && !ID(id) {
			return false
		}
	}
	if f.Action == "define" {
		l := f.Definition
		return l != nil && l.ID == f.LinkID && l.Consumer == f.Consumer && l.Generation == f.Generation && l.Valid() && l.Initial == f.Revision
	}
	if f.Definition != nil {
		return false
	}
	if one(f.Action, "skip adopt rebaseline partial") && (f.Revision == "" || strings.TrimSpace(f.Rationale) == "") {
		return false
	}
	return (f.Action != "task" || ID(f.Task)) && (f.Action != "snooze" || !f.Until.IsZero())
}

type Delta struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	Old  string `json:"old_path,omitempty"`
	Blob string `json:"blob,omitempty"`
	Mode string `json:"mode,omitempty"`
	Size int64  `json:"size"`
}
type Relationship struct {
	Link
	SchemaVersion   int        `json:"schema"`
	LinkID          string     `json:"link_id"`
	Facts           []LinkFact `json:"-"`
	Head            string     `json:"event_head"`
	Reviewed        string     `json:"reviewed_revision"`
	Applied         string     `json:"-"`
	AppliedValue    *string    `json:"applied_revision"`
	ReviewedRelease string     `json:"reviewed_release_id"`
	AppliedRelease  string     `json:"applied_release_id"`
	Observed        string     `json:"observed_revision"`
	Release         string     `json:"release_id"`
	Observation     string     `json:"observation_id"`
	Token           string     `json:"review_token"`
	State           string     `json:"state"`
	Code            string     `json:"reason_code"`
	Problem         string     `json:"problem,omitempty"`
	Changes         []Delta    `json:"changes"`
	Dirty           []string   `json:"dirty,omitempty"`
	Count           int        `json:"matched_count"`
	Complete        bool       `json:"complete"`
	Stale           bool       `json:"stale"`
	Until           time.Time  `json:"snooze_until"`
	Task            string     `json:"task_id,omitempty"`
	TaskStatus      string     `json:"task_status,omitempty"`
	Run             string     `json:"command_run_id,omitempty"`
	Starter         string     `json:"starter_id,omitempty"`
	Basis           string     `json:"basis"`
	Size            int64      `json:"size"`
	Binding         string     `json:"-"`
}

func (p *Project) Relationship(id string) *Relationship {
	for _, v := range p.Uses {
		if v.ID == id {
			return v
		}
	}
	return nil
}
func Fold(l Link, facts []LinkFact) *Relationship {
	r := &Relationship{Link: l, SchemaVersion: 1, LinkID: l.ID, Facts: facts, Basis: "reviewed", State: "unchecked"}
	if l.Choice == "reviewed" || l.Choice == "applied" {
		r.Reviewed = l.Initial
		r.ReviewedRelease = l.InitialRelease
	}
	if l.Choice == "applied" {
		r.Applied = l.Initial
		r.AppliedRelease = l.InitialRelease
	}
	gen := 0
	var definition *Link
	seen := map[string]bool{}
	for i, f := range facts {
		if f.LinkID != l.ID || f.Consumer != l.Consumer || f.Sequence != i+1 || f.Previous != r.Head || seen[f.ID] {
			return nil
		}
		if f.Action == "define" {
			if f.Definition == nil || f.Definition.InitialRelease != f.Release {
				return nil
			}
			definition = f.Definition
			gen++
			if gen == l.Generation && (f.Definition.Scope() != l.Scope() || f.Revision != l.Initial || f.Definition.Choice != l.Choice || f.Definition.InitialRelease != l.InitialRelease) {
				return nil
			}
		}
		if f.Generation != gen {
			return nil
		}
		if !one(f.Action, "define edit archive restore") {
			if definition == nil || definition.Mode == "reference" || f.Observation == "" || f.Revision == "" || (definition.Resource != "") != digestPattern.MatchString(f.Revision) || (definition.Watch.Kind == "release") != (f.Release != "") {
				return nil
			}
		}
		seen[f.ID] = true
		r.Head = f.ID
		if gen != l.Generation {
			continue
		}
		if f.Starter != "" {
			r.Starter = f.Starter
		}
		if slices.Contains([]string{"skip", "adopt", "rebaseline"}, f.Action) {
			r.Reviewed = f.Revision
			r.ReviewedRelease = f.Release
		}
		if f.Action == "adopt" {
			r.Applied = f.Revision
			r.AppliedRelease = f.Release
		}
	}
	if gen != l.Generation && !(gen == 0 && l.Generation == 1 && len(facts) == 0) {
		return nil
	}
	if r.Applied != "" {
		r.AppliedValue = &r.Applied
	}
	return r
}
