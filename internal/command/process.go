package command

import (
	"context"
	"errors"
	"github.com/charmbracelet/x/ansi"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type tail struct {
	mu      sync.Mutex
	b       []byte
	report  func(string)
	last    time.Time
	secrets []string
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(b)
	if len(b) > 4096 {
		b = b[len(b)-4096:]
	}
	t.b = append(t.b, b...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	if t.report != nil && time.Since(t.last) > 250*time.Millisecond {
		t.report(t.text())
		t.last = time.Now()
	}
	return n, nil
}
func (t *tail) text() string {
	s := ansi.Strip(string(t.b))
	for _, secret := range t.secrets {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[redacted]")
		}
	}
	return redact(s)
}
func spawn(ctx context.Context, cmd *exec.Cmd, limit time.Duration, started func()) (error, bool) {
	setupChild(cmd)
	cmd.WaitDelay = time.Second
	if ctx.Err() != nil {
		return ctx.Err(), true
	}
	if err := cmd.Start(); err != nil {
		return err, true
	}
	if started != nil {
		started()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	var err error
	select {
	case err = <-done:
		return err, childStopped(cmd)
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		err = context.DeadlineExceeded
	}
	stopChild(cmd, false)
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
		stopChild(cmd, true)
		<-done
	}
	if !childStopped(cmd) {
		stopChild(cmd, true)
	}
	return err, childStopped(cmd)
}
func (x *execution) process(t Participant, v Invocation, step string) error {
	if e := x.last(t.ID, step); e.State == "succeeded" {
		return nil
	} else if e.State != "" && !x.ask("retry", []string{t.ID, step, v.Key}) {
		return errors.New("RETRY_DECLINED")
	}
	if err := x.recheck(t); err != nil {
		return err
	}
	if err := x.log(EventRecord{Repo: t.ID, Step: step, State: "intent"}); err != nil {
		return err
	}
	if err := x.recheck(t); err != nil {
		return err
	}
	cmd := exec.Command(v.Exe, v.args...)
	cmd.Dir = v.Dir
	cmd.Env = v.env
	output := &tail{report: func(s string) { x.send(t.ID, step, s) }}
	for _, kv := range v.env {
		_, v, _ := strings.Cut(kv, "=")
		output.secrets = append(output.secrets, v)
	}
	cmd.Stdout = output
	cmd.Stderr = output
	err, stopped := spawn(x.ctx, cmd, time.Duration(v.timeout)*time.Second, func() {
		// Start can schedule the output copier before it returns. Serialize
		// both producers so progress consumers need no synchronization.
		output.mu.Lock()
		defer output.mu.Unlock()
		if x.progress != nil {
			x.progress(Progress{Run: x.r.ID, Repo: t.ID, Step: step, Started: true})
		}
	})
	x.send(t.ID, step, output.text())
	if !stopped {
		x.orphan = true
		return errors.New("CHILD_UNCERTAIN")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("TIMEOUT")
	}
	if err != nil {
		return x.failed(t.ID, step, "PROCESS_FAILED")
	}
	return x.log(EventRecord{Repo: t.ID, Step: step, State: "succeeded"})
}
