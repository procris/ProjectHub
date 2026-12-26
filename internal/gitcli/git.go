package gitcli

import (
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var slots = make(chan struct{}, 4)

type client struct {
	ctx    context.Context
	dir    string
	config []string
}
type countKey struct{}

// WithCounter instruments an isolated scan, including parallel child contexts.
func WithCounter(ctx context.Context, count func()) context.Context {
	return context.WithValue(ctx, countKey{}, count)
}

func (g client) run(args ...string) (string, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-g.ctx.Done():
		return "", g.ctx.Err()
	}
	ctx, cancel := context.WithTimeout(g.ctx, 10*time.Second)
	defer cancel()
	base := []string{"--no-optional-locks", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=", "-c", "log.showSignature=false", "-c", "submodule.recurse=false"}
	cmd := exec.CommandContext(ctx, "git", append(append(base, g.config...), args...)...)
	cmd.Dir = g.dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "LC_ALL=C")
	cmd.WaitDelay = time.Second
	if count, ok := ctx.Value(countKey{}).(func()); ok {
		count()
	}
	b, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return "", fmt.Errorf("git %s: %s: %w", args[0], Safe(strings.TrimSpace(string(ee.Stderr))), err)
	}
	if args[0] == "cat-file" && len(args) > 1 && args[1] == "blob" {
		return string(b), err
	}
	return strings.TrimSuffix(string(b), "\n"), err
}
func exit(err error, n int) bool {
	var e *exec.ExitError
	return errors.As(err, &e) && e.ExitCode() == n
}
func Version(ctx context.Context) (string, error) { return (client{ctx: ctx}).run("--version") }
func (g client) root() error {
	if !filepath.IsAbs(g.dir) {
		return errors.New(i18n.T("An absolute Git path is required"))
	}
	s, e := g.run("rev-parse", "--show-toplevel")
	if e != nil {
		return e
	}
	a, e := os.Stat(s)
	if e != nil {
		return e
	}
	b, e := os.Stat(g.dir)
	if e != nil {
		return e
	}
	if !os.SameFile(a, b) {
		return errors.New(i18n.T("Select the working tree root; a parent repository was found"))
	}
	return nil
}
func status(raw string, s *Scan) {
	s.WorktreeKey = Seal(raw)
	// Porcelain v2 has a fixed metadata prefix per record type. The path
	// itself may contain spaces, including leading spaces.
	unstaged := func(line string, fields int) {
		s.Unstaged++
		for range fields {
			var ok bool
			_, line, ok = strings.Cut(line, " ")
			if !ok {
				return
			}
		}
		s.UnstagedPaths = append(s.UnstagedPaths, line)
	}
	chunks := strings.Split(raw, "\x00")
	for i := 0; i < len(chunks); i++ {
		line := chunks[i]
		if strings.HasPrefix(line, "# branch.head ") {
			s.Branch = strings.TrimPrefix(line, "# branch.head ")
		}
		if strings.HasPrefix(line, "# branch.oid ") {
			s.Head = strings.TrimPrefix(line, "# branch.oid ")
		}
		if len(line) < 3 {
			continue
		}
		switch line[0] {
		case '?':
			s.Untracked++
			s.Dirty++
		case 'u':
			s.Dirty++
			s.Conflicts++
			// Preserve the existing index and worktree totals for unmerged paths.
			s.Staged++
			unstaged(line, 10)
		case '1', '2':
			s.Dirty++
			if line[2] != '.' {
				s.Staged++
			}
			if len(line) > 3 && line[3] != '.' {
				if line[0] == '2' {
					unstaged(line, 9)
				} else {
					unstaged(line, 8)
				}
			}
			if line[0] == '2' {
				i++
			}
		}
	}
}
func (g client) log(rev string, n int) ([]Commit, error) {
	args := []string{"log", "--no-show-signature", "--abbrev=7", "--format=%H%x00%ct%x00%s%x00%h", "-z"}
	if n > 0 {
		args = append(args, "-n", strconv.Itoa(n))
	}
	s, e := g.run(append(args, rev, "--")...)
	if e != nil {
		return nil, e
	}
	var a []Commit
	parts := strings.Split(s, "\x00")
	for len(parts) >= 4 {
		sec, e := strconv.ParseInt(parts[1], 10, 64)
		if e != nil {
			return nil, e
		}
		a = append(a, Commit{SHA: parts[0], Title: Safe(parts[2]), At: time.Unix(sec, 0).UTC(), Abbrev: parts[3]})
		parts = parts[4:]
	}
	return a, nil
}
func History(ctx context.Context, dir, sha string) ([]Commit, error) {
	g := client{ctx: ctx, dir: dir}
	if !SHA(sha) {
		return nil, errors.New(i18n.T("Missing SHA"))
	}
	if e := g.root(); e != nil {
		return nil, e
	}
	return g.log(sha, 0)
}

var prefix = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

func Resolve(ctx context.Context, dir, sha string) (Commit, error) {
	g := client{ctx: ctx, dir: dir}
	if !prefix.MatchString(sha) {
		return Commit{}, errors.New(i18n.T("Enter a commit SHA"))
	}
	if err := g.root(); err != nil {
		return Commit{}, err
	}
	s, e := g.run("rev-parse", "--disambiguate="+strings.ToLower(sha))
	if e != nil {
		return Commit{}, e
	}
	if !SHA(s) {
		return Commit{}, errors.New(i18n.T("SHA not found or ambiguous"))
	}
	typ, e := g.run("cat-file", "-t", s)
	if e != nil || typ != "commit" {
		return Commit{}, errors.New(i18n.T("Object is not a commit"))
	}
	a, e := g.log(s, 1)
	if e != nil {
		return Commit{}, e
	}
	if len(a) != 1 {
		return Commit{}, errors.New(i18n.T("Commit unavailable"))
	}
	return a[0], nil
}
func BranchTip(ctx context.Context, dir, ref string) (string, error) {
	if !Ref(ref) {
		return "", errors.New(i18n.T("Invalid local branch"))
	}
	tip, err := (client{ctx: ctx, dir: dir}).run("rev-parse", "--verify", ref+"^{commit}")
	if err != nil || !SHA(tip) {
		return "", fmt.Errorf(i18n.T("Local branch %s is missing: %v"), ref, err)
	}
	return tip, nil
}
func Inspect(ctx context.Context, r Repo, last Event, conflict bool) Scan {
	s := Scan{Dir: r.Dir, Last: last}
	g := client{ctx: ctx, dir: r.Dir}
	c := Comparison{Base: last.SHA}
	if err := g.read(r, &s, conflict, &c); err != nil {
		c.Failed = true
		s.Problem = Safe(err.Error())
	}
	c.Files = s.Files
	c.Tip = s.Tip
	s.State = Classify(r.Release, c)
	return s
}
func (g client) read(r Repo, s *Scan, conflict bool, c *Comparison) error {
	if e := g.root(); e != nil {
		return e
	}
	filters, e := g.run("config", "--name-only", "--get-regexp", `^filter\..*\.(clean|process)$`)
	if e != nil && !exit(e, 1) {
		return e
	}
	if filters != "" {
		return errors.New(i18n.T("Local Git filters cannot run automatically"))
	}
	raw, e := g.run("status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all", "--ignore-submodules=all")
	if e != nil {
		return e
	}
	status(raw, s)
	if s.Branch == "" || s.Head != "(initial)" && !SHA(s.Head) {
		return errors.New(i18n.T("Incomplete Git status"))
	}
	s.StatusOK = true
	if s.Head == "(initial)" {
		refs, e := g.run("rev-list", "--all", "--max-count=1")
		if e != nil {
			return e
		}
		if refs == "" {
			s.Empty = true
			c.Empty = true
			return nil
		}
	}
	if !Ref(r.Ref) {
		return errors.New(i18n.T("Invalid local branch"))
	}
	tip, e := g.run("rev-parse", "--verify", r.Ref+"^{commit}")
	if e != nil || !SHA(tip) {
		missing := fmt.Errorf(i18n.T("Local branch %s is missing: %v"), r.Local(), e)
		if SHA(s.Head) {
			// Keep local history accessible without substituting HEAD for the release tip.
			s.Log, e = g.log(s.Head, 5)
			return errors.Join(missing, e)
		}
		return missing
	}
	s.Tip = tip
	s.Log, e = g.log(tip, 5)
	if e != nil {
		return e
	}
	if !r.Release.Enabled {
		return nil
	}
	if conflict {
		return errors.New(i18n.T("Conflicting releases or corrupt history"))
	}
	l := s.Last.SHA
	if l == "" {
		if r.Release.Initial == "never" {
			s.Changes = s.Log
			return g.count(s, tip)
		}
		return nil
	}
	if !SHA(l) {
		return errors.New(i18n.T("Invalid release SHA"))
	}
	if l == tip {
		return nil
	}
	typ, e := g.run("cat-file", "-t", l)
	if e != nil || typ != "commit" {
		return errors.New(i18n.T("Release SHA unavailable; check clone completeness"))
	}
	s.BaseAbbrev, e = g.run("rev-parse", "--short=7", l)
	if e != nil {
		return e
	}
	if _, e = g.run("merge-base", "--is-ancestor", l, tip); e != nil {
		if !exit(e, 1) {
			return e
		}
		if _, e = g.run("merge-base", "--is-ancestor", tip, l); e == nil {
			c.Behind = true
			return nil
		}
		if !exit(e, 1) {
			return e
		}
		shallow, e := g.run("rev-parse", "--is-shallow-repository")
		if e != nil || shallow != "false" {
			return errors.New(i18n.T("Incomplete shallow history"))
		}
		c.Complete = true
		return nil
	}
	rev := l + ".." + tip
	if e = g.count(s, rev); e != nil {
		return e
	}
	s.Paths, e = Compare(g.ctx, g.dir, l, tip)
	if e != nil {
		return e
	}
	s.Files = len(s.Paths)
	c.Ahead = true
	for _, path := range s.Paths {
		s.Plus += path.Plus
		s.Minus += path.Minus
	}
	s.Changes, e = g.log(rev, 5)
	return e
}
func (g client) count(s *Scan, rev string) error {
	v, e := g.run("rev-list", "--count", rev, "--")
	if e != nil {
		return e
	}
	s.Count, e = strconv.Atoi(v)
	return e
}
