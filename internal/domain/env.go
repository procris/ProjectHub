package domain

import (
	"regexp"
	"strings"
	"time"

	"github.com/procris/ProjectHub/internal/sshcheck"
)

type Environment struct {
	Doc               `yaml:",inline"`
	Project           string `yaml:"project_id"`
	Title, Host, User string
	Port              int
	Repo              string `yaml:"repo_id"`
	Component         string `yaml:"component_id"`
	Target            string `yaml:"target_id"`
	Active            bool
	Local             EnvCheck `yaml:"-" json:"-"`
}

type EnvCheck struct {
	Identity, State string
	Checked         time.Time
}

var envSecret = regexp.MustCompile(`(?i)private[ \t]+key|(?:password|passphrase|token|secret)\s*[:=]|://[^/\s]+@`)

func (e Environment) Valid() bool {
	if !ID(e.Project) || strings.TrimSpace(e.Title) == "" || Safe(e.Title) != e.Title ||
		!sshcheck.Valid(e.Host, e.User, e.Port) || envSecret.MatchString(e.Title+"\n"+e.Body) {
		return false
	}
	for _, id := range []string{e.Repo, e.Component, e.Target} {
		if id != "" && !ID(id) {
			return false
		}
	}
	return true
}

func (e Environment) Linked(p *Project) bool {
	if p == nil || p.ID != e.Project {
		return false
	}
	if e.Repo == "" {
		return e.Component == "" && e.Target == ""
	}
	r := p.Repo(e.Repo)
	if r == nil {
		return false
	}
	if e.Component == "" && e.Target == "" {
		return true
	}
	if len(r.Components) == 0 {
		return (e.Component == "" || e.Component == "default") && (e.Target == "" || r.Release.Target == e.Target)
	}
	for _, c := range r.Components {
		if e.Component != "" && c.ID != e.Component {
			continue
		}
		if e.Target == "" {
			return true
		}
		for _, t := range c.Targets {
			if t.ID == e.Target {
				return true
			}
		}
	}
	return false
}
