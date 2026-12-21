package tui

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
)

type overviewBlock struct {
	id                 int
	title, action, key string
}

const overviewMaxRows = 7

var overviewBlocks = [...]overviewBlock{
	{1, "01 Repositories", "[N] Add", "n"},
	{2, "02 Resources", "[N] Add", "n"},
	{3, "03 Tasks", "[N] New", "n"},
	{4, "04 Recent events", "[7] History", "7"},
	{5, "Env", "[N] Add", "n"},
}

// History already has a link in its heading. Other long lists reserve
// the last row for opening the complete list.
func (b overviewBlock) itemCount(count int) int {
	if count > overviewMaxRows && b.id != 4 {
		return overviewMaxRows - 1
	}
	return min(count, overviewMaxRows)
}

func overviewHeights(counts [len(overviewBlocks)]int, focus, available int) [len(overviewBlocks)]int {
	var heights [len(overviewBlocks)]int
	// Reserve a heading and one content row per section, then give the
	// focused section priority and share remaining rows across the others.
	remaining := available - 2*len(heights)
	for i := range heights {
		heights[i] = 1
		if i+1 == focus {
			heights[i] = max(1, min(counts[i], overviewMaxRows, remaining+1))
			remaining -= heights[i] - 1
		}
	}
	for row := 2; row <= overviewMaxRows && remaining > 0; row++ {
		for i, count := range counts {
			if i+1 != focus && count >= row && remaining > 0 {
				heights[i]++
				remaining--
			}
		}
	}
	return heights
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
			a = append(a, e.selectionID())
		}
	case 5:
		for _, e := range p.Endpoints {
			a = append(a, e.ID)
		}
	}
	return a
}
func (b overviewBlock) header(count, w int) string {
	return pair(f("[g %d] %s · %d", b.id, i18n.T(b.title), count), i18n.T(b.action), w-6)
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
