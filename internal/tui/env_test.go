package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/sshcheck"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestEnvExplicitCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("LocalAppData", home)
	m := Model{ctx: context.Background(), now: time.Now()}
	m.app.Store = markdown.Store{Home: home, Machine: "test"}
	e := Environment{Doc: markdown.Fresh("environment"), Project: "demo", Title: "Front", Host: "2001:db8::1", Port: 2222, User: "tester", Active: true}
	e.Hash = "revision"
	p := &Project{Endpoints: []Environment{e}}
	calls := 0
	identity := filepath.Join(home, "fake")
	fake := func(ctx context.Context, r sshcheck.Request) string {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("no timeout")
		}
		if r != (sshcheck.Request{User: e.User, Host: e.Host, Port: e.Port, Identity: identity, KnownHosts: filepath.Join(home, ".ssh", "known_hosts")}) {
			t.Fatal(r)
		}
		return "authenticated"
	}
	for range 2 {
		m.envList(p)
		m.modal.choose(1)
		m.envPrompt(e, fake)
		m.modal.save([]string{identity})
		if !strings.Contains(m.modal.lines[0], "tester@[2001:db8::1]:2222") || !strings.Contains(m.modal.lines[0], identity) {
			t.Fatal(m.modal.lines)
		}
		if cmd := m.dialogKey("enter", nil); cmd != nil || calls != 0 {
			t.Fatal("implicit connection")
		}
	}
	m.modal.save([]string{identity})
	m.dialogKey("right", nil)
	cmd := m.dialogKey("enter", nil)
	if cmd == nil || calls != 0 {
		t.Fatal("expected asynchronous check")
	}
	if msg := cmd().(result); msg.err != nil || calls != 1 {
		t.Fatal(msg.err, calls)
	}
	if len(p.Events) != 0 {
		t.Fatal("release created")
	}
}
