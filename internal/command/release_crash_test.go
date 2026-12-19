package command

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAttemptJournalCrash(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux worker crash")
	}
	if os.Getenv("PHUB_CRASH_FIXTURE") == "child" {
		s := New(markdown.Store{Home: os.Getenv("PHUB_FIXTURE_HOME"), Machine: "test"})
		b := &ReleaseBinding{Stream: Stream{Project: "p", Repo: "a", Component: "default", Target: "production", Criterion: "deploy"}, Campaign: "plan", Item: "item", Attempt: "attempt", Job: "job", SHA: strings.Repeat("a", 40), Method: "workspace/check"}
		p := Plan{Schema: 1, Project: "p", Request: Request{Project: "p", Name: b.Method, Release: b}, Command: b.Method, Participants: []Participant{{ID: "a", Root: "/example"}}, Steps: []string{"process"}}
		p.Fingerprint = p.seal()
		if _, e := s.start(p); e != nil {
			t.Fatal(e)
		}
		self, e := os.FindProcess(os.Getpid())
		if e != nil {
			t.Fatal(e)
		}
		_ = self.Kill()
		return
	}
	s, _ := setup(t, 0)
	if err := s.Save("p", "", "check", "workspace", definition("check", "workspace", "git", "[]"), ""); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestAttemptJournalCrash$")
	child.Env = append(os.Environ(), "PHUB_CRASH_FIXTURE=child", "PHUB_FIXTURE_HOME="+s.Store.Home)
	if e := child.Run(); e == nil || child.ProcessState == nil || child.ProcessState.ExitCode() != -1 {
		t.Fatal(e)
	}
	id := s.Correlated("p", "attempt")
	if id == "" {
		t.Fatal("correlation missing")
	}
	r, e := s.Show(id)
	if e != nil || len(r.Events) != 0 || r.State != "uncertain" {
		t.Fatal(e, r)
	}
	if result := s.Resume(t.Context(), id, "", approve, nil); result.Code != "RECONCILE_CAMPAIGN" {
		t.Fatal(result)
	}
	if _, e = os.Stat(filepath.Join(s.Store.Home, "runs", id, "events", "00000001.md")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
