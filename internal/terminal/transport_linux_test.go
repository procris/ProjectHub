package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/procris/ProjectHub/internal/lease"
	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == HelperFlag {
		os.Exit(Helper(os.Args[2]))
	}
	os.Exit(m.Run())
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DISPLAY", ":fake")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	must(t, os.WriteFile(filepath.Join(dir, "ptyxis"), []byte(`#!/bin/sh
printf '%s\n' "$@" > "$XDG_CACHE_HOME/launcher"
shift 2
"$@" < "$PTY" > "$PTY" 2>&1 &
exit 0
`), 0700))
	bin := filepath.Join(dir, "fake opencode")
	must(t, os.WriteFile(bin, []byte(`#!/bin/sh
case "$*" in
  'session list --format json --max-count 10000') printf '%s' "$SESSIONS"; exit 0;;
  --help) echo '  --prompt, -p string     Prompt to use'; exit 0;;
  'run --help') echo 'opencode run [message..]'; exit 0;;
esac
printf '%s\0' "$PWD" "$@" > "$XDG_CACHE_HOME/result"
read -r finish
exit "${FAKE_EXIT:-0}"
`), 0700))
	return bin, dir
}

func pty(t *testing.T) *os.File {
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	must(t, err)
	t.Cleanup(func() { f.Close() })
	must(t, unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCSPTLCK, 0))
	n, err := unix.IoctlGetInt(int(f.Fd()), unix.TIOCGPTN)
	must(t, err)
	t.Setenv("PTY", fmt.Sprintf("/dev/pts/%d", n))
	return f
}

func TestDetached(t *testing.T) {
	for _, mode := range []string{"interactive", "run"} {
		t.Run(mode, func(t *testing.T) {
			bin, dir := fixture(t)
			master := pty(t)
			const prompt = "- $HOME ' \" ; $(foo)\nпример 🌍"
			p, err := Prepare("", mode, bin, dir, prompt, false)
			must(t, err)
			if mode == "run" {
				t.Setenv("FAKE_EXIT", "7")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			done := make(chan error, 1)
			start := make(chan struct{})
			go func() { done <- p.Launch(ctx, func() { close(start) }) }()
			select {
			case err := <-done:
				t.Fatalf("no start: %v", err)
			case <-start:
			}
			if l, e := lease.Acquire(dir); e == nil {
				l.Release()
				t.Fatal("missing lease")
			}
			args, err := os.ReadFile(filepath.Join(dir, "launcher"))
			must(t, err)
			fields := strings.Split(strings.TrimSpace(string(args)), "\n")
			if len(fields) != 5 || fields[3] != HelperFlag || !tokenPattern.MatchString(fields[4]) {
				t.Fatal("launcher payload")
			}
			if _, ok := claim(fields[4]); ok {
				t.Fatal("replayed ticket")
			}
			base, err := ticketBase()
			must(t, err)
			files, err := os.ReadDir(base)
			must(t, err)
			if len(files) != 0 {
				t.Fatal("ticket retained")
			}
			_, err = master.WriteString("\n\n")
			must(t, err)
			err = <-done
			want := dir + "\x00--prompt=" + prompt + "\x00"
			if mode == "run" {
				want = dir + "\x00run\x00--\x00" + prompt + "\x00"
				if err == nil || !strings.Contains(err.Error(), "7") {
					t.Fatalf("exit: %v", err)
				}
			} else {
				must(t, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "result"))
			must(t, err)
			if string(got) != want {
				t.Fatalf("argv: %q", got)
			}
			l, err := lease.Acquire(dir)
			must(t, err)
			l.Release()
		})
	}
}

func TestRepositorySession(t *testing.T) {
	bin, dir := fixture(t)
	other := t.TempDir()
	t.Setenv("SESSIONS", fmt.Sprintf(`[
		{"id":"ses_other","directory":%q,"updated":999},
		{"id":"ses_old","directory":%q,"updated":1},
		{"id":"ses_recent","directory":%q,"updated":3},
		{"id":"ses_middle","directory":%q,"updated":2}
	]`, other, dir, dir, dir))
	for mode, want := range map[string][]string{
		"interactive": {"--session", "ses_recent", "--prompt=-test"},
		"run":         {"run", "--session", "ses_recent", "--", "-test"},
	} {
		p, err := Prepare("", mode, bin, dir, "-test", true)
		must(t, err)
		if !slices.Equal(p.request.Args, want) {
			t.Fatal(p.request.Args)
		}
	}
	for _, list := range []string{"[]", fmt.Sprintf(`[{"directory":%q,"id":"ses_elsewhere"}]`, other)} {
		t.Setenv("SESSIONS", list)
		args, err := SessionArgs(t.Context(), bin, dir)
		must(t, err)
		if len(args) != 0 {
			t.Fatal(args)
		}
	}
	t.Setenv("SESSIONS", "invalid private data")
	if _, err := SessionArgs(t.Context(), bin, dir); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}

func TestPrepare(t *testing.T) {
	bin, dir := fixture(t)
	check := func(prompt string) error { _, err := Prepare("", "interactive", bin, dir, prompt, false); return err }
	for _, s := range []string{"", " ", "a\x00b", "\xff", strings.Repeat("a", 12001)} {
		if check(s) == nil {
			t.Fatal("invalid prompt accepted")
		}
	}
	p, err := Prepare("", "interactive", bin, dir, "sample", false)
	must(t, err)
	if !slices.Equal(p.request.Args, []string{"--prompt", "sample"}) {
		t.Fatal("wrong args")
	}
	p.Profile = "kgx"
	if p.Launch(t.Context(), nil) == nil {
		t.Fatal("changed profile")
	}
	p.Profile = "ptyxis"
	must(t, os.WriteFile(bin, []byte("#!/bin/sh\necho '  --prompt-other'\n"), 0700))
	if p.Launch(t.Context(), nil) == nil || check("x") == nil {
		t.Fatal("unsupported option or replacement")
	}
	must(t, os.Remove(bin))
	if check("x") == nil {
		t.Fatal("missing executable")
	}
	must(t, os.Remove(filepath.Join(dir, "ptyxis")))
	if _, err := selectProfile(""); err == nil {
		t.Fatal("missing terminal")
	}
	t.Setenv("DISPLAY", "")
	if _, err := selectProfile(""); err == nil || !strings.Contains(err.Error(), "DISPLAY") {
		t.Fatal("headless")
	}
}

func TestLinuxProfileDetection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":fake")
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	if _, err := ResolveProfile(""); err == nil || !strings.Contains(err.Error(), "konsole") || !strings.Contains(err.Error(), "PATH") {
		t.Fatal(err)
	}
	for _, name := range []string{"xterm", "konsole"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("not executed"), 0700))
		if got, err := ResolveProfile(""); err != nil || got != name {
			t.Fatal(got, err)
		}
	}
	if _, err := ResolveProfile("kitty"); err == nil || !strings.Contains(err.Error(), "kitty") {
		t.Fatal(err)
	}
	t.Setenv("DISPLAY", "")
	if _, err := ResolveProfile("xterm"); err == nil || !strings.Contains(err.Error(), "DISPLAY") {
		t.Fatal(err)
	}
	if got, err := ResolveProfile(""); err != nil || got != "konsole" {
		t.Fatal(got, err)
	}
}

func TestAdapters(t *testing.T) {
	for profile, prefix := range map[string][]string{
		"ptyxis": {"--new-window", "--"}, "kgx": {"--"}, "gnome-terminal": {"--window", "--"},
		"konsole": {"-e"}, "xterm": {"-e"}, "alacritty": {"-e"}, "ghostty": {"-e"},
		"kitty": nil, "xfce4-terminal": {"--window", "--execute"}, "wezterm": {"start", "--always-new-process", "--"},
		"native": nil, "Terminal": {"-n", "-a", "/System/Applications/Utilities/Terminal.app"},
	} {
		dir := t.TempDir()
		r := request{Profile: profile, Helper: "/a path/$x", Launcher: "/launcher"}
		cmd, err := launcher(r, dir)
		must(t, err)
		want := append([]string{r.Launcher}, prefix...)
		switch profile {
		case "Terminal":
			want = append(want, filepath.Join(dir, "launch.command"))
		case "native":
			want = []string{r.Helper, HelperFlag, filepath.Base(dir)}
		default:
			want = append(want, r.Helper, HelperFlag, filepath.Base(dir))
		}
		if !slices.Equal(want, cmd.Args) {
			t.Fatal(cmd.Args)
		}
	}
}

func TestCrashAndCleanup(t *testing.T) {
	fixture(t)
	base, err := ticketBase()
	must(t, err)
	dir := filepath.Join(base, randomID())
	must(t, os.MkdirAll(dir, 0700))
	token := filepath.Base(dir)
	for _, valid := range []bool{false, true} {
		exp := time.Now().Add(-time.Minute)
		if valid {
			exp = time.Now().Add(10 * time.Second)
		}
		data, err := json.Marshal(ticket{Secret: randomID(), ParentSecret: randomID(), Expires: exp})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, "ticket"), data, 0600))
		if _, ok := claim(token); ok != valid {
			t.Fatal("expiry")
		}
		if _, ok := claim(token); ok {
			t.Fatal("duplicate claim")
		}
	}
	must(t, os.WriteFile(filepath.Join(dir, "ticket"), nil, 0600))
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(dir, old, old))
	cleanup(base)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("expired ticket retained")
	}
	a, b := net.Pipe()
	defer a.Close()
	go func() { json.NewEncoder(b).Encode("started"); b.Close() }()
	if !errors.Is(supervise(a, nil), ErrUncertain) {
		t.Fatal("lost exit status")
	}
}

func TestProfileAndBusy(t *testing.T) {
	bin, dir := fixture(t)
	master := pty(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	must(t, Test(ctx, "ptyxis"))
	_, err := master.WriteString("\n")
	must(t, err)
	if _, err := os.Stat(filepath.Join(dir, "result")); !os.IsNotExist(err) {
		t.Fatal("profile test ran OpenCode")
	}
	p, err := Prepare("", "run", bin, dir, "example", false)
	must(t, err)
	l, err := lease.Acquire(dir)
	must(t, err)
	defer l.Release()
	if err := p.Launch(ctx, nil); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("expected busy: %v", err)
	}
}
