package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/lease"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type ReleaseBinding struct {
	Stream
	Campaign, Item, Attempt, Job, SHA, Root, Common, Method, PlanHash, Artifact string
}

func (s *Service) Correlated(project, attempt string) string {
	for _, h := range s.History(project) {
		r, e := s.Show(h.ID)
		if e == nil && r.Plan.Request.Release != nil && r.Plan.Request.Release.Attempt == attempt {
			return r.ID
		}
	}
	return ""
}
func ManagedPath(id string) (string, error) {
	if !ID(id) {
		return "", drift
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "projecthub", "worktrees", id), nil
}
func Common(ctx context.Context, dir string) (string, error) {
	if _, e := inspect(ctx, dir, "root"); e != nil {
		return "", drift
	}
	common, e := inspect(ctx, dir, "common")
	if e != nil {
		return "", drift
	}
	return filepath.EvalSymlinks(common)
}
func CheckTree(ctx context.Context, j Job, original string, clean bool) error {
	want, e := ManagedPath(j.ID)
	if e != nil || want != j.Root || !SHA(j.SHA) {
		return drift
	}
	actual, e := filepath.EvalSymlinks(want)
	if e != nil || actual != want {
		return drift
	}
	common, e := Common(ctx, original)
	if e != nil || common != j.Common {
		return drift
	}
	other, e := Common(ctx, want)
	if e != nil || other != common {
		return drift
	}
	admin, e := inspect(ctx, want, "dir")
	if e != nil || !inside(filepath.Join(common, "worktrees"), admin) || filepath.Dir(admin) != filepath.Join(common, "worktrees") {
		return drift
	}
	back, e := os.ReadFile(filepath.Join(admin, "gitdir"))
	if e != nil || filepath.Clean(strings.TrimSpace(string(back))) != filepath.Join(want, ".git") {
		return drift
	}
	branch, be := inspect(ctx, want, "branch")
	if j.Campaign != "" && be == nil || j.Campaign == "" && (be != nil || branch != "refs/heads/phub/"+j.ID) {
		return drift
	}
	if clean {
		head, e := inspect(ctx, want, "head", "HEAD")
		if e != nil || head != j.SHA {
			return drift
		}
		if filters, e := inspect(ctx, want, "filters"); e != nil || filters != "" {
			return drift
		}
		raw, e := inspect(ctx, want, "pristine")
		if e != nil || raw != "" {
			return drift
		}
	}
	return nil
}
func (s *Service) boundRoot(ctx context.Context, b ReleaseBinding, p *Project, original string) (string, error) {
	if !b.Valid() || b.Project != p.ID || !ID(b.Attempt) || !ID(b.Job) {
		return "", drift
	}
	l := s.Store.Ledger(p)
	v := l.Find(b.Campaign)
	if len(l.Problems) > 0 || v == nil || v.Plan.Fingerprint != b.PlanHash {
		return "", drift
	}
	matched, started := false, false
	for _, it := range v.Plan.Items {
		if it.ID == b.Item && it.Stream == b.Stream && it.SHA == b.SHA && it.Method == b.Method && it.Artifact == b.Artifact {
			matched = true
		}
	}
	for _, ev := range v.Events {
		if ev.Action == "cancel" {
			return "", drift
		}
		if ev.Item == b.Item && ev.Action == "start" {
			started = ev.Attempt == b.Attempt && ev.Job == b.Job
		}
		if ev.Item == b.Item && ev.Attempt == b.Attempt && (ev.Action == "report" || ev.Action == "confirm" || ev.Action == "process") {
			return "", drift
		}
	}
	if matched && started {
		for _, j := range l.Jobs {
			if j.ID == b.Job && j.Campaign == b.Campaign && j.Item == b.Item && j.Attempt == b.Attempt && j.Machine == s.Store.Machine && j.Repo == b.Repo && j.SHA == b.SHA && j.Root == b.Root && j.Common == b.Common && (j.State == "running" || j.State == "queued" || j.State == "starting") && CheckTree(ctx, j, original, true) == nil {
				return b.Root, nil
			}
		}
	}
	return "", drift
}

type limited struct {
	buf      bytes.Buffer
	overflow bool
}

func (l *limited) Write(p []byte) (int, error) {
	n := len(p)
	if l.overflow || l.buf.Len()+n > 65536 {
		l.overflow = true
		return n, nil
	}
	return l.buf.Write(p)
}

type VerifyRequest struct {
	Stream
	Source   string `json:"source"`
	External string `json:"event_id"`
}
type Proof struct {
	VerifyRequest
	Schema   int       `json:"schema"`
	Outcome  string    `json:"outcome"`
	SHA      string    `json:"sha"`
	Artifact string    `json:"artifact"`
	Version  string    `json:"version"`
	Released time.Time `json:"released_at"`
	Evidence string    `json:"evidence"`
}

// Verify transports an independent lookup key only. A deployment assertion
// and its URL never become input to the verifier.
func (s *Service) Verify(ctx context.Context, p Plan, q VerifyRequest, ask Approve) (Proof, error) {
	var proof Proof
	bad := errors.New("UNVERIFIED")
	if ask == nil || p.Project != q.Project || !q.Valid() || len(p.Participants) != 1 || len(p.Participants[0].Programs) != 1 || p.Request.Release != nil || p.seal() != p.Fingerprint || len(p.Blockers) > 0 || len(p.Steps) != 1 || !p.Has("process") {
		return proof, bad
	}
	v := p.Participants[0].Programs[0]
	if !ask(ctx, Review{"verifier", p, []string{q.Source, q.Target, q.External, v.Hash, p.Fingerprint}}) {
		return proof, bad
	}
	held, e := lease.Acquire(v.Dir)
	if e != nil {
		return proof, e
	}
	fresh, e := s.Plan(ctx, p.Request)
	if e != nil || fresh.Fingerprint != p.Fingerprint {
		held.Release()
		return proof, bad
	}
	v = fresh.Participants[0].Programs[0]
	b, e := json.Marshal(q)
	if e != nil || len(b) > 65536 {
		held.Release()
		return proof, bad
	}
	cmd := exec.Command(v.Exe, v.args...)
	cmd.Dir = v.Dir
	cmd.Env = v.env
	cmd.Stdin = bytes.NewReader(b)
	var out, diagnostic limited
	cmd.Stdout = &out
	cmd.Stderr = &diagnostic
	e, stopped := spawn(ctx, cmd, time.Duration(v.timeout)*time.Second, nil)
	if stopped {
		held.Release()
	}
	if e != nil || !stopped || out.overflow || diagnostic.overflow {
		return proof, bad
	}
	dec := json.NewDecoder(bytes.NewReader(out.buf.Bytes()))
	dec.DisallowUnknownFields()
	if dec.Decode(&proof) != nil || dec.Decode(new(any)) != io.EOF || proof.Schema != 1 || proof.VerifyRequest != q || proof.Outcome != "success" || !SHA(proof.SHA) || proof.Version == "" || proof.Released.IsZero() || proof.Released.After(s.Now()) || CleanEvidence(proof.Evidence) == "" {
		return Proof{}, bad
	}
	return proof, nil
}
func RunChild(ctx context.Context, cmd *exec.Cmd, limit time.Duration) (error, bool) {
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return spawn(ctx, cmd, limit, nil)
}
