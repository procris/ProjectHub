package command

import (
	"context"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/gitcli"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Path struct {
	Status, Path, Old, Hash, Reason, Mode string
	Selected                              bool
}
type Evidence struct {
	Branch, Head, Index, Common, Config string
	Remote, URL, Ref, Cached, Range     string
	Files                               []Path
	Commit                              bool
}
type Edit struct {
	Path, Before, After string
	data                []byte
}

func inspect(ctx context.Context, dir, op string, args ...string) (string, error) {
	return gitcli.Evidence(ctx, dir, op, args...)
}
func gitEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(strings.ToUpper(k), "GIT_") || slices.Contains([]string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_SSH", "GIT_ASKPASS"}, k) {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0")
}

// Only inspect effective configuration. No worktree reads or transport here.
func config(ctx context.Context, dir string, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}
func effective(ctx context.Context, dir string) (string, error) {
	raw, e := config(ctx, dir, "config", "--null", "--list")
	if e != nil {
		return "", errors.New("CONFIG_UNAVAILABLE")
	}
	for _, entry := range strings.Split(raw, "\x00") {
		key, _, _ := strings.Cut(entry, "\n")
		if strings.HasPrefix(key, "filter.") && (strings.HasSuffix(key, ".clean") || strings.HasSuffix(key, ".process")) || key == "core.fsmonitor" || key == "core.worktree" || key == "push.pushoption" || strings.HasSuffix(key, ".mirror") {
			return "", errors.New("UNSUPPORTED_GIT_CONFIG")
		}
	}
	hooks, e := config(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if e != nil {
		return "", errors.New("HOOKS_UNAVAILABLE")
	}
	values := []string{raw, hooks}
	entries, e := os.ReadDir(hooks)
	if e != nil && !os.IsNotExist(e) {
		return "", errors.New("HOOKS_UNAVAILABLE")
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".sample") {
			continue
		}
		path := filepath.Join(hooks, entry.Name())
		info, e := os.Stat(path)
		if e != nil || !info.Mode().IsRegular() {
			return "", errors.New("HOOKS_UNAVAILABLE")
		}
		h, e := fileHash(path)
		if e != nil {
			return "", errors.New("HOOKS_UNAVAILABLE")
		}
		values = append(values, entry.Name(), h, info.Mode().String())
	}
	return fingerprint(values), nil
}
func TreeFingerprint(ctx context.Context, dir string) (string, error) {
	g, err := snapshot(ctx, dir)
	return fingerprint(g), err
}
func snapshot(ctx context.Context, dir string) (Evidence, error) {
	var g Evidence
	if _, err := inspect(ctx, dir, "root"); err != nil {
		return g, errors.New("INVALID_GIT_ROOT")
	}
	configHash, e := effective(ctx, dir)
	if e != nil {
		return g, e
	}
	g.Config = configHash
	common, e := inspect(ctx, dir, "common")
	if e != nil {
		return g, errors.New("INVALID_GIT_ROOT")
	}
	g.Common, _ = filepath.EvalSymlinks(common)
	gitdir, e := inspect(ctx, dir, "dir")
	if e != nil {
		return g, errors.New("INVALID_GIT_ROOT")
	}
	physical, _ := filepath.EvalSymlinks(gitdir)
	if physical == "" || physical != g.Common {
		return g, errors.New("LINKED_WORKTREE")
	}
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer", "BISECT_LOG", "index.lock"} {
		if _, err := os.Stat(filepath.Join(gitdir, name)); !os.IsNotExist(err) {
			return g, errors.New("GIT_OPERATION_ACTIVE")
		}
	}
	if g.Branch, e = inspect(ctx, dir, "branch"); e != nil || !Ref(g.Branch) {
		return g, errors.New("DETACHED_HEAD")
	}
	if g.Head, e = inspect(ctx, dir, "head", "HEAD"); e != nil || !SHA(g.Head) {
		return g, errors.New("HEAD_UNAVAILABLE")
	}
	index, e := inspect(ctx, dir, "index")
	if e != nil {
		return g, errors.New("INDEX_UNAVAILABLE")
	}
	for _, item := range strings.Split(index, "\x00") {
		if strings.HasPrefix(item, "160000 ") {
			return g, errors.New("SUBMODULE")
		}
	}
	g.Index = digest([]byte(index))
	status, e := inspect(ctx, dir, "status")
	if e != nil {
		return g, errors.New("STATUS_UNAVAILABLE")
	}
	records, err := gitcli.WorkingPaths(status)
	if err != nil {
		return g, errors.New("INVALID_STATUS")
	}
	for _, record := range records {
		f := Path{Status: record.Kind, Path: record.Path, Old: record.Old}
		if Safe(f.Path) != f.Path || Safe(f.Old) != f.Old || !filepath.IsLocal(f.Path) || strings.HasSuffix(f.Path, "/") {
			return g, errors.New("UNSAFE_PATH")
		}
		if strings.Contains(f.Status, "U") || f.Status == "AA" || f.Status == "DD" {
			return g, errors.New("UNMERGED")
		}
		if f.Status != "??" && f.Status[0] != ' ' && f.Status[1] != ' ' {
			return g, errors.New("MIXED_STAGING")
		}
		path := filepath.Join(dir, f.Path)
		if strings.Contains(f.Status, "D") {
			f.Hash = "deleted"
		} else {
			canonical, err := filepath.EvalSymlinks(path)
			if err != nil || canonical != path {
				return g, errors.New("UNSAFE_PATH")
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				return g, errors.New("NESTED_REPOSITORY")
			}
			h, err := fileHash(path)
			if err != nil {
				return g, errors.New("UNREADABLE_PATH")
			}
			f.Hash = h
			f.Mode = "100644"
			if info.Mode()&0111 != 0 {
				f.Mode = "100755"
			}
		}
		g.Files = append(g.Files, f)
	}
	return g, nil
}

var privatePath = regexp.MustCompile(`(?i)(^|/)(\.env($|\.)|\.ssh/|\.npmrc$|id_(rsa|ed25519)|.*(token|secret|credential|password)|.*\.(pem|key|p12|pfx)$)`)
var remoteName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func matches(patterns []string, path string) bool {
	for _, pat := range patterns {
		if strings.HasSuffix(pat, "/**") && strings.HasPrefix(path, strings.TrimSuffix(pat, "**")) {
			return true
		}
		if ok, _ := filepath.Match(pat, path); ok {
			return true
		}
	}
	return false
}
func planGit(ctx context.Context, p *Plan, t *Participant, r Repo) string {
	dir := t.Root
	block := func(reason string) { p.Blockers = append(p.Blockers, t.ID+":"+reason) }
	g, err := snapshot(ctx, dir)
	if err != nil {
		block(err.Error())
		return ""
	}
	t.Git = &g
	for _, other := range p.Participants {
		if other.Git != nil && other.Git.Common == g.Common {
			block("SHARED_INDEX")
		}
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if filepath.Dir(path) != dir {
				return errors.New("NESTED_REPOSITORY")
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		block("NESTED_OR_UNREADABLE")
	}
	up, _ := inspect(ctx, dir, "upstream", g.Branch)
	fields := strings.Split(up, "\x00")
	if len(fields) == 3 {
		g.Remote = fields[0]
		g.Ref = fields[1]
		if fields[2] != "" {
			g.Cached, _ = inspect(ctx, dir, "head", fields[2])
		}
	}
	if chosen := p.Request.Branches[t.ID]; chosen != "" {
		branch, remote, ref := splitBranch(chosen)
		if branch != g.Branch || !Ref(ref) {
			block("BRANCH_MISMATCH")
		}
		g.Remote = remote
		g.Ref = ref
		g.Cached, _ = inspect(ctx, dir, "head", "refs/remotes/"+remote+"/"+strings.TrimPrefix(ref, "refs/heads/"))
	} else if g.Branch != r.Ref {
		block("UNEXPECTED_BRANCH")
	}
	if g.Remote != "" {
		url, e := destination(ctx, dir, g.Remote)
		if e != nil || !Ref(g.Ref) {
			block("AMBIGUOUS_DESTINATION")
		} else {
			g.URL = url
		}
	}
	if SHA(g.Cached) && g.Cached != g.Head {
		if _, err := inspect(ctx, dir, "ancestor", g.Cached, g.Head); err != nil {
			block("UPSTREAM_DIVERGED")
		} else {
			g.Range, err = inspect(ctx, dir, "range", g.Cached, g.Head)
			if err != nil {
				block("HISTORY_UNAVAILABLE")
			}
		}
	}
	version := r.Commands.Version
	for _, pat := range slices.Concat(version.Include, version.Exclude) {
		if _, e := filepath.Match(pat, ""); e != nil {
			block("INVALID_PATTERN")
		}
	}
	code := false
	explicit := false
	for _, key := range p.Request.Files {
		if strings.HasPrefix(key, t.ID+":") {
			explicit = true
		}
	}
	for _, key := range p.Request.Files {
		if path, ok := strings.CutPrefix(key, t.ID+":"); ok && !slices.ContainsFunc(g.Files, func(f Path) bool { return f.Path == path }) {
			block("INVALID_SELECTION")
		}
	}
	for i := range g.Files {
		f := &g.Files[i]
		include := slices.Contains(p.Request.Files, t.ID+":"+f.Path)
		switch {
		case privatePath.MatchString(f.Path) || privatePath.MatchString(f.Old):
			f.Reason = "SENSITIVE"
			if include {
				block("SENSITIVE_PATH")
			}
		case explicit && !include:
			f.Reason = "NOT_SELECTED"
		case f.Status == "??" && !include:
			f.Reason = "UNTRACKED"
		case !include && (matches(version.Exclude, f.Path) || len(version.Include) > 0 && !matches(version.Include, f.Path) || strings.HasPrefix(f.Path, "docs/") || strings.HasSuffix(f.Path, ".md")):
			f.Reason = "EXCLUDED"
		default:
			f.Selected = true
			if !matches(version.Exclude, f.Path) && (len(version.Include) == 0 || matches(version.Include, f.Path)) && !strings.HasPrefix(f.Path, "docs/") && !strings.HasSuffix(f.Path, ".md") {
				code = true
			}
		}
		if !f.Selected && f.Status[0] != ' ' && f.Status != "??" {
			block("UNEXPECTED_STAGED")
		}
		if f.Selected && p.Has("commit") {
			g.Commit = true
		}
	}
	if !g.Commit && (p.Has("commit") || !code && len(p.Steps) > 0 && p.Steps[0] == "preflight") && !(g.Range != "" && p.Has("push")) {
		if len(g.Files) > 0 {
			return "NO_SELECTED_CHANGES"
		}
		if !SHA(g.Cached) {
			return "UNKNOWN_UPSTREAM"
		}
		return "CLEAN"
	}
	if p.Has("bump") && code && !slices.Contains(p.Request.SkipBump, t.ID) {
		if err := versions(t, version); err != nil {
			block(err.Error())
		}
		index, e := inspect(ctx, dir, "index")
		for _, edit := range t.Changes {
			if e != nil || !strings.Contains(index, "\t"+edit.Path+"\x00") {
				block("UNTRACKED_VERSION")
			}
		}
	}
	return ""
}
func splitBranch(v string) (string, string, string) {
	a, b, _ := strings.Cut(v, ":")
	c, d, _ := strings.Cut(b, ":")
	return a, c, d
}
func destination(ctx context.Context, dir, name string) (string, error) {
	if !remoteName.MatchString(name) {
		return "", errors.New("INVALID_REMOTE")
	}
	url, err := config(ctx, dir, "remote", "get-url", "--push", "--all", name)
	if err != nil || url == "" || redact(url) != url || strings.ContainsAny(url, "\n?#") || strings.HasPrefix(url, "-") || strings.Contains(url, "::") {
		return "", errors.New("INVALID_REMOTE")
	}
	return url, nil
}
