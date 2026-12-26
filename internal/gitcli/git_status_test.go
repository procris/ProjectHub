package gitcli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	. "github.com/procris/ProjectHub/internal/domain"
)

func TestGitStatusPaths(t *testing.T) {
	var s Scan
	status(strings.Join([]string{
		"1 M. N... 100644 100644 100644 a b staged",
		"1 .M N... 100644 100644 100644 a a unstaged",
		"1 MM N... 100644 100644 100644 a b partial",
		"2 R. N... 100644 100644 100644 a a R100 new", "? old",
		"? untracked\nfile", "! ignored", "u UU N... 100644 100644 100644 100644 a b c conflict", "",
	}, "\x00"), &s)
	if s.Dirty != 6 || s.Staged != 4 || s.Unstaged != 3 || s.Untracked != 1 || s.Conflicts != 1 {
		t.Fatalf("unexpected status: %+v", s)
	}
	if !slices.Equal(s.UnstagedPaths, []string{"unstaged", "partial", "conflict"}) {
		t.Fatal(s.UnstagedPaths)
	}
	status("2 RM N... 100644 100644 100644 a b R100 новый файл\x00old\x001 .D N... 100644 100644 000000 a b  deleted file\x00", &s)
	if !slices.Equal(s.UnstagedPaths[3:], []string{"новый файл", " deleted file"}) {
		t.Fatal(s.UnstagedPaths)
	}
}

func TestHiddenWorktreeWarning(t *testing.T) {
	scan := func(path string) Reason {
		r := Repo{ID: "repo"}
		status("? "+path+"\x00", &r.Scan)
		p := Project{Repos: []Repo{r}}
		p.Explain()
		if len(p.Reasons) != 1 || p.Reasons[0].Code != "WORKTREE_DIRTY" {
			t.Fatal(p.Reasons)
		}
		return p.Reasons[0]
	}
	w := WarningPreferences{Hidden: []string{scan("файл A").WarningKey()}}
	visible, hidden := w.Split([]Reason{scan("файл A"), scan("файл B")})
	if len(visible) != 1 || len(hidden) != 1 || visible[0].WarningKey() != scan("файл B").WarningKey() {
		t.Fatal(visible, hidden)
	}
}

func TestGitStatusIndependent(t *testing.T) {
	dir := t.TempDir()
	const fake = `#!/bin/sh
for arg do
 case "$arg" in
 --show-toplevel) pwd; exit 0;;
 config) exit 1;;
 status)
   if [ "$MODE" = failed ]; then echo "status failed" >&2; exit 2; fi
   if [ "$MODE" = empty ]; then oid='(initial)'; else oid="$OID"; fi
   printf '# branch.oid %s\000# branch.head topic\000' "$oid"; exit 0;;
 rev-list) exit 0;;
 --verify) [ "$MODE" = missing ] && exit 128; echo "$OID"; exit 0;;
 log) printf '%s\000123\000subject\000abcdef0\000' "$OID"; exit 0;;
 cat-file) exit 128;;
 esac
done
exit 2
`
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	oid := "abcdef0" + strings.Repeat("1", 33)
	t.Setenv("PATH", dir)
	t.Setenv("OID", oid)
	for _, mode := range []string{"off", "failed", "empty", "missing", "unknown", "broken"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MODE", mode)
			r := Repo{Dir: dir, Ref: "refs/heads/main", Release: Policy{Enabled: mode != "off"}}
			var last Event
			if mode == "broken" {
				last.SHA = strings.Repeat("b", 40)
			}
			s := Inspect(context.Background(), r, last, false)
			if s.StatusOK != (mode != "failed") || s.Empty != (mode == "empty") {
				t.Fatalf("status: %+v", s)
			}
			if mode == "failed" {
				if !strings.Contains(s.Problem, "status failed") {
					t.Fatal(s.Problem)
				}
				return
			}
			if mode == "empty" {
				return
			}
			if len(s.Log) != 1 || s.Log[0].SHA != oid || s.Branch != "topic" || (s.Tip == "") != (mode == "missing") {
				t.Fatalf("history: %+v", s)
			}
			if (s.Problem != "") != (mode == "broken" || mode == "missing") || (s.State == "disabled") != (mode == "off") || mode == "unknown" && s.State != "unknown" {
				t.Fatalf("release: %+v", s)
			}
		})
	}
}
