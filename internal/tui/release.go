package tui

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
)

func releaseFact(r Repo) string {
	if r.Last.SHA == "" {
		return i18n.T("D Diagnose repository path")
	}
	return Short(r.Last.SHA) + " · " + r.Last.Released.Local().Format(time.RFC3339) + " · " + r.Last.Version
}

type releaseSession struct {
	*Model
	project *Project
	repo    Repo
	draft   *dialog
}

func releaseVersion(r Repo) string {
	version := strings.TrimSpace(r.Last.Version)
	numeric := strings.TrimPrefix(version, "v")
	next, err := command.NextPatch(numeric)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(version, numeric) + next
}

func (s *releaseSession) chooseStream(r Repo) {
	d := s.draft
	version := &d.fields[1]
	if version.input.Value() == version.baseline {
		version.initial = releaseVersion(r)
		version.input.SetValue(version.initial)
		version.baseline = version.input.Value()
	}
	s.repo, s.modal = r, d
	d.err = ""
	s.describeDraft()
}

func releaseTarget(r Repo) string {
	// A component may use the same target for multiple criteria.
	if len(r.Components) > 0 {
		return r.Release.Target + " · " + r.Release.Criterion
	}
	return r.Release.Target
}

func (s *releaseSession) describeDraft() {
	r := s.repo
	d := s.draft
	d.title = i18n.T("Release · ") + r.Title + " · " + r.Component.ID + " · " + r.Release.Criterion
	d.hint = i18n.T("Ctrl+G Tip · Ctrl+D Diagnose · Ctrl+R Refresh / stream") + " · " + r.Local()
	field := &d.fields[0]
	field.input.SetValue(releaseTarget(r))
	field.options = nil
	streams := map[string]Repo{}
	for _, row := range tracked(s.project) {
		if row.ID != r.ID || DefaultComponent(row.Component.ID) != DefaultComponent(r.Component.ID) {
			continue
		}
		key := releaseTarget(row)
		streams[key] = row
		option := choice{id: key, caption: key}
		if len(row.Components) == 0 {
			option.help = i18n.T("Set the target and criterion in Overview → g 1 → E. For desktop builds, use package.")
		}
		field.options = append(field.options, option)
	}
	if len(field.options) == 0 {
		field.options = []choice{{caption: i18n.T("Select release stream"), disabled: i18n.T("Release stream changed · Ctrl+R to reselect")}}
	}
	d.changed = func(i int) tea.Cmd {
		if i == 0 {
			s.chooseStream(streams[field.input.Value()])
		}
		return nil
	}
}

// Keep the editor alive while replacing the snapshot, including its machine
// roots. A scan already in flight must not replace the reviewed binding.
func (s *releaseSession) refresh(prepare func(*Project, map[string]string) error, next func() tea.Cmd) tea.Cmd {
	if s.cancelScan != nil {
		s.cancelScan()
	}
	s.generation++
	s.busy, s.queued, s.deferred = true, false, nil
	app, id := s.app, s.project.ID
	var c Catalog
	var p *Project
	var err error
	return s.async(func() error {
		c = app.Scan(s.ctx, "")
		p = c.Find(id)
		if p != nil && prepare != nil {
			err = prepare(p, c.Machine.Roots)
		}
		return nil
	}, func() tea.Cmd {
		s.busy = false
		if p == nil {
			return s.bad(errors.New(i18n.T("Project not found")))
		}
		s.remember()
		s.C, s.project = c, p
		s.invalidateIndex()
		s.restore()
		old := s.repo
		s.repo = Repo{ID: old.ID, Component: old.Component, Release: old.Release}
		if base := p.Repo(old.ID); base != nil {
			s.repo = *base
			s.repo.Component = old.Component
			s.repo.Release.Target, s.repo.Release.Criterion = old.Release.Target, old.Release.Criterion
			for _, r := range tracked(p) {
				if r.ID == old.ID && r.Component.ID == old.Component.ID && r.Release.Target == old.Release.Target && r.Release.Criterion == old.Release.Criterion {
					s.repo = r
					break
				}
			}
		}
		if s.draft != nil {
			s.describeDraft()
		}
		if err != nil {
			return s.bad(err)
		}
		return next()
	})
}

// Targets for one repository/component are already selectable in the form.
func singleReleaseComponent(rows []Repo) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows[1:] {
		if row.ID != rows[0].ID || DefaultComponent(row.Component.ID) != DefaultComponent(rows[0].Component.ID) {
			return false
		}
	}
	return true
}

func (s *releaseSession) selectStream() tea.Cmd {
	rows := tracked(s.project)
	if len(rows) == 0 {
		return s.bad(errors.New(i18n.T("Tracking off · Ctrl+D → E Edit repository")))
	}
	if singleReleaseComponent(rows) {
		selected := rows[0]
		for _, row := range rows {
			if row.Stream(s.project.ID) == s.repo.Stream(s.project.ID) {
				selected = row
				break
			}
		}
		s.chooseStream(selected)
		return nil
	}
	var labels []string
	for _, r := range rows {
		labels = append(labels, r.Title+" · "+r.Component.ID+" · "+r.Release.Target+" · "+r.Release.Criterion+" · "+r.Ref+" · "+r.ID)
	}
	s.menu(i18n.T("Select release stream"), labels, func(i int) tea.Cmd {
		s.chooseStream(rows[i])
		return nil
	})
	s.modal.prev = s.draft
	return nil
}

func (m *Model) diagnoseRepo(p *Project, r Repo) {
	s := &releaseSession{Model: m, project: p, repo: r}
	prev := m.modal
	s.diagnose()
	m.modal.prev = prev
}

func (s *releaseSession) diagnose() {
	r := s.repo
	report := platform.Diagnose(r.Path, s.C.Machine.Roots)
	lines := []string{
		r.ID + " · " + r.Component.ID + " · " + r.Release.Target + " · " + r.Release.Criterion,
		r.Ref + " · " + r.Tip,
		f("%s: %q", i18n.T("Configured path"), report.Raw),
		f("%s: %q", i18n.T("Root"), report.Root),
		f("%s: %q", i18n.T("Candidate"), report.Candidate),
	}
	if report.Err != nil {
		lines = append(lines, report.Operation+" · "+report.Category+" · "+f("%q", report.Failed), Safe(report.Err.Error()), report.Suggestion)
	} else {
		lines = append(lines, f("%s: %q", i18n.T("Visible to this process"), report.Resolved))
	}
	lines = append(lines, f("%s: %q · HEAD %s %s", i18n.T("Last scanned working tree"), r.Dir, r.Branch, r.Head), r.Problem)
	if s.draft != nil && s.draft.err != "" {
		lines = append(lines, s.draft.err)
	}
	s.details(i18n.T("Diagnose repository path"), lines...)
	s.modal.prev = s.draft
	s.modal.hint = i18n.T("E Edit path · M Machine roots · R Recheck · C Copy redacted")
	s.modal.actions = map[string]func() tea.Cmd{
		"c": func() tea.Cmd { return s.copyText(report.Redacted(r.ID)) },
		"r": func() tea.Cmd { return s.refresh(nil, func() tea.Cmd { s.diagnose(); return nil }) },
		"e": func() tea.Cmd {
			base := s.project.Repo(r.ID)
			if base == nil {
				return s.bad(errors.New(i18n.T("Repository not found")))
			}
			s.repair(func() { s.editRepo(s.project, base); s.modal.focus(1) })
			return nil
		},
		"m": func() tea.Cmd { s.repair(s.editRoots); return nil },
	}
}

// Reuse the normal validated editors. Replace only the successful write's
// navigation so repair never closes the draft or resumes a confirmation.
func (s *releaseSession) repair(open func()) {
	prev := s.modal
	open()
	d := s.modal
	d.prev = prev
	save := d.save
	d.save = func(values []string) tea.Cmd {
		cmd := save(values)
		if cmd == nil {
			return nil
		}
		return func() tea.Msg {
			res := cmd().(result)
			res.after = func() tea.Cmd {
				s.modal = prev
				return s.refresh(nil, func() tea.Cmd {
					if s.draft == nil {
						s.diagnose()
					} else {
						s.modal = s.draft
						s.draft.err = ""
					}
					return nil
				})
			}
			return res
		}
	}
}
