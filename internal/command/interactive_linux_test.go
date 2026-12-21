package command

import (
	"fmt"
	"github.com/procris/ProjectHub/internal/terminal"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == terminal.HelperFlag {
		os.Exit(terminal.Helper(os.Args[2]))
	}
	os.Exit(m.Run())
}
func TestH24H27H29PromptJournal(t *testing.T) {
	s, dirs := setup(t, 1)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("DISPLAY", ":fake")
	t.Setenv("XDG_CACHE_HOME", bin)
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(f.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PTY", fmt.Sprintf("/dev/pts/%d", n))
	file(t, filepath.Join(bin, "ptyxis"), "#!/bin/sh\nshift 2\n\"$@\" < \"$PTY\" > \"$PTY\" 2>&1 &\n")
	exe := filepath.Join(bin, "opencode")
	fake := `#!/bin/sh
if [ "$1" = --help ]; then echo ' --prompt  startup'; exit 0; fi
if [ "$1" = session ]; then printf '[{"id":"ses_latest","directory":"%s","updated":123}]' "$PWD"; exit 0; fi
printf '%s\n' "$PWD" "$#" "$@" >> "$XDG_CACHE_HOME/seen"
`
	file(t, exe, fake)
	raw := "---\nschema: 1\nkind: command\nid: audit\ntitle: Audit\nscope: workspace\nexecutor: prompt\ncwd: repo\nterminal: separate\n---\nPRIVATE ${project.id}\n$(no) ${repo.id}"
	if err = s.Save("p", "", "audit", "workspace", raw, ""); err != nil {
		t.Fatal(err)
	}
	q := Request{Project: "p", Name: "workspace/audit", Repos: []string{"a"}}
	x, err := s.InteractivePlan(q, "interactive", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmInteractive(t.Context(), x); err == nil {
		t.Fatal("no help approval")
	}
	x, err = s.InteractivePlan(q, "interactive", x.Pin)
	if err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if _, err := s.ConfirmInteractive(t.Context(), x); err == nil || len(s.History("p")) != 0 {
			t.Fatal("drift accepted")
		}
	}
	file(t, exe, fake+"\n")
	reject()
	file(t, exe, fake)
	if err = s.SetProfile("unknown"); err != nil {
		t.Fatal(err)
	}
	reject()
	if err = s.SetProfile(""); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(s.Store.Home, "commands", "audit.md")
	file(t, source, raw+" changed")
	reject()
	file(t, source, raw)
	if err = os.Rename(dirs[0], dirs[0]+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dirs[0], 0700); err != nil {
		t.Fatal(err)
	}
	reject()
	if err = os.Remove(dirs[0]); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(dirs[0]+"-old", dirs[0]); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.ConfirmInteractive(t.Context(), x); err != nil {
			t.Fatal(err)
		}
	}
	got := readText(t, filepath.Join(bin, "seen"))
	if got != dirs[0]+"\n4\n--session\nses_latest\n--prompt\nPRIVATE p\n$(no) a\n" {
		t.Fatal(got)
	}
	r, err := s.Show(x.ID)
	if err != nil || r.State != "succeeded" || len(r.Events) != 5 || strings.Contains(fmt.Sprint(r), "PRIVATE") {
		t.Fatal(r, err)
	}
}
