// Package sshcheck performs one explicitly requested SSH authentication check.
package sshcheck

import (
	"context"
	"errors"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Request struct {
	Host, User, Identity, KnownHosts string
	Port                             int
}

var (
	username = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	label    = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

// Valid accepts bare IP literals or DNS names and a simple SSH username.
func Valid(host, user string, port int) bool {
	if port < 1 || port > 65535 || !username.MatchString(user) {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 {
		return false
	}
	for part := range strings.SplitSeq(host, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}

// Check uses only the selected identity, or SSH_AUTH_SOCK when Identity is empty.
// It returns a machine code without exposing endpoint or key details.
func Check(ctx context.Context, r Request) string {
	if !Valid(r.Host, r.User, r.Port) || r.KnownHosts == "" {
		return "invalid"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return outcome(ctx, nil, "")
	}
	if !regular(r.KnownHosts) {
		return "unknown_host"
	}
	verify, err := knownhosts.New(r.KnownHosts)
	if err != nil {
		return "invalid"
	}

	var keys []ssh.Signer
	if r.Identity == "" {
		socket := os.Getenv("SSH_AUTH_SOCK")
		if socket == "" {
			return "no_identity"
		}
		conn, err := dial(ctx, "unix", socket)
		if err != nil {
			return outcome(ctx, err, "no_identity")
		}
		defer conn.Close()
		keys, err = agent.NewClient(conn).Signers()
		if err != nil || len(keys) == 0 {
			return outcome(ctx, err, "no_identity")
		}
	} else {
		if !regular(r.Identity) {
			return "no_identity"
		}
		data, err := os.ReadFile(r.Identity)
		if err != nil {
			return "no_identity"
		}
		key, err := ssh.ParsePrivateKey(data)
		if err != nil {
			return "no_identity"
		}
		keys = []ssh.Signer{key}
	}

	addr := net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return outcome(ctx, err, "unreachable")
	}
	defer conn.Close()
	// SSH always tries "none" first. Its success proves no key authentication.
	authStarted := false
	config := &ssh.ClientConfig{
		User:            r.User,
		HostKeyCallback: verify,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(keys...)},
		AuthCallback: func(*ssh.ClientAuthContext) (ssh.AuthMethod, error) {
			authStarted = true
			return nil, nil
		},
	}
	client, _, _, err := ssh.NewClientConn(conn, addr, config)
	if err == nil {
		client.Close()
		if authStarted {
			return outcome(ctx, nil, "authenticated")
		}
		return outcome(ctx, nil, "rejected")
	}
	var keyErr *knownhosts.KeyError
	var revoked *knownhosts.RevokedError
	switch {
	case errors.As(err, &keyErr):
		if len(keyErr.Want) == 0 {
			return "unknown_host"
		}
		return "mismatch"
	case errors.As(err, &revoked):
		return "mismatch"
	case authStarted:
		return outcome(ctx, err, "rejected")
	default:
		return outcome(ctx, err, "unreachable")
	}
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	conn, err := new(net.Dialer).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close() })
	return conn, nil
}

func outcome(ctx context.Context, err error, fallback string) string {
	var netErr net.Error
	switch {
	case ctx.Err() == context.Canceled:
		return "cancelled"
	case ctx.Err() == context.DeadlineExceeded || errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	default:
		return fallback
	}
}
