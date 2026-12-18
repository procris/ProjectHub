package domain

import (
	"strings"
	"time"
)

type Input struct {
	Link                        Link
	ID                          string
	Purpose                     string
	Technology, Version, Module string
}
type Choice struct{ Action, Path, Reason string }
type CopyFile struct {
	Input                     string
	Source                    string
	Destination               string
	Kind                      string
	Before, After, Blob, Mode string
	Size                      int64
	Reason                    string
}

func (f CopyFile) Key() string { return f.Input + ":" + f.Source }

type Starter struct {
	Binding     string
	Doc         `yaml:",inline"`
	Project     string `yaml:"project_id"`
	Title       string
	Repo        string `yaml:"consumer_repo_id"`
	Inputs      []Input
	Choices     map[string]Choice
	Files       []CopyFile
	Conflicts   []string
	Policy      int
	State       string
	Fingerprint string
	Created     time.Time `yaml:"created_at"`
	Brief       string    `yaml:"-" json:"-"`
}

func (s Starter) Seal() string {
	s.Doc = Doc{}
	s.Fingerprint = ""
	s.Created = time.Time{}
	if len(s.Conflicts) == 0 {
		s.Conflicts = nil
	}
	if len(s.Files) == 0 {
		s.Files = nil
	}
	if len(s.Choices) == 0 {
		s.Choices = nil
	}
	s.Inputs = append([]Input(nil), s.Inputs...)
	for i := range s.Inputs {
		l := &s.Inputs[i].Link
		if len(l.Include) == 0 {
			l.Include = nil
		}
		if len(l.Exclude) == 0 {
			l.Exclude = nil
		}
	}
	return Seal(s)
}
func (s Starter) Valid() bool {
	if !ID(s.Project) || s.Policy != 1 || len(s.Inputs) == 0 || s.Fingerprint != s.Seal() || !one(s.State, "draft ready") {
		return false
	}
	for _, row := range s.Inputs {
		if !ID(row.ID) || row.Link.Consumer != s.Project || row.ID != row.Link.ID || !row.Link.Valid() {
			return false
		}
	}
	return true
}

type Brief struct {
	Doc         `yaml:",inline"`
	Project     string `yaml:"project_id"`
	Fingerprint string
}

func (p *Project) Starter(id string) *Starter {
	for i := range p.Starters {
		if p.Starters[i].ID == id {
			return &p.Starters[i]
		}
	}
	return nil
}
func (s Starter) Full(id string) bool {
	found := false
	for _, f := range s.Files {
		if f.Input == id {
			found = true
			if !one(f.Kind, "add replace identical shared") {
				return false
			}
		}
	}
	for key := range s.Choices {
		if strings.HasPrefix(key, id+":") && s.Choices[key].Action == "manual" {
			return false
		}
	}
	return found && s.State == "ready"
}
