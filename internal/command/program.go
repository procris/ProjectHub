package command

import (
	"crypto/sha256"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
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
func resolve(e Entry, p *Project, t Participant, q Request, home string) (Invocation, error) {
	d := e.Def
	v := Invocation{Key: e.Key, Dir: t.Root, Allow: d.Env, timeout: d.Timeout, env: []string{}}
	if d.Cwd == "workspace" {
		v.Dir, _ = filepath.EvalSymlinks(home)
	}
	path, err := binary(d.Program.Program, t.Root)
	if err != nil {
		return v, err
	}
	v.Exe = path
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
	if d.Cwd == "repo" {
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
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
	if name == "cmd" || name == "env" || name == "busybox" {
		return v, errors.New("UNSAFE_INTERPRETER")
	}
	scriptHash := ""
	if slices.Contains([]string{"sh", "bash", "dash", "zsh", "ksh", "fish", "node", "nodejs", "ruby", "perl", "pwsh", "powershell", "php", "lua"}, name) || strings.HasPrefix(name, "python") {
		if len(v.args) == 0 || strings.HasPrefix(v.args[0], "-") || strings.Contains(d.Args[0], "${") || !filepath.IsLocal(v.args[0]) {
			return v, errors.New("EXPLICIT_SCRIPT_REQUIRED")
		}
		v.Script, err = filepath.EvalSymlinks(filepath.Join(v.Dir, v.args[0]))
		if err != nil || !inside(v.Dir, v.Script) {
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
	return v, nil
}
