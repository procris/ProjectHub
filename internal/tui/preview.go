package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/procris/ProjectHub/internal/i18n"
)

type previewReady struct {
	dialog *dialog
	cancel context.CancelFunc
	show   func()
	err    error
}

// Keep preview cancellation independent of the catalog scan. A late reply
// cannot replace a different wizard, even if it is on the same step.
func (m *Model) portfolioPreview(work func(context.Context) (func(), error)) tea.Cmd {
	parent := m.modal
	ctx, cancel := context.WithCancel(m.ctx)
	m.details(i18n.T("Scanning…"), i18n.T("Esc Cancel"))
	d := m.modal
	d.progress = true
	d.prev = parent
	d.cancel = func() tea.Cmd { cancel(); m.modal = parent; return nil }
	return func() tea.Msg {
		show, err := work(ctx)
		return previewReady{d, cancel, show, err}
	}
}
