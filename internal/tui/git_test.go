package tui

import (
	"reflect"
	"strings"
	"testing"

	. "github.com/procris/ProjectHub/internal/domain"
)

func TestGitTrackingPreservesStreams(t *testing.T) {
	r := Repo{Release: Policy{Enabled: true, Target: "prod", Criterion: "tag", Initial: "never"},
		Components: []Component{{ID: "api", Include: []string{"src/**"}, Targets: []Target{{ID: "qa", Criterion: "package"}}}},
		Scan:       Scan{Last: Event{SHA: strings.Repeat("a", 40)}}}
	off := gitTracking(r, false, "other", "deploy", "unknown")
	if off.Release.Enabled || len(off.Streams()) != 0 || off.Release.Initial != "never" {
		t.Fatal(off)
	}
	if on := gitTracking(off, true, "other", "deploy", "never"); !reflect.DeepEqual(on, r) {
		t.Fatal(on)
	}
	if on := gitTracking(Repo{}, true, "prod", "deploy", "unknown"); on.Release.Initial != "" {
		t.Fatal("implicit first release")
	}
}

func TestGitStatusLabels(t *testing.T) {
	r := Repo{Ref: "refs/heads/main", Scan: Scan{Branch: "topic", StatusOK: true, State: "disabled"}}
	for _, want := range []string{"Git · topic · available", "Working tree clean", "Release tracking off"} {
		if !strings.Contains(repoStatus(r), want) {
			t.Fatal(repoStatus(r))
		}
	}
	r.Release.Enabled, r.State = true, "unknown"
	if !strings.Contains(repoStatus(r), "Unknown baseline") {
		t.Fatal(repoStatus(r))
	}
	r.Problem = "missing ref"
	if !strings.Contains(repoStatus(r), "Working tree clean") || !strings.Contains(repoStatus(r), r.Problem) {
		t.Fatal(repoStatus(r))
	}
	r.Branch, r.Dirty, r.Conflicts = "(detached)", 1, 1
	if !strings.Contains(repoStatus(r), "Detached HEAD") || !strings.Contains(worktreeStatus(r), "conflicts 1") {
		t.Fatal(repoStatus(r))
	}
	r.StatusOK, r.Problem = false, "failed · stale: abcdef01"
	if !strings.Contains(repoStatus(r), r.Problem) || !strings.Contains(worktreeStatus(r), "Unavailable") || strings.Contains(worktreeStatus(r), "0") {
		t.Fatal(repoStatus(r))
	}
	r.Inactive = true
	if repoStatus(r) != "Inactive attachment" {
		t.Fatal(repoStatus(r))
	}
}

func TestGitHistoryDetail(t *testing.T) {
	a, b := "12345678"+strings.Repeat("a", 32), "12345678"+strings.Repeat("b", 32)
	log := []Commit{{SHA: a, Title: "first"}, {SHA: b, Title: "second"}}
	m := &Model{}
	r := Repo{Ref: "refs/heads/main", Scan: Scan{Branch: "topic", StatusOK: true, Head: b, Tip: a, Log: log}}
	m.repoDetail(&Project{}, r)
	lines := strings.Join(m.modal.lines, "\n")
	if strings.Contains(lines, a) || strings.Contains(lines, b) || !strings.Contains(lines, a[:9]+" first") || !strings.Contains(lines, r.Ref) || !strings.Contains(lines, r.Branch) {
		t.Fatal(lines)
	}
	m.gitHistory("main", log)
	d := m.modal
	if d.lines[1] != b[:9]+" second" {
		t.Fatal(d.lines)
	}
	d.choose(1)
	if m.modal.lines[0] != b || m.modal.actions["c"] == nil || m.modal.prev != d {
		t.Fatal("expected exact SHA and copy action")
	}
}

func TestGitTrackingForm(t *testing.T) {
	m := &Model{}
	m.editRepo(&Project{}, nil)
	d := m.modal
	if d.values()[3] != "off" || d.values()[6] != "unknown" || !d.hidden(4) || !d.hidden(5) || !d.hidden(6) {
		t.Fatal(d.values())
	}
	d.fields[3].input.SetValue("on")
	if d.hidden(4) || d.hidden(5) || d.hidden(6) {
		t.Fatal("missing tracking controls")
	}
	r := Repo{Release: Policy{Enabled: true, Initial: "never"}, Components: []Component{{ID: "api"}}}
	m.editRepo(&Project{}, &r)
	d = m.modal
	if !d.hidden(4) || !d.hidden(5) || d.hidden(6) || d.values()[6] != "never" {
		t.Fatal(d.values())
	}
}
