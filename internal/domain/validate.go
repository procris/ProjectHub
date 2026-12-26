package domain

import (
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/i18n"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var reserved = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
var shaPattern = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

func ID(s string) bool  { return idPattern.MatchString(s) && !reserved.MatchString(s) }
func SHA(s string) bool { return shaPattern.MatchString(s) }
func HTTP(s string) bool {
	u, e := url.ParseRequestURI(s)
	return e == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}
func one(s, values string) bool { return slices.Contains(strings.Fields(values), s) }
func policy(target, criterion string) bool {
	return strings.TrimSpace(target) != "" && one(criterion, "deploy package tag")
}
func pathOK(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	s, ok := strings.CutPrefix(p, "root://")
	k, rest, _ := strings.Cut(s, "/")
	return ok && ID(k) && (rest == "" || filepath.IsLocal(rest))
}
func Ref(s string) bool {
	if !strings.HasPrefix(s, "refs/heads/") || strings.ContainsAny(s, ` ~^:?*[\`) || strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.HasSuffix(s, ".") || Safe(s) != s {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
func Validate(d Doc, value any) error {
	if d.Schema != 1 || !ID(d.ID) {
		return fmt.Errorf(i18n.T("Invalid schema or ID: %d / %s"), d.Schema, d.ID)
	}
	bad := errors.New(i18n.T("Check required fields for ") + d.Kind)
	switch v := value.(type) {
	case *WarningPreferences:
		if d.Kind != "warning_preferences" {
			return bad
		}
		for _, key := range v.Hidden {
			if len(key) != 64 || !SHA(key) {
				return bad
			}
		}
	case *Batch:
		if !v.Valid() {
			return bad
		}
	case *BatchEvent:
		if !v.Valid() {
			return bad
		}
	case *Environment:
		if d.Kind != "environment" || !v.Valid() {
			return bad
		}
	case *Starter:
		if d.Kind != "starter" || !v.Valid() {
			return bad
		}
	case *Brief:
		if d.Kind != "starter_brief" || !ID(v.Project) || v.Fingerprint == "" {
			return bad
		}
	case *Link:
		if d.Kind != "relationship" || !v.Valid() {
			return bad
		}
	case *LinkFact:
		if d.Kind != "link_event" || !v.Valid() {
			return bad
		}
	case *Campaign:
		if d.Kind != "release_plan" || !ID(v.Project) {
			return bad
		}
	case *Observation:
		if d.Kind != "release_observation" || !ID(v.Project) {
			return bad
		}
	case *Job:
		if d.Kind != "release_job" || !ID(v.Project) {
			return bad
		}
	case *AgentRun:
		if d.Kind != "run" || !ID(v.Project) || !ID(v.Task) || !ID(v.Repo) || v.Tool != "opencode" || !one(v.Mode, "run interactive") || !one(v.Status, "unverified success cancelled interrupted failed launch_failed") || v.Start.IsZero() || v.End.IsZero() != (v.Status == "unverified") {
			return bad
		}
	case *Decision:
		if d.Kind != "decision" || !ID(v.Project) || strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Outcome) == "" || v.Recorded.IsZero() || v.Supersedes == d.ID {
			return bad
		}
		for _, id := range []string{v.Task, v.Repo, v.Resource, v.Supersedes} {
			if id != "" && !ID(id) {
				return bad
			}
		}
	case *Idea:
		if d.Kind != "idea" || strings.TrimSpace(v.Title) == "" || v.Created.IsZero() || v.Updated.IsZero() || !one(v.State, "active archived converted") || v.State == "converted" && (!ID(v.Project) || !ID(v.Operation) || v.Task != "" && !ID(v.Task)) {
			return bad
		}
	case *Settings:
		n := v.Notifications
		if n.QuietStart < 0 || n.QuietStart > 23 || n.QuietEnd < 0 || n.QuietEnd > 23 || n.RepeatHours < 0 || n.RepeatHours > 8760 {
			return bad
		}
		if d.Kind != "settings" || d.ID != "app" || !i18n.ValidCode(v.Language) || !one(v.Theme, "dark light mono") || !one(v.View, "grid list") || v.RefreshSeconds != 0 && (v.RefreshSeconds < 5 || v.RefreshSeconds > 86400) {
			return errors.New(i18n.T("Invalid settings"))
		}
	case *Workspace:
		if d.Kind != "workspace" || strings.TrimSpace(v.Title) == "" {
			return bad
		}
	case *Machine:
		if d.Kind != "machine" {
			return bad
		}
		for k, p := range v.Roots {
			if !ID(k) || !filepath.IsAbs(p) {
				return fmt.Errorf(i18n.T("Root %s: an ID and absolute path are required"), k)
			}
		}
	case *Project:
		if d.Kind != "project" || !one(v.Stage, "idea research active paused maintenance archived") || strings.TrimSpace(v.Title) == "" || v.Created.IsZero() || v.Updated.IsZero() {
			return bad
		}
		seen := map[string]bool{}
		for _, r := range v.Repos {
			if !validComponents(r) {
				return fmt.Errorf("INVALID_COMPONENT: %s", r.ID)
			}
			validBranch := Ref(r.Ref)
			if r.Unversioned {
				validBranch = r.Ref == "" && !r.Release.Enabled && len(r.Components) == 0
			}
			if !ID(r.ID) || seen[r.ID] || strings.TrimSpace(r.Title) == "" || !pathOK(r.Path) || !validBranch || r.Release.Enabled && !policy(r.Release.Target, r.Release.Criterion) || r.Release.Initial != "" && r.Release.Initial != "never" {
				return fmt.Errorf(i18n.T("Check ID, path, branch and release tracking: %s"), r.ID)
			}
			seen[r.ID] = true
		}
		clear(seen)
		for _, r := range v.Resources {
			if !ID(r.ID) || seen[r.ID] || strings.TrimSpace(r.Title) == "" {
				return bad
			}
			seen[r.ID] = true
			switch r.Type {
			case "file", "directory":
				if !pathOK(r.Path) {
					return errors.New(i18n.T("An absolute path or root:// is required"))
				}
			case "obsidian":
				if r.Vault == "" || r.Note == "" || r.Path != "" && !pathOK(r.Path) {
					return errors.New(i18n.T("Check the vault, note and path"))
				}
			case "url":
				if !HTTP(r.URL) {
					return errors.New(i18n.T("An HTTP(S) URL is required"))
				}
			default:
				return bad
			}
		}
	case *Change:
		if d.Kind != "transition" || !ID(v.Project) || !ID(v.Task) || !ID(v.Actor) || v.Recorded.IsZero() || v.From == v.To || !one(v.From, "idea todo doing review done archived") || !one(v.To, "idea todo doing review done archived") {
			return bad
		}
	case *WorkspaceTask:
		if d.Kind != "workspace_task" || !v.valid() {
			return bad
		}
	case *WorkspaceChange:
		if d.Kind != "workspace_change" || !ID(v.Task) || !ID(v.Actor) || v.Recorded.IsZero() || len(v.Fields) == 0 || !one(v.To, "idea todo doing review done archived") || v.From != "" && !one(v.From, "idea todo doing review done archived") {
			return bad
		}
	case *Task:
		if v.Batch != "" && !ID(v.Batch) {
			return bad
		}
		if d.Kind != "task" || !ID(v.Project) || strings.TrimSpace(v.Title) == "" || !one(v.Status, "idea todo doing review done archived") || !one(v.Priority, "low normal high") || v.Created.IsZero() || v.Updated.IsZero() {
			return bad
		}
		for _, a := range [][]string{v.Repositories, v.Resources} {
			for _, id := range a {
				if !ID(id) {
					return bad
				}
			}
		}
	case *Event:
		if v.Component != "" && !ID(v.Component) {
			return bad
		}
		if v.Source == "verified" && ID(v.Report) && ID(v.Campaign) && ID(v.Item) && ID(v.Attempt) && HTTP(v.Evidence) {
			copy := *v
			copy.Source = "manual"
			return Validate(d, &copy)
		}
		if !ID(v.Project) || v.Recorded.IsZero() {
			return bad
		}
		if d.Kind == "release_void" {
			if !ID(v.ReleaseID) || strings.TrimSpace(v.Reason) == "" {
				return bad
			}
		} else if d.Kind != "release" || !ID(v.Repo) || !policy(v.Target, v.Criterion) || v.Source != "manual" || strings.TrimSpace(v.Version) == "" || !SHA(v.SHA) || v.Released.IsZero() || v.Evidence != "" && !HTTP(v.Evidence) {
			return errors.New(i18n.T("Check target, criterion, version, SHA, time and HTTP(S) link"))
		}
	default:
		return bad
	}
	return nil
}
