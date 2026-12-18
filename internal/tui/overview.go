package tui

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
)

type overviewBlock struct {
	id                 int
	title, action, key string
	col, line, limit   int
	alwaysMore         bool
}

var overviewBlocks = []overviewBlock{
	{1, "01 Repositories", "[N] Add", "n", 0, 0, 3, false},
	{2, "02 Resources", "[N] Add", "n", 0, 1, 3, false},
	{3, "03 Tasks", "[N] New", "n", 1, 0, 3, true},
	{4, "04 Recent events", "[7] History", "7", 1, 1, 4, true},
	{5, "Env", "[N] Add", "n", 0, 2, 3, true},
}

func (b overviewBlock) ids(p *Project) []string {
	var a []string
	switch b.id {
	case 1:
		for _, r := range p.Active() {
			a = append(a, r.ID)
		}
	case 2:
		for _, r := range p.Docs() {
			a = append(a, r.ID)
		}
	case 3:
		for _, t := range p.Filter("") {
			a = append(a, t.ID)
		}
	case 4:
		for _, e := range feed(p, historyAll) {
			a = append(a, e.id)
		}
	case 5:
		for _, e := range p.Endpoints {
			a = append(a, e.ID)
		}
	}
	return a
}
func (b overviewBlock) header(count, w int) string {
	return pair(f("[Alt+%d] %s · %d", b.id, i18n.T(b.title), count), i18n.T(b.action), w-6)
}
func (m *Model) focusBlock(id int) {
	if id < 1 || id > len(overviewBlocks) {
		return
	}
	m.chord = false
	m.block = id
	m.row = 0
	if m.blockRows != nil {
		m.selected = m.blockRows[id]
		m.row = max(0, slices.Index(m.ids(), m.selected))
	}
}
