package command

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRiskWarnings(t *testing.T) {
	for _, text := range []string{"git push origin main", "git status", "go test ./...", "Review the project", "npm run build"} {
		if Dangerous(text) {
			t.Errorf("unexpected warning: %q", text)
		}
	}
	for _, text := range []string{"git push --force-with-lease", "git push -f origin main", "git push origin +HEAD:main", "git push origin :main", "git branch -D old", "git reset --hard", "rm -rf dir", "rmdir dir", "purge cache", "psql -c DROP TABLE items", "kubectl delete job test", "Удали файл", "git clean -fd"} {
		if !Dangerous(text) {
			t.Errorf("missing warning: %q", text)
		}
	}
	for _, args := range []string{"push origin main", "push origin main --force"} {
		plan := Plan{Participants: []Participant{{Programs: []Invocation{{Exe: "git", args: strings.Fields(args)}}}}}
		count := 0
		review := ConfirmRisks(func(_ context.Context, r Review) bool {
			if r.Stage != "danger" || len(r.Details) == 0 {
				t.Fatal(r)
			}
			count++
			return true
		})
		for _, stage := range []string{"trust", "local", "commit", "verify", "push"} {
			if !review(t.Context(), Review{Stage: stage, Plan: plan}) {
				t.Fatal(stage)
			}
		}
		if count > 1 || (count == 1) != strings.Contains(args, "--force") {
			t.Fatal(args, count)
		}
	}
}

func TestRiskDeclineStopsRun(t *testing.T) {
	s, _ := setup(t, 0)
	text := definition("check", "workspace", "git", "[push, --force, origin, main]")
	if err := s.Save("p", "", "check", "workspace", text, ""); err != nil {
		t.Fatal(err)
	}
	p, err := s.Plan(t.Context(), Request{Project: "p", Name: "workspace/check"})
	if err != nil || len(p.Blockers) > 0 {
		t.Fatal(err, p.Blockers)
	}
	asked := 0
	r := s.Execute(t.Context(), p, ConfirmRisks(func(context.Context, Review) bool { asked++; return false }), nil)
	if asked != 1 || r.State != "blocked" || len(s.History("")) != 0 {
		t.Fatal(asked, r.State, r.Code)
	}
}

func TestRiskScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "action.sh")
	for _, text := range []string{"git push origin main", "git push -f origin main"} {
		file(t, path, text)
		if riskyScript(Invocation{Script: path, ScriptHash: digest([]byte(text))}) != strings.Contains(text, "-f") {
			t.Fatal(text)
		}
	}
}
