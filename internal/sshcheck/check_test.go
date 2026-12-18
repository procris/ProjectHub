package sshcheck

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func key(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	s, err := ssh.NewSignerFromKey(k)
	must(t, err)
	return k, s
}

func fixture(t *testing.T) (Request, net.Listener, ed25519.PrivateKey, *ssh.ServerConfig) {
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { l.Close() })
	r := Request{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "tester",
		Identity: filepath.Join(dir, "key"), KnownHosts: filepath.Join(dir, "hosts")}
	private, client := key(t)
	block, err := ssh.MarshalPrivateKey(private, "")
	must(t, err)
	must(t, os.WriteFile(r.Identity, pem.EncodeToMemory(block), 0600))
	_, host := key(t)
	line := knownhosts.Line([]string{l.Addr().String()}, host.PublicKey())
	must(t, os.WriteFile(r.KnownHosts, []byte(line+"\n"), 0600))
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == "tester" && bytes.Equal(k.Marshal(), client.PublicKey().Marshal()) {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	cfg.AddHostKey(host)
	return r, l, private, cfg
}

func TestCheckHandshake(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"identity", "authenticated"}, {"agent", "authenticated"}, {"denied", "rejected"},
		{"none", "rejected"}, {"unknown", "unknown_host"}, {"changed", "mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, l, private, cfg := fixture(t)
			switch tc.name {
			case "agent":
				r.Identity = ""
				ring := agent.NewKeyring()
				must(t, ring.Add(agent.AddedKey{PrivateKey: private}))
				socket := filepath.Join(t.TempDir(), "sock")
				a, err := net.Listen("unix", socket)
				must(t, err)
				defer a.Close()
				t.Setenv("SSH_AUTH_SOCK", socket)
				go func() {
					if c, err := a.Accept(); err == nil {
						defer c.Close()
						agent.ServeAgent(ring, c)
					}
				}()
			case "denied":
				k, _ := key(t)
				block, err := ssh.MarshalPrivateKey(k, "")
				must(t, err)
				must(t, os.WriteFile(r.Identity, pem.EncodeToMemory(block), 0600))
			case "none":
				cfg.NoClientAuth = true
			case "unknown":
				must(t, os.Truncate(r.KnownHosts, 0))
			case "changed":
				_, other := key(t)
				cfg.AddHostKey(other)
			}
			before, err := os.ReadFile(r.KnownHosts)
			must(t, err)
			done := make(chan struct{})
			go func() {
				defer close(done)
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				server, channels, requests, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					if tc.want == "authenticated" {
						t.Error(err)
					}
					return
				}
				defer server.Close()
				for range channels {
					t.Error("unexpected channel")
				}
				for range requests {
					t.Error("unexpected global request")
				}
			}()
			got := Check(t.Context(), r)
			l.Close()
			<-done
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
			after, err := os.ReadFile(r.KnownHosts)
			must(t, err)
			if !bytes.Equal(before, after) {
				t.Error("known hosts changed")
			}
		})
	}
}

func TestCheckFailures(t *testing.T) {
	r, l, _, _ := fixture(t)
	l.Close()
	check := func(want string) {
		t.Helper()
		if got := Check(t.Context(), r); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	check("unreachable")
	r.Identity += ".missing"
	check("no_identity")
	r.Identity = ""
	check("no_identity")
	r.Host = "-oProxyCommand"
	check("invalid")
	r.Host = "127.0.0.1"
	r.KnownHosts = ""
	check("invalid")
}

func TestCheckInterrupted(t *testing.T) {
	for _, want := range []string{"timeout", "cancelled"} {
		t.Run(want, func(t *testing.T) {
			r, l, _, _ := fixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			result := make(chan string, 1)
			go func() { result <- Check(ctx, r) }()
			must(t, l.(*net.TCPListener).SetDeadline(time.Now().Add(2*time.Second)))
			c, err := l.Accept()
			must(t, err)
			defer c.Close()
			if want == "cancelled" {
				cancel()
			}
			if got := <-result; got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
			must(t, c.SetReadDeadline(time.Now().Add(time.Second)))
			_, err = io.Copy(io.Discard, c)
			must(t, err)
		})
	}
}

func TestValid(t *testing.T) {
	for _, host := range []string{"::1", "127.0.0.1", "app-1.example.test", "localhost"} {
		if !Valid(host, "user_1", 1) || !Valid(host, "user_1", 65535) {
			t.Errorf("rejected %q", host)
		}
	}
	for _, bad := range []string{"", "-o", "a@b", "a;b", "a\n", "a b", "a:b", "$(id)"} {
		if Valid(bad, "user", 22) || Valid("localhost", bad, 22) {
			t.Errorf("accepted %q", bad)
		}
	}
	if Valid("localhost", "user", 0) || Valid("localhost", "user", 65536) {
		t.Error("accepted invalid port")
	}
}
