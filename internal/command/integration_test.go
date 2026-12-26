package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatal(args, e, string(b))
	}
	return strings.TrimSpace(string(b))
}
func file(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0700); err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T, n int) (*Service, []string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := markdown.Store{Home: t.TempDir(), Machine: "test"}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0).UTC()
	p := Project{Meta: Meta{Doc: Doc{ID: "p", Kind: "project", Schema: 1}, Title: "Test", Created: at, Updated: at}, Stage: "active"}
	var dirs []string
	for i := range n {
		id := string(rune('a' + i))
		dir := t.TempDir()
		dirs = append(dirs, dir)
		remote := t.TempDir()
		git(t, remote, "init", "--bare", "-b", "main")
		git(t, dir, "init", "-b", "main")
		git(t, dir, "config", "user.name", "Test")
		git(t, dir, "config", "user.email", "test@example.invalid")
		file(t, filepath.Join(dir, "VERSION"), "1.0.0\n")
		file(t, filepath.Join(dir, "code"), "original\n")
		git(t, dir, "add", "VERSION", "code")
		git(t, dir, "commit", "-m", "base")
		git(t, dir, "remote", "add", "origin", remote)
		git(t, dir, "push", "-u", "origin", "main")
		p.Repos = append(p.Repos, Repo{ID: id, Title: id, Path: dir, Ref: "refs/heads/main", Commands: CommandPolicy{Version: VersionPolicy{Adapter: "version"}}})
	}
	if err := s.Save(&p); err != nil {
		t.Fatal(err)
	}
	service := New(s)
	service.Now = func() time.Time { return at }
	return service, dirs
}
func mustPlan(t *testing.T, s *Service, q Request) Plan {
	t.Helper()
	p, e := s.Plan(t.Context(), q)
	if e != nil || len(p.Blockers) > 0 {
		t.Fatal(e, p.Lines())
	}
	return p
}
func readText(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestInterruptedEffects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hooks")
	}
	for _, step := range []string{"bump/VERSION", "commit", "push"} {
		t.Run(step, func(t *testing.T) {
			s, dirs := setup(t, 1)
			dir := dirs[0]
			file(t, filepath.Join(dir, "code"), "changed")
			file(t, filepath.Join(dir, ".git", "hooks", "pre-push"), "#!/bin/sh\necho push >> .git/count\n")
			p := mustPlan(t, s, Request{Project: "p", Name: Builtin, Message: "new"})
			s.beforeJournal = func(ev EventRecord) error {
				if ev.Step == step && ev.State == "succeeded" {
					return errors.New("lost response")
				}
				return nil
			}
			r := s.Execute(t.Context(), p, approve, nil)
			if r.State != "uncertain" {
				t.Fatal(r.Lines())
			}
			s = New(s.Store)
			if got := s.History("p"); len(got) != 1 || got[0].State != "uncertain" {
				t.Fatal(got)
			}
			r = s.Resume(t.Context(), r.ID, "new", approve, nil)
			if r.State != "succeeded" || readText(t, filepath.Join(dir, "VERSION")) != "1.0.1\n" || git(t, dir, "rev-list", "--count", "HEAD") != "2" || readText(t, filepath.Join(dir, ".git", "count")) != "push\n" {
				t.Fatal(r.Lines())
			}
		})
	}
}
func TestBarriers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hooks")
	}
	for _, scenario := range []string{"validate", "commit", "local", "drift", "remote", "index"} {
		t.Run(scenario, func(t *testing.T) {
			s, dirs := setup(t, 2)
			for _, d := range dirs {
				file(t, filepath.Join(d, "code"), "change")
			}
			switch scenario {
			case "validate":
				p := s.Store.Load().Find("p")
				p.Repos[1].Commands.Validate = []string{"workspace/fail"}
				if e := s.Store.Save(p); e != nil {
					t.Fatal(e)
				}
				file(t, filepath.Join(s.Store.Home, "commands", "fail.md"), definition("fail", "repo", "false", "[]"))
			case "commit":
				file(t, filepath.Join(dirs[1], ".git", "hooks", "pre-commit"), "#!/bin/sh\nexit 1\n")
			}
			p := mustPlan(t, s, Request{Project: "p", Name: Builtin, Message: "new"})
			remote := git(t, dirs[0], "remote", "get-url", "origin")
			r := s.Execute(t.Context(), p, func(_ context.Context, v Review) bool {
				if v.Stage == "local" {
					switch scenario {
					case "drift":
						file(t, filepath.Join(dirs[0], "code"), "again")
					case "remote":
						git(t, dirs[0], "remote", "set-url", "origin", t.TempDir())
					case "index":
						git(t, dirs[0], "add", "code")
					}
				}
				return v.Stage != "verify"
			}, nil)
			state := map[string]string{"validate": "failed", "commit": "failed", "local": "finished_local"}[scenario]
			if state == "" {
				state = "blocked"
			}
			if r.State != state || git(t, remote, "rev-parse", "HEAD") != p.Participants[0].Git.Head {
				t.Fatal(r.Lines())
			}
			for i, d := range dirs {
				want := "1"
				if scenario == "local" || scenario == "commit" && i == 0 {
					want = "2"
				}
				if git(t, d, "rev-list", "--count", "HEAD") != want {
					t.Fatal(r.Lines())
				}
			}
		})
	}
}
func definition(id, cwd, program, args string) string {
	return fmt.Sprintf("---\nschema: 1\nkind: command\nid: %s\ntitle: Build\nscope: workspace\nexecutor: process\ncwd: %s\nprogram: %s\nargs: %s\ntimeout_seconds: 5\nenv_allow: [PHUB_SENTINEL]\nmetadata: {future: keep}\n---\nBody\n", id, cwd, program, args)
}
func TestWorkspaceBinding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX interpreter")
	}
	s, _ := setup(t, 0)
	p := s.Store.Load().Find("p")
	p.ID = "other"
	p.Hash = ""
	p.Title = `a "quoted" 文 ; $(touch injected)`
	if e := s.Store.Save(p); e != nil {
		t.Fatal(e)
	}
	script := filepath.Join(s.Store.Home, "check file.sh")
	file(t, script, "printf '%s' \"$2\" >> \"$1\"\nprintf '\\033[2J%s' \"$PHUB_SENTINEL\"\n")
	t.Setenv("PHUB_SENTINEL", "sentinel-874962")
	text := definition("check", "workspace", "sh", `["check file.sh", "${project.id}", "${project.title}"]`)
	if e := s.Save("p", "", "check", "workspace", text, ""); e != nil {
		t.Fatal(e)
	}
	q := Request{Project: "p", Name: "workspace/check"}
	a := mustPlan(t, s, q)
	q.Project = "other"
	b := mustPlan(t, s, q)
	for _, invalid := range []string{"", "*", "unknown"} {
		if _, e := s.Plan(t.Context(), Request{Project: invalid, Name: q.Name}); e == nil {
			t.Fatal(invalid)
		}
	}
	wrong := a
	wrong.Request.Project = "other"
	if r := s.Execute(t.Context(), wrong, approve, nil); r.State != "blocked" {
		t.Fatal(r)
	}
	out := ""
	first := s.Execute(t.Context(), a, approve, func(v Progress) { out += v.Output })
	if first.State != "succeeded" {
		t.Fatal(first.Lines())
	}
	s.beforeJournal = func(ev EventRecord) error {
		if ev.State == "intent" {
			return errors.New("stop")
		}
		return nil
	}
	second := s.Execute(t.Context(), b, approve, nil)
	if second.State != "uncertain" || first.ID == second.ID {
		t.Fatal(second.Lines())
	}
	s = New(s.Store)
	defer i18n.Use(i18n.Current())
	packs, _ := i18n.Load(s.Store.Home)
	if err := i18n.Select(packs, "ru"); err != nil {
		t.Fatal(err)
	}
	second = s.Resume(t.Context(), second.ID, "", approve, nil)
	if second.State != "succeeded" || readText(t, filepath.Join(s.Store.Home, "p")) != "Test" || readText(t, filepath.Join(s.Store.Home, "other")) != p.Title {
		t.Fatal(second.Lines())
	}
	if _, e := os.Stat(filepath.Join(s.Store.Home, "injected")); !os.IsNotExist(e) {
		t.Fatal("shell expansion")
	}
	data, _ := json.Marshal(second)
	if strings.Contains(out+string(data), "sentinel-874962") || strings.Contains(out, "\x1b") {
		t.Fatal("leak")
	}
	file(t, script, "exit 1")
	if s.Execute(t.Context(), b, approve, nil).State != "blocked" {
		t.Fatal("script drift")
	}
	fresh := mustPlan(t, s, q)
	if s.Execute(t.Context(), fresh, func(_ context.Context, r Review) bool { return r.Stage != "trust" }, nil).Code != "TRUST_REQUIRED" {
		t.Fatal("trust")
	}
}
func TestTrustAndTargetDrift(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture binary")
	}
	s, dirs := setup(t, 1)
	exe, err := exec.LookPath("true")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "verify")
	file(t, bin, readText(t, exe))
	path := filepath.Join(s.Store.Home, "commands", "check.md")
	text := definition("check", "repo", bin, `["${task.id}"]`)
	file(t, path, text)
	q := Request{Project: "p", Name: "workspace/check"}
	if p, e := s.Plan(t.Context(), q); e != nil || len(p.Blockers) == 0 {
		t.Fatal("missing task", e)
	}
	for _, id := range []string{"first", "second"} {
		at := s.Now()
		task := Task{Meta: Meta{Doc: Doc{ID: id, Kind: "task", Schema: 1}, Title: id, Created: at, Updated: at}, Project: "p", Priority: "normal", Status: "todo"}
		if err := s.Store.Save(&task); err != nil {
			t.Fatal(err)
		}
	}
	q.Task = &TaskRef{Scope: "project", Owner: "p", ID: "first"}
	plan := mustPlan(t, s, q)
	if r := s.Execute(t.Context(), plan, approve, nil); r.State != "succeeded" {
		t.Fatal(r.Lines())
	}
	denyTrust := func(_ context.Context, v Review) bool { return v.Stage != "trust" }
	if r := s.Execute(t.Context(), plan, denyTrust, nil); r.State != "succeeded" {
		t.Fatal("lost session trust")
	}
	check := func() {
		t.Helper()
		if r := s.Execute(t.Context(), plan, approve, nil); r.Code != "COMMAND_DRIFT" {
			t.Fatal(r.Lines())
		}
		newPlan := mustPlan(t, s, q)
		if r := s.Execute(t.Context(), newPlan, denyTrust, nil); r.Code != "TRUST_REQUIRED" {
			t.Fatal(r.Lines())
		}
	}
	s.Store.Machine = "another"
	check()
	s.Store.Machine = "test"
	file(t, path, text+"changed\n")
	check()
	file(t, path, text)
	file(t, bin, readText(t, exe)+"changed")
	check()
	file(t, bin, readText(t, exe))
	q.Task.ID = "second"
	if plan.Request.Task.ID != "first" {
		t.Fatal("plan followed a changed selection")
	}
	plan.Request.Task.ID = "second"
	check()
	plan.Request.Task.ID = "first"
	q.Task.ID = "first"
	p := s.Store.Load().Find("p")
	p.Repos[0].Path = t.TempDir()
	if err := s.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	check()
	if git(t, dirs[0], "status", "--porcelain") != "" {
		t.Fatal("unexpected worktree mutation")
	}
}
func TestDefinitions(t *testing.T) {
	s, _ := setup(t, 0)
	exe, _ := os.Executable()
	text := definition("one", "workspace", filepath.ToSlash(exe), "[]")
	if e := s.Save("p", "", "one", "workspace", text, ""); e != nil {
		t.Fatal(e)
	}
	p := s.Store.Load().Find("p")
	entry := s.List(p)[1]
	if entry.Problem != "" {
		t.Fatal(entry)
	}
	dir := filepath.Join(s.Store.Home, "commands")
	file(t, filepath.Join(dir, "two.md"), strings.Replace(text, "id: one", "id: two", 1))
	file(t, filepath.Join(dir, "bad.md"), "---\ninvalid\n---\n")
	file(t, filepath.Join(dir, "loop.md"), "---\nschema: 1\nkind: command\nid: loop\ntitle: Loop\nscope: workspace\nexecutor: workflow\nselect: explicit\non_error: stop\nsteps: [{use: process, command: workspace/loop}]\n---\n")
	if _, e := lookup(s.List(p), "Build"); e == nil || !strings.Contains(e.Error(), "workspace/two") {
		t.Fatal(e)
	}
	for _, id := range []string{"bad", "loop"} {
		e, _ := lookup(s.List(p), "workspace/"+id)
		if e.Problem == "" {
			t.Fatal(id)
		}
	}
	for _, field := range []string{"unknown: true", "scope: repo", "timeout_seconds: 1"} {
		if s.Save("p", "", "one", "workspace", strings.Replace(text, "schema:", field+"\nschema:", 1), entry.Hash) == nil {
			t.Fatal(field)
		}
	}
	if e := s.Disable(entry); e != nil {
		t.Fatal(e)
	}
	if s.Save("p", "", "one", "workspace", text, entry.Hash) == nil || !strings.Contains(readText(t, filepath.Join(dir, "one.md")), "future: keep") {
		t.Fatal("conflict")
	}
	if s.Delete(entry) == nil || s.Delete(s.List(p)[0]) == nil {
		t.Fatal("deleted stale or built-in command")
	}
	if err := s.Store.DeleteCommandFile("runs/test/run.md", entry.Hash, func(*os.Root) ([]string, error) { return nil, nil }); err == nil {
		t.Fatal("accepted run path")
	}
}
func TestDeleteCommandHistory(t *testing.T) {
	s, _ := setup(t, 0)
	text := definition("check", "workspace", "git", "[]")
	if err := s.Save("p", "", "check", "workspace", text, ""); err != nil {
		t.Fatal(err)
	}
	e := s.List(s.Store.Load().Find("p"))[1]
	start := func(project, key string) Result {
		p := Plan{Schema: 1, Project: project, Request: Request{Project: project, Name: key}, Command: key, Title: "Build", Steps: []string{"process"}, Participants: []Participant{{ID: "workspace"}}}
		p.Fingerprint = p.seal()
		r, err := s.start(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	finish := func(r Result, state, code string) {
		if err := s.append(&r, EventRecord{Step: "finish", State: state, Code: code}); err != nil {
			t.Fatal(err)
		}
	}
	first := start("p", e.Key)
	if err := s.append(&first, EventRecord{Step: "error", State: "failed", Code: "CHILD_UNCERTAIN"}); err != nil {
		t.Fatal(err)
	}
	finish(first, "uncertain", "COMMAND_UNCERTAIN")
	if err := s.Save("p", "", "check", "project", strings.Replace(definition("check", "repo", "git", "[]"), "scope: workspace", "scope: project", 1), ""); err != nil {
		t.Fatal(err)
	}
	other := start("p", "project/p/check")
	finish(other, "failed", "COMMAND_PARTIAL")
	failed, err := s.Show(other.ID)
	if err != nil {
		t.Fatal(err)
	}
	revision := failed.Summary().FailureRevision
	if revision == "" || s.DeleteFailure("second", other.ID, revision) == nil || s.DeleteFailure("p", first.ID, "") == nil {
		t.Fatal("expected protection for unrelated or uncertain runs")
	}
	finish(failed, "failed", "COMMAND_PARTIAL")
	if s.DeleteFailure("p", other.ID, revision) == nil {
		t.Fatal("deleted a run changed since confirmation")
	}
	second := start("second", e.Key)
	if s.Delete(e) == nil || len(s.History("")) != 3 || s.MissingDefinition(e.Key) {
		t.Fatal("deleted unfinished history")
	}
	finish(second, "succeeded", "")
	if err := s.Delete(e); err != nil {
		t.Fatal(err)
	}
	if _, err := s.start(first.Plan); err == nil {
		t.Fatal("started deleted command")
	}
	for _, id := range []string{first.ID, second.ID} {
		if _, err := os.Stat(filepath.Join(s.Store.Home, "runs", id)); !os.IsNotExist(err) {
			t.Fatal(id, err)
		}
	}
	if got := s.History(""); len(got) != 1 || got[0].ID != other.ID || !s.MissingDefinition(e.Key) {
		t.Fatal(got)
	}
}

func TestVersionEdits(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		adapter, path, body string
		valid               bool
	}{
		{"version", "VERSION", "1.2.3\r\n", true},
		{"npm", "package.json", `{"version":"1.2.3","dependencies":{"x":"9.0.0"}}`, true},
		{"maven", "pom.xml", `<project xmlns="m"><parent><version>9.0.0</version></parent><version>${revision}</version><properties><revision>1.2.3</revision></properties></project>`, true},
		{"maven", "pom.xml", `<project><parent><version>9.0.0</version></parent></project>`, false},
		{"version", "VERSION", "1.2.3-SNAPSHOT", false},
		{"external", "build.gradle", "version '1.2.3'", true},
	} {
		file(t, filepath.Join(dir, tc.path), tc.body)
		p := Participant{Root: dir, Git: &Evidence{}}
		v := VersionPolicy{Adapter: tc.adapter}
		if tc.adapter == "npm" {
			v.Lockfile = "package-lock.json"
			file(t, filepath.Join(dir, v.Lockfile), `{"version":"1.2.3","lockfileVersion":3,"packages":{"":{"version":"1.2.3"},"dep":{"version":"9.0.0"}}}`)
		}
		if tc.adapter == "external" {
			v.Command = "workspace/bump"
			v.Files = []string{tc.path}
			v.Current = "1.2.3"
			v.Next = "1.2.4"
		}
		if err := versions(&p, v); (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
		for _, edit := range p.Changes {
			if string(edit.data) != strings.ReplaceAll(readText(t, filepath.Join(dir, edit.Path)), "1.2.3", "1.2.4") {
				t.Fatal(string(edit.data))
			}
		}
	}
}
func approve(context.Context, Review) bool { return true }
func TestC31Hook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hook")
	}
	s, dirs := setup(t, 1)
	dir := dirs[0]
	file(t, filepath.Join(dir, "code"), "changed")
	file(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), "#!/bin/sh\necho rejected > .git/proof\nexit 1\n")
	req := Request{Project: "p", Name: "push git", Message: "test"}
	plan, err := s.Plan(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "proof")); !os.IsNotExist(err) {
		t.Fatal("hook during plan")
	}
	r := s.Execute(t.Context(), plan, approve, nil)
	if r.State != "failed" {
		t.Fatal(r)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "proof")); err != nil {
		t.Fatal(err)
	}
}
func TestProcessLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX interpreter")
	}
	for _, scenario := range []string{"success", "cancelled", "timeout", "failed", "journal"} {
		t.Run(scenario, func(t *testing.T) {
			s, _ := setup(t, 0)
			body := "printf '\\033[2J'; printf '%09000d' 1\n"
			switch scenario {
			case "cancelled", "timeout":
				body += "exec sleep 20\n"
			case "failed":
				body += "exit 7\n"
			case "journal":
				body += "echo seen >> effects\n"
			}
			file(t, filepath.Join(s.Store.Home, "test.sh"), body)
			text := definition("test", "workspace", "sh", "[test.sh]")
			if scenario == "timeout" {
				text = strings.Replace(text, "seconds: 5", "seconds: 1", 1)
			}
			file(t, filepath.Join(s.Store.Home, "commands", "test.md"), text)
			p := mustPlan(t, s, Request{Project: "p", Name: "workspace/test"})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if scenario == "journal" {
				s.beforeJournal = func(e EventRecord) error {
					if e.State == "succeeded" {
						return errors.New("stop")
					}
					return nil
				}
			}
			var longest int
			r := s.Execute(ctx, p, approve, func(v Progress) {
				longest = max(longest, len(v.Output))
				if strings.Contains(v.Output, "\x1b") {
					t.Error("escape")
				}
				if scenario == "cancelled" && v.Started {
					cancel()
				}
			})
			if longest > 4096 || scenario != "cancelled" && longest < 50 || r.State != map[string]string{"success": "succeeded", "timeout": "uncertain", "cancelled": "cancelled", "failed": "failed", "journal": "uncertain"}[scenario] {
				t.Fatal(longest, r.Lines())
			}
			if scenario == "journal" {
				s = New(s.Store)
				s.Resume(t.Context(), r.ID, "", func(_ context.Context, v Review) bool { return v.Stage != "retry" }, nil)
				if readText(t, filepath.Join(s.Store.Home, "effects")) != "seen\n" {
					t.Fatal("replayed")
				}
			}
			l, e := lease.Acquire(s.Store.Home)
			if e != nil {
				t.Fatal(e)
			}
			l.Release()
		})
	}
}
func TestFileSelection(t *testing.T) {
	s, dirs := setup(t, 1)
	dir := dirs[0]
	q := Request{Project: "p", Name: Builtin, Message: "new"}
	file(t, filepath.Join(dir, "docs", "guide.md"), "guide")
	file(t, filepath.Join(dir, ".env"), "sensitive")
	if len(mustPlan(t, s, q).Participants) != 0 {
		t.Fatal("implicit selection")
	}
	q.Files = []string{"a:docs/guide.md"}
	p := mustPlan(t, s, q)
	if len(p.Participants) != 1 || len(p.Participants[0].Changes) != 0 {
		t.Fatal(p.Lines())
	}
	q.Files = nil
	git(t, dir, "mv", "code", "renamed")
	p = mustPlan(t, s, q)
	if !strings.Contains(strings.Join(p.Lines(), "\n"), "renamed code") {
		t.Fatal(p.Lines())
	}
	file(t, filepath.Join(dir, "renamed"), "mixed")
	if p, _ := s.Plan(t.Context(), q); len(p.Blockers) == 0 {
		t.Fatal("mixed staging")
	}
}
func TestGitPreflight(t *testing.T) {
	for _, scenario := range []string{"manual", "nested", "detached", "delete", "outgoing", "no-bump"} {
		t.Run(scenario, func(t *testing.T) {
			s, dirs := setup(t, 1)
			d := dirs[0]
			q := Request{Project: "p", Name: Builtin, Message: "new"}
			file(t, filepath.Join(d, "code"), "new")
			switch scenario {
			case "manual":
				file(t, filepath.Join(d, "VERSION"), "1.0.2\n")
			case "nested":
				git(t, d, "init", "nested")
			case "detached":
				git(t, d, "checkout", "--detach", "HEAD")
			case "delete":
				if e := os.Remove(filepath.Join(d, "code")); e != nil {
					t.Fatal(e)
				}
			case "outgoing":
				git(t, d, "commit", "-am", "new")
				q.Message = ""
			case "no-bump":
				q.SkipBump = []string{"a"}
			}
			p, e := s.Plan(t.Context(), q)
			if e != nil {
				t.Fatal(e)
			}
			switch scenario {
			case "delete", "outgoing", "no-bump":
				r := s.Execute(t.Context(), p, approve, nil)
				if r.State != "succeeded" || git(t, d, "rev-list", "--count", "HEAD") != "2" || (scenario != "delete" && readText(t, filepath.Join(d, "VERSION")) != "1.0.0\n") {
					t.Fatal(p.Lines(), r.Lines())
				}
			default:
				if len(p.Blockers) == 0 {
					t.Fatal(p.Lines())
				}
			}
		})
	}
}
func TestC34Lease(t *testing.T) {
	if path := os.Getenv("PHUB_LEASE_TEST"); path != "" {
		l, e := lease.Acquire(path)
		if e == nil {
			l.Release()
			t.Fatal("second writer")
		}
		return
	}
	_, dirs := setup(t, 1)
	l, e := lease.Acquire(dirs[0])
	if e != nil {
		t.Fatal(e)
	}
	defer l.Release()
	nested := filepath.Join(dirs[0], "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if other, err := lease.Acquire(nested); err == nil {
		other.Release()
		t.Fatal("nested writer")
	}
	other, err := lease.Acquire(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other.Release()
	alias := filepath.Join(t.TempDir(), "alias")
	if os.Symlink(dirs[0], alias) != nil {
		alias = dirs[0]
	}
	c := exec.Command(os.Args[0], "-test.run=^TestC34Lease$")
	c.Env = append(os.Environ(), "PHUB_LEASE_TEST="+alias)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
}
