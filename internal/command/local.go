package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var drift = errors.New("DRIFT")

// Each boundary checks the authorized inputs again, including exclusions.
func (x *execution) check(t Participant, staged bool) error {
	if err := x.recheck(t); err != nil {
		return err
	}
	if t.Git == nil {
		return nil
	}
	g, err := snapshot(x.ctx, t.Root)
	if err != nil || g.Branch != t.Git.Branch || g.Head != t.Git.Head || g.Common != t.Git.Common {
		return errors.New("HEAD_DRIFT")
	}
	want := t.Git.Index
	if staged {
		want = x.last(t.ID, "stage").Tree
	}
	if want != g.Index {
		return errors.New("INDEX_DRIFT")
	}
	files := map[string]Path{}
	for _, f := range g.Files {
		files[f.Path] = f
	}
	for _, f := range t.Git.Files {
		got, ok := files[f.Path]
		if !ok || got.Hash != f.Hash || got.Mode != f.Mode || got.Old != f.Old || (!staged || !f.Selected) && got.Status != f.Status {
			return errors.New("FILE_DRIFT")
		}
		delete(files, f.Path)
	}
	for _, edit := range t.Changes {
		b, e := versionInput(t.Root, edit.Path)
		if e != nil {
			return drift
		}
		h := digest(b)
		if h == edit.After {
			if files[edit.Path].Hash != h || x.last(t.ID, "bump/"+edit.Path).State == "" {
				return drift
			}
			delete(files, edit.Path)
		} else if h != edit.Before || staged || x.last(t.ID, "bump/"+edit.Path).State == "succeeded" {
			return drift
		}
	}
	if len(files) != 0 {
		return errors.New("FILE_DRIFT")
	}
	return nil
}

func replace(root string, edit Edit) error {
	path := filepath.Join(root, edit.Path)
	info, e := os.Stat(path)
	if e != nil || digest(edit.data) != edit.After {
		return drift
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".phub-*")
	if e != nil {
		return errors.New("VERSION_WRITE_FAILED")
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(info.Mode().Perm()); e == nil {
		_, e = f.Write(edit.data)
	}
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); err != nil || e != nil {
		return errors.New("VERSION_WRITE_FAILED")
	}
	if b, err := versionInput(root, edit.Path); err != nil || digest(b) != edit.Before {
		return drift
	}
	if os.Rename(f.Name(), path) != nil {
		return errors.New("VERSION_WRITE_FAILED")
	}
	return nil
}

func (x *execution) bump(t Participant) error {
	if len(t.Changes) == 0 {
		return nil
	}
	if err := x.check(t, false); err != nil {
		return err
	}
	var missing []Edit
	for _, edit := range t.Changes {
		step := "bump/" + edit.Path
		b, e := versionInput(t.Root, edit.Path)
		if e != nil {
			return drift
		}
		if digest(b) == edit.After {
			if x.last(t.ID, step).State != "succeeded" {
				if e = x.log(EventRecord{Repo: t.ID, Step: step, State: "succeeded", Code: "RECOVERED"}); e != nil {
					return e
				}
			}
		} else {
			missing = append(missing, edit)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	p := x.Store.Load().Find(x.r.Project)
	if p == nil || p.Repo(t.ID) == nil {
		return drift
	}
	policy := p.Repo(t.ID).Commands.Version
	// Regenerate the exact edits; the journal contains hashes, never file bodies.
	probe := t
	probe.Changes = nil
	err := computeVersions(&probe, policy, func(dir, path string) ([]byte, error) {
		b, e := versionInput(dir, path)
		if e != nil {
			return nil, e
		}
		for _, v := range t.Changes {
			if v.Path == path && digest(b) == v.After {
				raw, e := inspect(x.ctx, dir, "original", path)
				if e != nil {
					return nil, drift
				}
				if digest([]byte(raw)) != v.Before {
					raw += "\n"
				}
				return []byte(raw), nil
			}
		}
		return b, nil
	})
	if err != nil || fingerprint(probe.Changes) != fingerprint(t.Changes) {
		return drift
	}
	for _, v := range missing {
		if err = x.log(EventRecord{Repo: t.ID, Step: "bump/" + v.Path, State: "intent"}); err != nil {
			return err
		}
	}
	if policy.Adapter == "external" {
		if len(missing) != len(t.Changes) {
			return drift
		}
		for _, v := range t.Programs {
			if v.Stage == "bump" {
				if err = x.process(t, v, "external"); err != nil {
					return err
				}
			}
		}
	}
	for _, edit := range probe.Changes {
		if x.last(t.ID, "bump/"+edit.Path).State == "succeeded" {
			continue
		}
		if policy.Adapter != "external" {
			if err = x.check(t, false); err != nil {
				return err
			}
			if err = replace(t.Root, edit); err != nil {
				return err
			}
		}
		b, e := versionInput(t.Root, edit.Path)
		if e != nil || digest(b) != edit.After {
			return drift
		}
		if err = x.log(EventRecord{Repo: t.ID, Step: "bump/" + edit.Path, State: "succeeded"}); err != nil {
			return err
		}
	}
	return x.check(t, false)
}

func (x *execution) git(t Participant, args ...string) (string, error) {
	if err := x.recheck(t); err != nil {
		return "", err
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = t.Root
	cmd.Env = gitEnv()
	var out bytes.Buffer
	if args[0] == "write-tree" || args[0] == "ls-remote" {
		cmd.Stdout = &out
	}
	cmd.Stderr = &tail{}
	err, stopped := spawn(x.ctx, cmd, 2*time.Minute, nil)
	if !stopped {
		x.orphan = true
		return "", errors.New("CHILD_UNCERTAIN")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "", errors.New("TIMEOUT")
	}
	if err != nil {
		return "", errors.New("GIT_FAILED")
	}
	return strings.TrimSpace(out.String()), nil
}

// Calculate the permitted index from the current frozen index plus literal
// selected paths. Reject unexpected conversions and hook-generated entries.
func (x *execution) stage(t Participant) error {
	last := x.last(t.ID, "stage")
	if last.State != "" && x.check(t, true) == nil {
		if last.State == "intent" {
			last.State = "succeeded"
			return x.log(last)
		}
		return nil
	}
	if last.State == "succeeded" || x.check(t, false) != nil {
		return drift
	}
	raw, e := inspect(x.ctx, t.Root, "index")
	if e != nil || digest([]byte(raw)) != t.Git.Index {
		return drift
	}
	index := map[string]string{}
	for _, line := range strings.Split(raw, "\x00") {
		if meta, path, ok := strings.Cut(line, "\t"); ok {
			index[path] = meta
		}
	}
	var paths []string
	for _, f := range t.Git.Files {
		if f.Selected && (f.Status[0] == ' ' || f.Status == "??") {
			paths = append(paths, f.Path)
		}
	}
	for _, v := range t.Changes {
		if index[v.Path] == "" {
			return drift
		}
		paths = append(paths, v.Path)
	}
	for _, path := range paths {
		full := filepath.Join(t.Root, path)
		info, err := os.Stat(full)
		if os.IsNotExist(err) {
			delete(index, path)
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return drift
		}
		blob, err := inspect(x.ctx, t.Root, "blob", "./"+path)
		if err != nil || !SHA(blob) {
			return drift
		}
		mode := "100644"
		if info.Mode()&0111 != 0 {
			mode = "100755"
		}
		index[path] = mode + " " + blob + " 0"
	}
	var names []string
	for name := range index {
		names = append(names, name)
	}
	slices.Sort(names)
	var expected strings.Builder
	for _, name := range names {
		expected.WriteString(index[name] + "\t" + name + "\x00")
	}
	ev := EventRecord{Repo: t.ID, Step: "stage", State: "intent", Tree: digest([]byte(expected.String()))}
	if err := x.log(ev); err != nil {
		return err
	}
	if err := x.check(t, false); err != nil {
		return err
	}
	if len(paths) > 0 {
		if _, err := x.git(t, append([]string{"--literal-pathspecs", "add", "--"}, paths...)...); err != nil {
			return err
		}
	}
	if err := x.check(t, true); err != nil {
		return err
	}
	ev.State = "succeeded"
	return x.log(ev)
}

func (x *execution) committed(t Participant) (string, error) {
	if err := x.recheck(t); err != nil {
		return "", err
	}
	g, err := snapshot(x.ctx, t.Root)
	if err != nil || g.Branch != t.Git.Branch || g.Common != t.Git.Common {
		return "", drift
	}
	if !t.Git.Commit {
		return g.Head, x.check(t, false)
	}
	ev := x.last(t.ID, "commit")
	if g.Head == t.Git.Head && ev.State != "succeeded" {
		return "", nil
	}
	if ev.Tree == "" || ev.Parent != t.Git.Head || ev.Head != "" && ev.Head != g.Head || g.Index != x.last(t.ID, "stage").Tree {
		return "", drift
	}
	raw, err := inspect(x.ctx, t.Root, "commit")
	parts := strings.SplitN(raw, "\x00", 3)
	if err != nil || len(parts) != 3 || parts[0] != ev.Parent || parts[1] != ev.Tree || digest([]byte(strings.TrimSuffix(parts[2], "\n"))) != x.r.Plan.MessageHash {
		return "", drift
	}
	var excluded []Path
	for _, f := range t.Git.Files {
		if !f.Selected {
			excluded = append(excluded, f)
		}
	}
	if !slices.Equal(excluded, g.Files) {
		return "", drift
	}
	if ev.State != "succeeded" {
		ev.Head = g.Head
		ev.State = "succeeded"
		if err = x.log(ev); err != nil {
			return "", err
		}
	}
	return g.Head, nil
}
func (x *execution) local() error {
	var pending []Participant
	for _, t := range x.r.Plan.Participants {
		if t.Git != nil && t.Git.Commit {
			head, err := x.committed(t)
			if err != nil {
				return err
			}
			if head != "" {
				continue
			}
		}
		pending = append(pending, t)
	}
	for _, t := range pending {
		if x.last(t.ID, "stage").State == "" {
			if err := x.check(t, false); err != nil {
				return err
			}
		}
	}
	positions := map[string]int{}
	for _, stage := range x.r.Plan.Steps {
		for _, t := range pending {
			if x.last(t.ID, "stage").State != "" {
				continue
			}
			if stage == "bump" {
				if err := x.bump(t); err != nil {
					return err
				}
			}
			for i := positions[t.ID]; i < len(t.Programs) && t.Programs[i].Stage == stage; i++ {
				positions[t.ID] = i + 1
				if stage != "bump" {
					if err := x.check(t, false); err != nil {
						return err
					}
					if err := x.process(t, t.Programs[i], fmt.Sprintf("%s/%d", stage, i)); err != nil {
						return err
					}
					if stage == "process" {
						break
					}
				}
			}
		}
	}
	var diffs []string
	for _, t := range pending {
		if t.Git == nil || !t.Git.Commit {
			continue
		}
		if err := x.stage(t); err != nil {
			return err
		}
		diff, err := inspect(x.ctx, t.Root, "diff")
		if err != nil || diff == "" {
			return drift
		}
		diffs = append(diffs, t.ID)
		for _, line := range strings.Split(diff, "\n") {
			diffs = append(diffs, redact(line))
		}
	}
	if len(diffs) == 0 {
		return nil
	}
	if !x.ask("commit", diffs) {
		return errors.New("COMMIT_DECLINED")
	}
	if err := x.log(EventRecord{Step: "commit_review", State: "approved"}); err != nil {
		return err
	}
	for _, t := range pending {
		if t.Git == nil || !t.Git.Commit {
			continue
		}
		if err := x.check(t, true); err != nil {
			return err
		}
		if err := x.log(EventRecord{Repo: t.ID, Step: "tree", State: "intent"}); err != nil {
			return err
		}
		tree, err := x.git(t, "write-tree")
		if err != nil {
			return err
		}
		if !SHA(tree) {
			return drift
		}
		if err = x.log(EventRecord{Repo: t.ID, Step: "tree", Tree: tree, State: "succeeded"}); err != nil {
			return err
		}
		ev := EventRecord{Repo: t.ID, Step: "commit", State: "intent", Parent: t.Git.Head, Tree: tree}
		if err = x.log(ev); err != nil {
			return err
		}
		if err = x.check(t, true); err != nil {
			return err
		}
		_, err = x.git(t, "commit", "--cleanup=verbatim", "-m", x.r.Plan.Request.Message)
		if err != nil {
			if err.Error() != "GIT_FAILED" {
				return err
			}
			ev.State = "failed"
			ev.Code = "COMMIT_FAILED"
			if e := x.log(ev); e != nil {
				return e
			}
			return err
		}
		head, err := x.committed(t)
		if err != nil {
			return err
		}
		if head == "" {
			return drift
		}
	}
	return nil
}
