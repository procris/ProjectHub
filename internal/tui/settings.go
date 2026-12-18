package tui

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/application"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

var themeIDs = []string{"dark", "light", "mono"}

func (m *Model) applyAppearance() {
	m.theme = max(0, slices.Index(themeIDs, m.app.Config.Theme))
	m.list = m.app.Config.View == "list"
	for i := range m.stack {
		m.stack[i].list = m.list
	}
	m.top = 0
}

func (m *Model) settings() {
	cfg := m.app.Config
	themes := []string{i18n.T("Dark"), i18n.T("Light"), i18n.T("Monochrome")}
	views := []string{i18n.T("Grid"), i18n.T("List")}
	view := 0
	if cfg.View == "list" {
		view = 1
	}
	theme := max(0, slices.Index(themeIDs, cfg.Theme))
	copyModes := []string{i18n.T("Copy on release"), i18n.T("Manual copy (Ctrl+Y)")}
	copyMode := 0
	if cfg.ManualCopy {
		copyMode = 1
	}
	refresh := i18n.T("Off")
	if cfg.RefreshSeconds != 0 {
		refresh = f(i18n.T("%d seconds"), cfg.RefreshSeconds)
	}
	items := []string{
		i18n.T("Language packs") + " · " + i18n.Current().Name,
		i18n.T("Theme") + " · " + themes[theme],
		i18n.T("Catalog view") + " · " + views[view],
		i18n.T("Refresh interval") + " · " + refresh,
		i18n.T("Machine roots"), i18n.T("Diagnostics"),
		i18n.T("Notifications"),
		i18n.T("Document permissions"),
		i18n.T("Mouse selection") + " · " + copyModes[copyMode],
	}
	m.menu(i18n.T("Settings")+" · "+m.app.Machine, items, func(i int) tea.Cmd {
		parent := m.modal
		switch i {
		case 8:
			m.menu(i18n.T("Mouse selection"), copyModes, func(index int) tea.Cmd {
				cfg.ManualCopy = index == 1
				return m.saveSettings(cfg)
			})
			m.modal.idx = copyMode
		case 7:
			m.permissions()
			m.modal.prev = parent
			return nil
		case 6:
			n := cfg.Notifications
			snooze := ""
			if !n.SnoozeUntil.IsZero() {
				snooze = n.SnoozeUntil.Format(time.RFC3339)
			}
			m.form(i18n.T("Notifications"), []string{i18n.T("Desktop (true/false)"), i18n.T("Mute in-app alerts (true/false)"), i18n.T("Targets, comma separated"), i18n.T("Snooze until RFC3339"), i18n.T("Quiet start hour"), i18n.T("Quiet end hour"), i18n.T("Repeat hours (0 = never)")}, []string{strconv.FormatBool(n.Desktop), strconv.FormatBool(n.MuteInApp), n.Targets, snooze, strconv.Itoa(n.QuietStart), strconv.Itoa(n.QuietEnd), strconv.Itoa(n.RepeatHours)}, func(s []string) tea.Cmd {
				var err error
				if n.Desktop, err = strconv.ParseBool(s[0]); err != nil {
					return m.bad(err)
				}
				if n.MuteInApp, err = strconv.ParseBool(s[1]); err != nil {
					return m.bad(err)
				}
				n.Targets = s[2]
				n.SnoozeUntil = time.Time{}
				if s[3] != "" {
					if n.SnoozeUntil, err = time.Parse(time.RFC3339, s[3]); err != nil {
						return m.bad(err)
					}
				}
				for i, v := range []*int{&n.QuietStart, &n.QuietEnd, &n.RepeatHours} {
					if *v, err = strconv.Atoi(s[4+i]); err != nil {
						return m.bad(err)
					}
				}
				cfg.Notifications = n
				return m.saveSettings(cfg)
			})
		case 0:
			m.languages(parent)
		case 1:
			m.menu(i18n.T("Theme"), themes, func(index int) tea.Cmd {
				cfg.Theme = themeIDs[index]
				return m.saveSettings(cfg)
			})
			m.modal.idx = theme
		case 2:
			m.menu(i18n.T("Catalog view"), views, func(index int) tea.Cmd {
				cfg.View = []string{"grid", "list"}[index]
				return m.saveSettings(cfg)
			})
			m.modal.idx = view
		case 3:
			m.form(i18n.T("Refresh interval"), []string{i18n.T("Seconds (0 = off, 5–86400)")}, []string{strconv.Itoa(cfg.RefreshSeconds)}, func(s []string) tea.Cmd {
				seconds, err := strconv.Atoi(strings.TrimSpace(s[0]))
				if err != nil || seconds != 0 && (seconds < 5 || seconds > 86400) {
					return m.bad(errors.New(i18n.T("Seconds (0 = off, 5–86400)")))
				}
				cfg.RefreshSeconds = seconds
				return m.saveSettings(cfg)
			})
		case 4:
			m.editRoots()
		case 5:
			lines := []string{m.app.Home, i18n.T("Machine: ") + m.app.Machine}
			lines = append(lines, m.app.ConfigProblems...)
			lines = append(lines, m.C.Diagnostics...)
			for _, r := range reasons(m.C) {
				lines = append(lines, r.Message+" · "+r.Action)
			}
			m.details(i18n.T("Diagnostics"), lines...)
		}
		m.modal.prev = parent
		return nil
	})
}

func (m *Model) languages(parent *dialog) {
	var items []string
	selected := 0
	for i, p := range m.app.Packs {
		if p.Code == i18n.Current().Code {
			selected = i
		}
		items = append(items, p.Name+" ("+p.Code+")")
	}
	items = append(items, i18n.T("Install from file"), i18n.T("Reload packs"), i18n.T("Language pack folder"))
	m.menu(i18n.T("Language packs"), items, func(i int) tea.Cmd {
		switch i - len(m.app.Packs) {
		case 0:
			old := m.modal
			m.form(i18n.T("Install from file"), []string{i18n.T("Absolute path to a .yaml language pack")}, []string{""}, func(s []string) tea.Cmd {
				return m.reloadPacks(strings.TrimSpace(s[0]), true)
			})
			m.modal.prev = old
		case 1:
			return m.reloadPacks("", false)
		case 2:
			old := m.modal
			m.details(i18n.T("Language pack folder"), filepath.Join(m.app.Home, "languages"), i18n.T("Copy a pack here and select Reload packs."))
			m.modal.prev = old
		default:
			cfg := m.app.Config
			cfg.Language = m.app.Packs[i].Code
			return m.saveSettings(cfg)
		}
		return nil
	})
	m.modal.prev = parent
	m.modal.idx = selected
}

func (m *Model) reloadPacks(path string, install bool) tea.Cmd {
	app := m.app
	return m.async(func() error {
		if install {
			if err := i18n.Install(app.Home, path); err != nil {
				return err
			}
		}
		app.LoadConfig()
		return nil
	}, func() tea.Cmd {
		cmd := m.applySettings(app)
		m.settings()
		m.languages(m.modal)
		if len(m.app.ConfigProblems) > 0 {
			m.modal.err = m.app.ConfigProblems[0]
		} else {
			m.modal.hint = i18n.T("Packs reloaded. Select a language to use it.")
		}
		return cmd
	})
}

func (m *Model) saveSettings(cfg domain.Settings) tea.Cmd {
	app := m.app
	return m.async(func() error {
		if err := app.Save(&cfg); err != nil {
			return err
		}
		app.LoadConfig()
		return nil
	}, func() tea.Cmd {
		m.modal = nil
		cmd := m.applySettings(app)
		return tea.Batch(m.notify(i18n.T("Saved")), cmd)
	})
}

func (m *Model) applySettings(app application.App) tea.Cmd {
	old := m.app.Config
	m.app = app
	m.app.ApplyLanguage()
	m.deferred = nil
	if old.Theme != app.Config.Theme || old.View != app.Config.View {
		m.applyAppearance()
	}
	for _, p := range m.C.Projects {
		p.Explain()
		p.Reminders(m.now)
		p.CommandReasons()
	}
	if old.RefreshSeconds != app.Config.RefreshSeconds {
		return tea.Batch(m.timer(), m.scan())
	}
	return m.scan()
}
