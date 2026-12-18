package command

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"github.com/procris/ProjectHub/internal/platform"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

type Invocation struct {
	Stage                       string
	Key, Exe, Script, Dir, Hash string
	Allow                       []string
	Display                     []string `json:"-"`
	ExeHash, ScriptHash         string   `json:"-"`
	worktree, common            string
	args                        []string
	env                         []string
	timeout                     int
}

var sensitive = regexp.MustCompile(`(?i)(password|passwd|secret|credential|token|api[_-]?key|authorization|bearer|private.key|://[^/ ]+@)`)

func redact(s string) string {
	if sensitive.MatchString(s) {
		return "[redacted]"
	}
	return Safe(s)
}
func fileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("INVALID_FILE")
	}
	h := sha256.New()
	_, err = io.Copy(h, file)
	return fmt.Sprintf("%x", h.Sum(nil)), err
}
func binary(name, root string) (string, error) {
	bad := errors.New("PROGRAM_UNAVAILABLE")
	explicit := filepath.IsAbs(name)
	if !explicit && filepath.Base(name) != name {
		return "", bad
	}
	path, e := exec.LookPath(name)
	if e != nil || !filepath.IsAbs(path) {
		return "", bad
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil || !explicit && inside(root, path) || Safe(path) != path {
		return "", bad
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".cmd" || ext == ".bat" || ext == ".ps1" || ext == ".sh" {
		return "", bad
	}
	return path, nil
}
func programName(path string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
}

func interpreter(name string) bool {
	return slices.Contains([]string{"sh", "bash", "dash", "zsh", "ksh", "fish", "node", "nodejs", "ruby", "perl", "pwsh", "powershell", "php", "lua"}, name) || strings.HasPrefix(name, "python")
}

func literalScript(arg string) bool {
	return filepath.IsLocal(arg) && !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+") && !strings.Contains(arg, "${") &&
		!slices.Contains(strings.Split(filepath.ToSlash(arg), "/"), "..")
}

func customDir(d Definition, repo string, roots map[string]string) (string, error) {
	base, rel := repo, d.CwdPath
	if d.mapped() {
		key, sub, _ := strings.Cut(strings.TrimPrefix(rel, "root://"), "/")
		base, rel = roots[key], sub
	}
	bad := errors.New("INVALID_CWD")
	if !d.validCwd() || !filepath.IsAbs(base) || filepath.Clean(base) != base {
		return "", bad
	}
	path := filepath.Join(base, rel)
	input := path
	if d.mapped() {
		input = d.CwdPath
	}
	dir, err := platform.Resolve(input, roots)
	if err != nil || dir != path || !directory(dir) || Safe(dir) != dir {
		return "", bad
	}
	return dir, nil
}

// A subdirectory has no .git marker for lease.Acquire to inspect. Pin the
// enclosing worktree and common directory so a linked checkout also conflicts.
func (v *Invocation) bindGit(ctx context.Context) error {
	for dir := v.Dir; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			common, err := gitcli.Evidence(ctx, dir, "common")
			if err != nil || !filepath.IsAbs(common) {
				return errors.New("INVALID_GIT_ROOT")
			}
			v.worktree = dir
			v.common, err = filepath.EvalSymlinks(common)
			if err != nil || !directory(v.common) {
				return errors.New("INVALID_GIT_ROOT")
			}
			return nil
		} else if !os.IsNotExist(err) {
			return errors.New("INVALID_GIT_ROOT")
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func resolve(ctx context.Context, e Entry, p *Project, t Participant, q Request, home string, roots map[string]string) (Invocation, error) {
	d := e.Def
	v := Invocation{Key: e.Key, Dir: t.Root, Allow: d.Env, timeout: d.Timeout, env: []string{}}
	if d.Cwd == "workspace" {
		v.Dir, _ = filepath.EvalSymlinks(home)
	} else if d.Cwd == "custom" {
		dir, err := customDir(d, t.Root, roots)
		if err != nil {
			return v, err
		}
		v.Dir = dir
		if err := v.bindGit(ctx); err != nil {
			return v, err
		}
	}
	path, err := binary(d.Program.Program, t.Root)
	if err != nil {
		return v, err
	}
	v.Exe = path
	if d.Cwd == "custom" && !filepath.IsAbs(d.Program.Program) && (inside(v.Dir, path) || v.worktree != "" && inside(v.worktree, path)) {
		return v, errors.New("PROGRAM_UNAVAILABLE")
	}
	hash, err := fileHash(path)
	if err != nil {
		return v, errors.New("INVALID_EXECUTABLE")
	}
	input := map[string]string{"project.id": p.ID, "project.title": p.Title, "version.current": t.Current, "version.next": t.Next}
	if b := q.Release; b != nil {
		input["release.campaign_id"] = b.Campaign
		input["release.item_id"] = b.Item
		input["release.attempt_id"] = b.Attempt
		input["release.component_id"] = b.Component
		input["release.target"] = b.Target
		input["release.criterion"] = b.Criterion
		input["release.expected_sha"] = b.SHA
	}
	if d.Cwd == "repo" || d.Cwd == "custom" && (!d.mapped() || e.Repo != "" || len(q.Repos) != 0 || q.Name != e.Key) {
		input["repo.id"] = t.ID
		input["repo.path"] = t.Root
	}
	if q.Task != nil {
		input["task.id"] = q.Task.ID
	}
	for _, arg := range d.Args {
		missing := false
		a := variable.ReplaceAllStringFunc(arg, func(k string) string {
			val := input[k[2:len(k)-1]]
			if val == "" {
				missing = true
			}
			return val
		})
		if missing || Safe(a) != a {
			return v, errors.New("MISSING_CONTEXT")
		}
		v.args = append(v.args, a)
	}
	name := programName(path)
	if programName(d.Program.Program) == "bash" && name != "bash" {
		return v, errors.New("BASH_UNAVAILABLE")
	}
	if name == "cmd" || name == "env" || name == "busybox" {
		return v, errors.New("UNSAFE_INTERPRETER")
	}
	scriptHash := ""
	if interpreter(name) {
		if len(v.args) == 0 || !literalScript(d.Args[0]) {
			return v, errors.New("EXPLICIT_SCRIPT_REQUIRED")
		}
		v.Script, err = filepath.EvalSymlinks(filepath.Join(v.Dir, v.args[0]))
		if err != nil || !inside(v.Dir, v.Script) || d.Cwd == "custom" && v.Script != filepath.Join(v.Dir, v.args[0]) {
			return v, errors.New("INVALID_SCRIPT")
		}
		if info, err := os.Stat(v.Script); err != nil || !info.Mode().IsRegular() {
			return v, errors.New("INVALID_SCRIPT")
		}
		scriptHash, err = fileHash(v.Script)
		if err != nil {
			return v, errors.New("INVALID_SCRIPT")
		}
	} else {
		f, err := os.Open(path)
		if err != nil {
			return v, errors.New("INVALID_EXECUTABLE")
		}
		var b [2]byte
		_, _ = f.Read(b[:])
		f.Close()
		if string(b[:]) == "#!" {
			return v, errors.New("EXPLICIT_SCRIPT_REQUIRED")
		}
	}
	names := []string{"PATH"}
	if runtime.GOOS == "windows" {
		names = append(names, "SystemRoot", "TEMP", "TMP")
	}
	for _, k := range append(names, d.Env...) {
		if val, ok := os.LookupEnv(k); ok {
			v.env = append(v.env, k+"="+val)
		}
	}
	mask := false
	for _, arg := range v.args {
		value := redact(arg)
		if mask {
			value = "[redacted]"
		}
		mask = sensitive.MatchString(arg)
		v.Display = append(v.Display, value)
	}
	v.Hash = fingerprint([]any{e.Hash, runtime.GOOS, v.Dir, path, hash, v.Script, scriptHash, v.args, v.env, q.Project, q.Task})
	v.ExeHash, v.ScriptHash = hash, scriptHash
	if d.Cwd == "custom" {
		v.Hash = fingerprint([]string{v.Hash, t.ID, t.Root, d.CwdPath, v.worktree, v.common})
	}
	return v, nil
}
