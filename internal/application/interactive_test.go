//go:build !windows

package application

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestInteractiveRepositorySession(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	log := filepath.Join(t.TempDir(), "launch")
	t.Setenv("LAUNCH_LOG", log)
	write := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("opencode", `if [ "$1" = session ]; then echo '[]'; exit 0; fi
printf '%s\n%s\n%s\n' "$PWD" "$0" "$#" >> "$LAUNCH_LOG"
exit "${FAKE_EXIT:-0}"`)
	write("git", `case "$*" in
*" status "*) printf '# branch.oid 1111111111111111111111111111111111111111\000# branch.head main\000' ;;
*--show-toplevel*) pwd ;;
*--git-common-dir*) echo "$PWD/.git" ;;
*symbolic-ref*|*--show-current*) echo main ;;
*rev-parse*|*rev-list*|*show-ref*) echo 1111111111111111111111111111111111111111 ;;
esac`)
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Init(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "space ; $HOME")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	p := &Project{Stage: "active", Repos: []Repo{{ID: "repo", Title: "Example", Ref: "refs/heads/main", Path: dir}}}
	p.Doc = markdown.Fresh("project")
	p.Title = "Example"
	p.Created = time.Unix(1, 0).UTC()
	p.Updated = p.Created
	if err = a.Save(p); err != nil {
		t.Fatal(err)
	}
	p = a.Scan(t.Context(), "").Find(p.ID)
	r := p.Repos[0]
	if r.Head == "" {
		t.Fatal(r.Problem)
	}
	path := filepath.Join(bin, "opencode")
	if _, _, err = a.BeginInteractive(t.Context(), p, r, path+"-changed"); err == nil {
		t.Fatal("accepted changed executable")
	}
	stale := r
	stale.Path = a.Home
	if _, _, err = a.BeginInteractive(t.Context(), p, stale, path); err == nil {
		t.Fatal("accepted changed root")
	}
	for _, code := range []string{"0", "7", "130"} {
		if code == "7" {
			other := Repo{ID: "other", Title: "Other", Ref: r.Ref, Path: t.TempDir()}
			p.Repos = []Repo{other, r}
			if err := a.Save(p); err != nil {
				t.Fatal(err)
			}
			p = a.Scan(t.Context(), "").Find(p.ID)
			r = *p.Repo("repo")
		}
		t.Setenv("FAKE_EXIT", code)
		cmd, held, err := a.BeginInteractive(t.Context(), p, r, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(held.Release)
		if _, _, err := a.BeginInteractive(t.Context(), p, r, path); err == nil {
			t.Fatal("second writer admitted")
		}
		if cmd.Stdin != nil || len(cmd.Args) != 1 {
			t.Fatal("unexpected session input", cmd.Args)
		}
		err = cmd.Run()
		held.Release()
		var exit *exec.ExitError
		if code == "0" && err != nil || code != "0" && (!errors.As(err, &exit) || strconv.Itoa(exit.ExitCode()) != code) {
			t.Fatalf("exit %s: %v", code, err)
		}
	}
	if l, err := lease.Acquire(dir); err != nil {
		t.Fatal(err)
	} else {
		l.Release()
	}
	restarted, err := New(a.Home)
	if err != nil {
		t.Fatal(err)
	}
	after := restarted.Scan(t.Context(), "").Find(p.ID)
	if len(after.Tasks) != 0 || len(after.Runs) != 0 || after.Hash != p.Hash {
		t.Fatal("session changed project records")
	}
	got, err := os.ReadFile(log)
	if err != nil || string(got) != strings.Repeat(dir+"\n"+path+"\n0\n", 3) {
		t.Fatalf("cwd, executable, argc: %q, %v", got, err)
	}
	write("opencode", `printf '[{"directory":"%s","id":"ses_current","updated":1}]' "$PWD"`)
	cmd, held, err := a.BeginInteractive(t.Context(), p, r, path)
	if err != nil {
		t.Fatal(err)
	}
	held.Release()
	if strings.Join(cmd.Args[1:], " ") != "--session ses_current" {
		t.Fatal(cmd.Args)
	}
	for _, mode := range []string{"interactive", "run"} {
		cmd, err := (OpenCode{Resume: true}).Command(t.Context(), dir, mode, "sample")
		if err != nil || !strings.HasSuffix(strings.Join(cmd.Args, " "), " --session ses_current") {
			t.Fatal(mode, cmd, err)
		}
	}
	if err := os.Remove(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	p = a.Scan(t.Context(), "").Find(p.ID)
	r = *p.Repo("repo")
	if !r.NoGit || r.Unversioned || r.Ref != "refs/heads/main" || r.Problem != "" || len(p.Reasons) != 0 {
		t.Fatal(r, p.Reasons)
	}
	cmd, held, err = a.BeginInteractive(t.Context(), p, r, path)
	if err != nil {
		t.Fatal(err)
	}
	held.Release()
	if cmd.Dir != dir || strings.Join(cmd.Args[1:], " ") != "--session ses_current" {
		t.Fatal(cmd.Dir, cmd.Args)
	}
	if err = os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.BeginInteractive(t.Context(), p, r, path); err == nil {
		t.Fatal("accepted a changed working tree without a refresh")
	}
	if fresh := a.Scan(t.Context(), "").Find(p.ID).Repo("repo"); fresh.WithoutGit() || fresh.Head == "" {
		t.Fatal(fresh)
	}
}
