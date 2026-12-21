package tui

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/sshcheck"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

var envStates = map[string]string{
	"": "Not checked", "stale": "Stale", "authenticated": "Key authentication succeeded",
	"rejected": "Authentication rejected", "no_identity": "No usable identity",
	"unknown_host": "Unknown host key", "mismatch": "Host key mismatch", "timeout": "Timeout",
	"unreachable": "Unreachable", "cancelled": "Cancelled", "invalid": "Invalid endpoint",
}

func (m *Model) envLine(e Environment) string {
	addr := e.Host
	if e.Port != 22 {
		addr = net.JoinHostPort(addr, strconv.Itoa(e.Port))
	}
	status := i18n.T(envStates[e.Local.State])
	if !e.Local.Checked.IsZero() {
		age := max(time.Duration(0), m.now.Sub(e.Local.Checked))
		status += " · " + age.Truncate(time.Second).String()
	}
	if !e.Active {
		status = i18n.T("Archived") + " · " + status
	}
	return e.Title + " · " + e.User + "@" + addr + " · " + status
}

func (m *Model) editEnv(p *Project, old *Environment) {
	e := Environment{Doc: markdown.Fresh("environment"), Project: p.ID, Active: true, Port: 22}
	if old != nil {
		e = *old
	}
	parent := m.modal
	m.form("Env · "+e.ID, []string{i18n.T("Name"), i18n.T("Host"), i18n.T("Port"), i18n.T("User"), i18n.T("Repository"), i18n.T("Component"), i18n.T("Target"), "*" + i18n.T("Markdown notes · no secrets")},
		[]string{e.Title, e.Host, strconv.Itoa(e.Port), e.User, e.Repo, e.Component, e.Target, e.Body}, func(v []string) tea.Cmd {
			e.Title, e.Host, e.User = v[0], v[1], v[3]
			e.Port, _ = strconv.Atoi(v[2])
			e.Repo, e.Component, e.Target, e.Body = v[4], v[5], v[6], v[7]
			if !e.Valid() || !e.Linked(p) {
				return m.bad(errors.New("Check endpoint fields, references and notes"))
			}
			return m.write(func() error { return m.app.SaveEnvironment(e) })
		})
	d := m.modal
	d.prev = parent
	d.hint = i18n.T("Host and username are private infrastructure metadata. Never include secrets.")
	repos := []string{""}
	for _, r := range p.Repos {
		repos = append(repos, r.ID)
	}
	d.choices(4, repos...)
	d.changed = func(i int) tea.Cmd {
		if i == 4 {
			d.fields[5].input.Reset()
		}
		if i == 4 || i == 5 {
			d.fields[6].input.Reset()
		}
		components, targets := []string{""}, []string{""}
		if r := p.Repo(d.fields[4].input.Value()); r != nil {
			if len(r.Components) == 0 {
				components = append(components, "default")
				if ID(r.Release.Target) {
					targets = append(targets, r.Release.Target)
				}
			}
			selected := d.fields[5].input.Value()
			for _, c := range r.Components {
				components = append(components, c.ID)
				if selected != "" && c.ID != selected {
					continue
				}
				for _, t := range c.Targets {
					if !slices.Contains(targets, t.ID) {
						targets = append(targets, t.ID)
					}
				}
			}
		}
		d.choices(5, components...)
		d.choices(6, targets...)
		return nil
	}
	d.changed(-1)
}

func (m *Model) envList(p *Project) {
	lines := []string{i18n.T("Add endpoint")}
	for _, e := range p.Endpoints {
		lines = append(lines, m.envLine(e))
	}
	m.menu("Env", lines, func(i int) tea.Cmd {
		if i == 0 {
			m.editEnv(p, nil)
		} else {
			m.envDetail(p, p.Endpoints[i-1])
		}
		return nil
	})
}

func envDescription(e Environment) string {
	lines := []string{e.ID, e.Repo + " / " + e.Component + " / " + e.Target}
	if !e.Local.Checked.IsZero() {
		lines = append(lines, e.Local.Checked.Local().Format(time.RFC3339))
	}
	switch e.Local.State {
	case "unknown_host", "mismatch":
		lines = append(lines, i18n.T("Verify the fingerprint with the administrator before updating known_hosts manually."))
	case "authenticated":
		lines = append(lines, i18n.T("Public-key authentication only. Deployment, sudo and key location are unverified."))
	case "rejected":
		lines = append(lines, i18n.T("Rejection does not prove a key is absent."))
	}
	return strings.Join(append(lines, e.Body), "\n")
}

func (m *Model) envDetail(p *Project, e Environment) {
	parent := m.modal
	lines := []string{i18n.T("Details")}
	if e.Active {
		lines = append(lines, i18n.T("Edit"), i18n.T("Check SSH"), i18n.T("Archive"))
	}
	m.menu("Env · "+e.Title, lines, func(i int) tea.Cmd {
		switch i {
		case 0:
			prev := m.modal
			m.details("Env", m.envLine(e), envDescription(e))
			m.modal.prev = prev
		case 1:
			m.editEnv(p, &e)
		case 2:
			m.envPrompt(e, sshcheck.Check)
		case 3:
			m.confirm(i18n.T("Archive endpoint?"), m.envLine(e), func() tea.Cmd {
				archived := e
				archived.Active = false
				return m.write(func() error { return m.app.SaveEnvironment(archived) })
			})
		}
		return nil
	})
	m.modal.prev = parent
	m.modal.describe = func(int) string { return m.envLine(e) + "\n" + envDescription(e) }
}

type envTransport func(context.Context, sshcheck.Request) string

func (m *Model) envPrompt(e Environment, check envTransport) {
	parent := m.modal
	m.form(i18n.T("Check SSH"), []string{i18n.T("Local identity · absolute path or blank for SSH agent")}, []string{e.Local.Identity}, func(v []string) tea.Cmd {
		home, err := os.UserHomeDir()
		if err != nil {
			return m.bad(err)
		}
		source := v[0]
		if source == "" {
			source = "SSH agent"
		} else if !filepath.IsAbs(source) || Safe(source) != source {
			return m.bad(errors.New("Expected an absolute local path"))
		}
		req := sshcheck.Request{User: e.User, Host: e.Host, Port: e.Port, Identity: v[0], KnownHosts: filepath.Join(home, ".ssh", "known_hosts")}
		preview := e.User + "@" + net.JoinHostPort(e.Host, strconv.Itoa(e.Port)) + "\n" + source + "\n" + req.KnownHosts
		m.confirm(i18n.T("Check SSH")+"?", preview, func() tea.Cmd {
			ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
			m.details(i18n.T("Checking"), preview, i18n.T("Esc · Cancel"))
			screen := m.modal
			screen.progress = true
			screen.cancel = func() tea.Cmd { cancel(); return nil }
			store := m.app.Store
			return func() tea.Msg {
				defer cancel()
				state := check(ctx, req)
				switch ctx.Err() {
				case context.Canceled:
					state = "cancelled"
				case context.DeadlineExceeded:
					state = "timeout"
				}
				err := store.SaveEnvCheck(e, req.Identity, state)
				return result{nil, func() tea.Cmd {
					if m.modal == screen {
						e.Local.State = state
						e.Local.Checked = m.stamp()
						m.details(i18n.T("Check SSH"), m.envLine(e), envDescription(e))
						if err != nil {
							m.bad(err)
						}
					}
					m.deferred = nil
					return m.scan()
				}}
			}
		})
		return nil
	})
	m.modal.prev = parent
	m.modal.review = true
}
