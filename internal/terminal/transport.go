package terminal

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/lease"
)

const HelperFlag = "--phub-terminal-helper"
const handshake = 20 * time.Second

var ErrUncertain = errors.New("terminal outcome uncertain; verify the session before retrying")

// Only this rendezvous ticket touches disk. Its random directory name can
// appear in ps. The secrets and prompt never enter the launcher's argv.
type ticket struct {
	Port                         int
	Secret, ParentSecret, Digest string
	Expires                      time.Time
}

func randomID() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ticketBase() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(cache) {
		return "", problem("Check private user cache permissions")
	}
	return filepath.Join(cache, "projecthub", "terminal"), nil
}

func cleanup(base string) {
	entries, _ := os.ReadDir(base)
	for _, entry := range entries {
		if !entry.IsDir() || !tokenPattern.MatchString(entry.Name()) {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > 2*handshake {
			removeTicket(filepath.Join(base, entry.Name()))
		}
	}
}

func removeTicket(dir string) {
	// Never recursively delete arbitrary cache contents.
	if root, err := os.OpenRoot(dir); err == nil {
		for _, name := range []string{"ticket", "phub", "launch.command"} {
			_ = root.Remove(name)
		}
		root.Close()
		_ = os.Remove(dir)
	}
}

func launcher(r request, dir string) (*exec.Cmd, error) {
	token := filepath.Base(dir)
	args := []string{r.Helper, HelperFlag, token}
	switch r.Profile {
	case "ptyxis":
		args = append([]string{"--new-window", "--"}, args...)
	case "kgx":
		// Console opens a new window by default unless --tab is given.
		args = append([]string{"--"}, args...)
	case "gnome-terminal":
		args = append([]string{"--window", "--"}, args...)
	case "konsole", "xterm", "alacritty", "ghostty":
		args = append([]string{"-e"}, args...)
	case "xfce4-terminal":
		args = append([]string{"--window", "--execute"}, args...)
	case "kitty":
		// The first positional argument is the program.
	case "wezterm":
		args = append([]string{"start", "--always-new-process", "--"}, args...)
	case "Terminal":
		// Terminal opens an executable .command document. No string
		// substitution into the script, including the path to this binary.
		const script = `#!/bin/sh
d=${0%/*}
exec "$d/phub" --phub-terminal-helper "${d##*/}"
`
		if err := os.Symlink(r.Helper, filepath.Join(dir, "phub")); err != nil {
			return nil, err
		}
		doc := filepath.Join(dir, "launch.command")
		if err := os.WriteFile(doc, []byte(script), 0700); err != nil {
			return nil, err
		}
		args = []string{"-n", "-a", "/System/Applications/Utilities/Terminal.app", doc}
	case "native":
		cmd := exec.Command(r.Helper, args[1:]...)
		newConsole(cmd)
		return cmd, nil
	default:
		return nil, changed()
	}
	return exec.Command(r.Launcher, args...), nil
}

// Launch waits for the helper's report, never treating a launcher exit as
// OpenCode completion. Cancellation after dispatch leaves the helper in charge.
func (p Plan) Launch(ctx context.Context, started func()) error {
	r := p.request
	current, err := selectProfile(p.Profile)
	if err != nil {
		return err
	}
	if current.Profile != r.Profile || current.Launcher != r.Launcher || current.Helper != r.Helper || p.Mode != r.Mode || p.Dir != r.Dir {
		return changed()
	}
	fresh, err := seal(r)
	if err != nil || fresh.Digest != p.Digest {
		return changed()
	}
	base, err := ticketBase()
	cacheErr := problem("Check private user cache permissions")
	if err != nil || os.MkdirAll(base, 0700) != nil {
		return cacheErr
	}
	cleanup(base)
	dir := filepath.Join(base, randomID())
	if os.Mkdir(dir, 0700) != nil {
		return cacheErr
	}
	defer removeTicket(dir)
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return problem("Allow local loopback connections for the terminal helper")
	}
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	t := ticket{l.Addr().(*net.TCPAddr).Port, randomID(), randomID(), p.Digest, time.Now().Add(handshake)}
	data, _ := json.Marshal(t)
	if os.WriteFile(filepath.Join(dir, "ticket"), data, 0600) != nil {
		return cacheErr
	}
	cmd, err := launcher(r, dir)
	if err != nil {
		return cacheErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if cmd.Start() != nil {
		return fmt.Errorf("%s: %w", r.Profile, problem("Cannot start separate terminal; test the profile and check desktop access"))
	}
	go func() {
		if cmd.Wait() != nil {
			l.Close()
		}
	}()
	l.SetDeadline(t.Expires)
	conn, err := l.Accept()
	if err != nil {
		return fmt.Errorf("%s: %w", r.Profile, problem("Terminal helper did not connect; test the profile and check desktop access"))
	}
	defer conn.Close()
	l.Close()
	cancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer cancel()
	conn.SetDeadline(t.Expires)
	secret := make([]byte, len(t.Secret))
	if _, err := io.ReadFull(conn, secret); err != nil || string(secret) != t.Secret {
		return problem("Terminal helper authentication failed; test the profile")
	}
	removeTicket(dir)
	if _, err := io.WriteString(conn, t.ParentSecret); err != nil {
		return problem("Terminal helper authentication failed; test the profile")
	}
	if json.NewEncoder(conn).Encode(r) != nil {
		return ErrUncertain
	}
	return supervise(conn, started)
}

func supervise(conn net.Conn, started func()) error {
	in := json.NewDecoder(conn)
	var event string
	if in.Decode(&event) != nil {
		return ErrUncertain
	}
	switch event {
	case "busy":
		return problem("Working root busy; verify active writers before clearing a stale lease")
	case "changed":
		return changed()
	case "failed":
		return problem("Cannot start OpenCode; check the executable and working directory")
	case "started":
		conn.SetDeadline(time.Time{})
		if started != nil {
			started()
		}
	default:
		return ErrUncertain
	}
	var code int
	if in.Decode(&code) != nil {
		return ErrUncertain
	}
	if code != 0 {
		return fmt.Errorf(i18n.T("OpenCode exited with status %d"), code)
	}
	return nil
}

func claim(token string) (ticket, bool) {
	if !tokenPattern.MatchString(token) {
		return ticket{}, false
	}
	base, err := ticketBase()
	if err != nil {
		return ticket{}, false
	}
	file := filepath.Join(base, token, "ticket")
	data, err := os.ReadFile(file)
	var t ticket
	if err != nil || os.Remove(file) != nil || json.Unmarshal(data, &t) != nil || time.Until(t.Expires) <= 0 || time.Until(t.Expires) > handshake || !tokenPattern.MatchString(t.Secret) || !tokenPattern.MatchString(t.ParentSecret) {
		return ticket{}, false
	}
	return t, true
}

// Helper is the private phub entry point. The ticket pins the exact approved
// request even if a stale loopback port has been reassigned to another process.
func Helper(token string) int {
	if attachConsole() != nil || !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return 1
	}
	t, ok := claim(token)
	if !ok {
		return 1
	}
	dialer := net.Dialer{Deadline: t.Expires}
	conn, err := dialer.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", t.Port))
	if err != nil {
		return 1
	}
	defer conn.Close()
	conn.SetDeadline(t.Expires)
	if _, err := io.WriteString(conn, t.Secret); err != nil {
		return 1
	}
	secret := make([]byte, len(t.ParentSecret))
	if _, err := io.ReadFull(conn, secret); err != nil || string(secret) != t.ParentSecret {
		return 1
	}
	var r request
	if json.NewDecoder(io.LimitReader(conn, 256<<10)).Decode(&r) != nil {
		return 1
	}
	out := json.NewEncoder(conn)
	p, err := seal(r)
	if err != nil || p.Digest != t.Digest {
		out.Encode("changed")
		return 1
	}
	code := 0
	if r.Mode == "test" {
		fmt.Println(i18n.T("ProjectHub terminal test succeeded"))
		out.Encode("started")
	} else {
		held, err := lease.Acquire(r.Dir)
		if err != nil {
			out.Encode("busy")
			return 1
		}
		fresh, err := seal(r)
		if err != nil || fresh.Digest != t.Digest || time.Now().After(t.Expires) {
			held.Release()
			out.Encode("changed")
			return 1
		}
		cmd := exec.Command(r.Executable, r.Args...)
		cmd.Dir = r.Dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if cmd.Start() != nil {
			held.Release()
			out.Encode("failed")
			return 1
		}
		conn.SetDeadline(time.Time{})
		out.Encode("started")
		// Even a disconnected parent must not release this lease early.
		err = cmd.Wait()
		if err != nil && cmd.ProcessState == nil {
			return 1
		}
		code = cmd.ProcessState.ExitCode()
		held.Release()
	}
	out.Encode(code)
	conn.Close()
	if r.Mode != "interactive" {
		fmt.Println(i18n.T("Press Enter to close"))
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	return code
}
