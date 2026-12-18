package domain

import (
	"errors"
	"fmt"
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
		return fmt.Errorf("неверная схема или ID: %d / %s", d.Schema, d.ID)
	}
	bad := errors.New("проверьте обязательные поля " + d.Kind)
	switch v := value.(type) {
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
				return fmt.Errorf("корень %s: нужен ID и абсолютный путь", k)
			}
		}
	case *Project:
		if d.Kind != "project" || !one(v.Stage, "idea research active paused maintenance archived") || strings.TrimSpace(v.Title) == "" || v.Created.IsZero() || v.Updated.IsZero() {
			return bad
		}
		seen := map[string]bool{}
		for _, r := range v.Repos {
			if !ID(r.ID) || seen[r.ID] || strings.TrimSpace(r.Title) == "" || !pathOK(r.Path) || !Ref(r.Ref) || r.Release.Enabled && !policy(r.Release.Target, r.Release.Criterion) || r.Release.Initial != "" && r.Release.Initial != "never" {
				return fmt.Errorf("проверьте ID, путь, ветку и контроль релиза: %s", r.ID)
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
					return errors.New("нужен абсолютный путь или root://")
				}
			case "obsidian":
				if r.Vault == "" || r.Note == "" || r.Path != "" && !pathOK(r.Path) {
					return errors.New("проверьте vault, note и путь")
				}
			case "url":
				if !HTTP(r.URL) {
					return errors.New("нужен HTTP(S) URL")
				}
			default:
				return bad
			}
		}
	case *Task:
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
		if !ID(v.Project) || v.Recorded.IsZero() {
			return bad
		}
		if d.Kind == "release_void" {
			if !ID(v.ReleaseID) || strings.TrimSpace(v.Reason) == "" {
				return bad
			}
		} else if d.Kind != "release" || !ID(v.Repo) || !policy(v.Target, v.Criterion) || v.Source != "manual" || strings.TrimSpace(v.Version) == "" || !SHA(v.SHA) || v.Released.IsZero() || v.Evidence != "" && !HTTP(v.Evidence) {
			return errors.New("проверьте цель, критерий, версию, SHA, время и HTTP(S) ссылку")
		}
	default:
		return bad
	}
	return nil
}
