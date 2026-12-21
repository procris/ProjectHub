package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"strconv"
	"strings"
)

func unstagedLines(r Repo) []string {
	if len(r.UnstagedPaths) == 0 {
		return nil
	}
	lines := []string{i18n.T("Unstaged files") + ":"}
	for _, path := range r.UnstagedPaths {
		if Safe(path) != path || strings.TrimSpace(path) != path {
			path = strconv.Quote(path)
		}
		lines = append(lines, "• "+path)
	}
	return lines
}

func gitTracking(r Repo, enabled bool, target, criterion, initial string) Repo {
	r.Release.Enabled = enabled
	if !enabled {
		return r
	}
	if len(r.Components) == 0 {
		r.Release.Target, r.Release.Criterion = target, criterion
	} else if r.Release.Target == "" || r.Release.Criterion == "" {
		// Older disabled policies can lack the required repository defaults.
		if len(r.Components[0].Targets) > 0 {
			t := r.Components[0].Targets[0]
			r.Release.Target, r.Release.Criterion = t.ID, t.Criterion
		}
	}
	r.Release.Initial = ""
	if initial == "never" {
		r.Release.Initial = "never"
	}
	return r
}

func gitStatus(r Repo) string {
	switch {
	case r.Inactive:
		return i18n.T("Inactive attachment")
	case !r.StatusOK:
		return "Git · " + i18n.T("Unavailable")
	case r.Empty:
		return "Git · " + r.Branch + " · " + i18n.T("No commits")
	case r.Branch == "(detached)":
		return "Git · " + i18n.T("Detached HEAD") + " " + r.Prefix(r.Head)
	default:
		return "Git · " + r.Branch + " · " + i18n.T("available")
	}
}

func worktreeStatus(r Repo) string {
	if r.Inactive {
		return i18n.T("Inactive attachment")
	}
	if !r.StatusOK {
		return i18n.T("Working tree") + " · " + i18n.T("Unavailable")
	}
	if r.Dirty == 0 {
		return i18n.T("Working tree clean")
	}
	counts := f(i18n.T("staged %d · unstaged %d · untracked %d"), r.Staged, r.Unstaged, r.Untracked)
	if r.Conflicts > 0 {
		counts += " · " + f(i18n.T("conflicts %d"), r.Conflicts)
	}
	return i18n.T("Working tree") + " · " + counts
}

func releaseStatus(r Repo) string {
	if !r.Release.Enabled {
		return i18n.T("Release tracking off")
	}
	if r.State == "unknown" && r.Problem == "" && r.Last.SHA == "" {
		return i18n.T("Unknown baseline") + " · " + i18n.T("Record the previous release or select never")
	}
	if r.Problem != "" {
		return i18n.T("Release tracking on") + " · " + i18n.T("Unavailable")
	}
	return i18n.T("Release tracking on") + " · " + state(r)
}

func repoStatus(r Repo) string {
	if r.WithoutGit() {
		if r.Problem != "" {
			return r.Problem
		}
		return i18n.T("No Git") + " · " + r.Path
	}
	if r.Inactive {
		return gitStatus(r)
	}
	text := gitStatus(r) + " · " + worktreeStatus(r) + " · " + releaseStatus(r)
	if r.Problem != "" {
		text += " · " + r.Problem
	}
	return text
}

func (m *Model) gitDetail(title, sha string, lines ...string) {
	prev := m.modal
	m.details(title, append([]string{sha}, lines...)...)
	m.modal.prev = prev
	m.modal.meta = map[int]int{0: width(sha)}
	if SHA(sha) {
		m.modal.hint = i18n.T("C Copy full SHA")
		m.modal.actions = map[string]func() tea.Cmd{"c": func() tea.Cmd { return m.copyText(sha) }}
	}
}

func (m *Model) gitHistory(title string, log []Commit) {
	prev := m.modal
	prefixes := GitPrefixes(log)
	lines := make([]string, len(log))
	for i, c := range log {
		lines[i] = prefixes[c.SHA] + " " + c.Title
	}
	m.menu(title, lines, func(i int) tea.Cmd {
		c := log[i]
		m.gitDetail(title, c.SHA, c.Title, c.At.Local().String())
		m.modal.meta[2] = width(c.At.Local().String())
		return nil
	})
	m.modal.prev = prev
	m.modal.meta = map[int]int{}
	for i, c := range log {
		m.modal.meta[i] = width(prefixes[c.SHA])
	}
}
