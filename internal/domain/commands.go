package domain

import (
	"fmt"
	"github.com/procris/ProjectHub/internal/i18n"
	"time"
)

type VersionPolicy struct {
	Adapter  string         `yaml:"adapter,omitempty"`
	Strategy string         `yaml:"strategy,omitempty"`
	Path     string         `yaml:"path,omitempty"`
	Lockfile string         `yaml:"lockfile,omitempty"`
	Include  []string       `yaml:"include,omitempty"`
	Exclude  []string       `yaml:"exclude,omitempty"`
	Command  string         `yaml:"command,omitempty"`
	Current  string         `yaml:"current,omitempty"`
	Next     string         `yaml:"next,omitempty"`
	Files    []string       `yaml:"files,omitempty"`
	Extra    map[string]any `yaml:",inline" json:"-"`
}
type CommandPolicy struct {
	Version  VersionPolicy  `yaml:"version,omitempty"`
	Validate []string       `yaml:"validate,omitempty"`
	Extra    map[string]any `yaml:",inline" json:"-"`
}
type CommandSummary struct {
	FailureRevision                                       string            `json:"-"`
	Transfers                                             map[string]string `json:"-"`
	ID, Title, Project, State, Code, Repo, Step, Evidence string
	At                                                    time.Time
}

func (p *Project) CommandReasons() {
	for _, r := range p.Commands {
		switch r.State {
		case "succeeded", "finished_local", "skipped":
			continue
		}
		code := r.Code
		if code == "" {
			code = "COMMAND_UNCERTAIN"
		}
		revision := r.FailureRevision
		for _, batch := range p.Batches {
			for _, event := range batch.Events {
				if event.Run == r.ID {
					revision = ""
				}
			}
		}
		p.Reasons = append(p.Reasons, Reason{Revision: revision, Code: code, Project: p.ID, Severity: "warning", Short: "! " + r.Title + " · " + Short(r.ID), Message: fmt.Sprintf(i18n.T("%s · %s · %s · %s · %s"), p.Title, r.Title, r.Repo, r.Step, r.Evidence), Action: i18n.T("Inspect command history before resuming"), Facts: map[string]any{"run_id": r.ID, "state": r.State}})
	}
}
