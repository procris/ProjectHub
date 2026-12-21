// Package terminal launches a supervised OpenCode process in a separate window.
package terminal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/procris/ProjectHub/internal/i18n"
)

type Plan struct {
	Profile, Mode, Dir, Digest string
	request                    request
}

// Keep the private argument vector out of diagnostic formatting.
func (p Plan) String() string   { return p.Profile + " " + p.Mode + " " + p.Digest }
func (p Plan) GoString() string { return p.String() }

type request struct {
	Profile, Mode, Dir, Executable, Launcher, Helper string
	Args                                             []string
}

func problem(key string) error { return errors.New(i18n.T(key)) }

func Profiles() []string {
	switch runtime.GOOS {
	case "linux":
		return []string{"ptyxis", "kgx", "gnome-terminal", "konsole", "xfce4-terminal", "kitty", "alacritty", "wezterm", "ghostty", "xterm"}
	case "darwin":
		return []string{"Terminal"}
	case "windows":
		return []string{"native"}
	}
	return nil
}

// ResolveProfile checks the same prerequisites as launch without starting a process.
func ResolveProfile(profile string) (string, error) {
	r, err := selectProfile(profile)
	return r.Profile, err
}

func selectProfile(profile string) (request, error) {
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return request{}, problem("Separate terminal requires a graphical desktop; check DISPLAY or WAYLAND_DISPLAY")
	}
	self, err := os.Executable()
	if err != nil || !filepath.IsAbs(self) {
		return request{}, problem("Cannot locate ProjectHub helper; reinstall ProjectHub")
	}
	for _, name := range Profiles() {
		if profile != "" && name != profile {
			continue
		}
		bin := name
		switch name {
		case "Terminal":
			bin = "/usr/bin/open"
		case "native":
			bin = self
		}
		if path, err := exec.LookPath(bin); err == nil && filepath.IsAbs(path) {
			if name == "xterm" && os.Getenv("DISPLAY") == "" {
				return request{}, problem("xterm requires DISPLAY. Enable XWayland or choose a Wayland terminal")
			}
			return request{Profile: name, Launcher: path, Helper: self}, nil
		}
		if profile != "" {
			return request{}, fmt.Errorf(i18n.T("Cannot find executable %s. Check PATH and permissions or select Automatic"), bin)
		}
	}
	if profile != "" {
		return request{}, problem("Unsupported terminal profile. Select Automatic or another profile")
	}
	return request{}, fmt.Errorf(i18n.T("No supported terminal found. Check PATH and permissions. Tried: %s"), strings.Join(Profiles(), ", "))
}

var promptFlag = regexp.MustCompile(`(?m)^[ \t]*(?:-[a-zA-Z],[ \t]*)?--prompt(?:[ \t=,]|$)`)
var runUsage = regexp.MustCompile(`(?m)^[ \t]*(?:[Uu]sage:[ \t]*)?opencode(?:\.exe)?[ \t]+run(?:[ \t]|$)`)

func capability(bin, mode string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	args := []string{"--help"}
	if mode == "run" {
		args = []string{"run", "--help"}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = filepath.Dir(bin)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if mode == "interactive" {
		if err != nil || !promptFlag.Match(out) {
			return problem("Cannot verify interactive --prompt support; update OpenCode or explicitly choose Run")
		}
	} else if err != nil || !runUsage.Match(out) {
		return problem("Cannot verify opencode run support; check opencode run --help or update OpenCode")
	}
	return nil
}

// Prepare expects an already trusted absolute OpenCode executable.
func Prepare(profile, mode, executable, dir, prompt string, resume bool) (Plan, error) {
	if mode != "run" && mode != "interactive" {
		return Plan{}, problem("Choose interactive or run mode")
	}
	if strings.TrimSpace(prompt) == "" || !utf8.ValidString(prompt) || strings.ContainsRune(prompt, 0) {
		return Plan{}, problem("Enter a nonblank UTF-8 prompt without NUL")
	}
	// Reserve room for quoting (including doubled backslashes) and the
	// executable in CreateProcess's 32767 UTF-16 code unit command line.
	if len(prompt) > 12000 || len(executable) > 4000 {
		return Plan{}, problem("Shorten the prompt to 12000 UTF-8 bytes and the executable path to 4000 bytes")
	}
	r, err := selectProfile(profile)
	if err != nil {
		return Plan{}, err
	}
	r.Mode, r.Dir, r.Executable = mode, dir, executable
	r.Args = []string{"--prompt", prompt}
	if mode == "run" {
		r.Args = []string{"run", prompt}
	}
	if strings.HasPrefix(prompt, "-") {
		if mode == "run" {
			r.Args = []string{"run", "--", prompt}
		} else {
			r.Args = []string{"--prompt=" + prompt}
		}
	}
	if resume {
		args, err := SessionArgs(context.Background(), executable, dir)
		if err != nil {
			return Plan{}, err
		}
		at := 0
		if mode == "run" {
			at = 1
		}
		r.Args = slices.Insert(r.Args, at, args...)
	}
	p, err := seal(r)
	if err != nil {
		return Plan{}, err
	}
	if err = capability(executable, mode); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func seal(r request) (Plan, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	_ = enc.Encode(r)
	paths := []string{r.Helper, r.Launcher}
	if r.Mode != "test" {
		paths = append(paths, r.Executable, r.Dir)
	}
	for i, path := range paths {
		isDir := r.Mode != "test" && i == len(paths)-1
		if !filepath.IsAbs(path) || !utf8.ValidString(path) {
			return Plan{}, problem("Use absolute UTF-8 paths for the terminal, OpenCode and working directory")
		}
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			return Plan{}, changed()
		}
		info, err := os.Stat(canonical)
		if err != nil || info.IsDir() != isDir || (!isDir && !info.Mode().IsRegular()) {
			return Plan{}, changed()
		}
		f, err := os.Open(canonical)
		if err != nil {
			return Plan{}, changed()
		}
		defer f.Close()
		opened, err := f.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return Plan{}, changed()
		}
		id, err := fileID(f, info)
		if err != nil {
			return Plan{}, changed()
		}
		_ = enc.Encode([]string{canonical, id})
		if !isDir {
			if _, err := exec.LookPath(path); err != nil {
				return Plan{}, problem("Check executable permissions for OpenCode and the terminal")
			}
			sum := sha256.New()
			if _, err := io.Copy(sum, f); err != nil {
				return Plan{}, changed()
			}
			_ = enc.Encode(sum.Sum(nil))
		}
	}
	return Plan{r.Profile, r.Mode, r.Dir, fmt.Sprintf("%x", h.Sum(nil)), r}, nil
}

func changed() error { return problem("Repository or executable changed; refresh and try again") }

// Test uses the same authenticated handshake without probing or running OpenCode.
func Test(ctx context.Context, profile string) error {
	r, err := selectProfile(profile)
	if err != nil {
		return err
	}
	r.Mode = "test"
	p, err := seal(r)
	if err != nil {
		return err
	}
	return p.Launch(ctx, nil)
}
