package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"slices"
	"strings"
)

func (m *Model) inBoard(status string) bool {
	return slices.Contains(Columns, status) && (m.boardFilter == "" || m.boardFilter == "all" || m.boardFilter == status)
}
func (m *Model) taskRows(p *Project) []Task {
	if m.board {
		return p.Filter(Columns[m.column])
	}
	return p.Filter(m.taskFilter)
}
func (m *Model) writeTask(t Task, delta int) tea.Cmd {
	app := m.app
	return m.async(func() error {
		if delta != 0 {
			return app.Reorder(t, delta)
		}
		return app.Save(&t)
	}, func() tea.Cmd {
		m.modal = nil
		m.deferred = nil
		m.focusTask = t.ID
		return m.scan()
	})
}
func (v *canvas) kanban(p *Project) {
	names := []string{i18n.T("Ideas"), i18n.T("To do"), label("doing"), label("review"), label("done")}
	n := 1
	if v.W >= 120 {
		n = 4
	}
	if v.W >= 160 {
		n = 5
	}
	for i, status := range Columns {
		names[i] = f("%s (%d)", names[i], len(p.Filter(status)))
		for n > 1 && width(names[i])+7 > v.w/n {
			n--
		}
	}
	if v.boardFilter != "" && v.boardFilter != "all" {
		n = 1
	}
	first := max(0, v.column-n+1)
	w := v.w / n
	if n == 1 {
		left, right := "", ""
		if first > 0 {
			left = "← " + names[first-1]
		}
		if first < 4 {
			right = names[first+1] + " →"
		}
		v.put(6, 0, pair(left, right, v.w))
	}
	for j := 0; j < n; j++ {
		col := first + j
		a := p.Filter(Columns[col])
		focus := col == v.column
		x := j * w
		v.put(7, x, fit(mark(focus)+names[col], w))
		if focus {
			v.focus(7, x, w)
		}
		size := max(1, (v.H-14)/6)
		start := 0
		if focus {
			start = window(v.row, len(a), size)
		}
		if len(a) == 0 {
			v.put(9, x, fit(i18n.T("No tasks"), w))
		}
		for i := start; i < min(start+size, len(a)); i++ {
			t := a[i]
			sel := focus && v.row == i
			lines := make([]string, 4)
			copy(lines, wrapped([]string{t.Title}, w-5))
			lines[2] = strings.Join(t.Repositories, ", ")
			lines[3] = t.Schedule(v.now)
			color := border
			if sel {
				color = accent
				v.status = t.ID + " · " + label(t.Status)
				v.put(v.H-6, 0, t.Title)
			}
			y := 8 + 6*(i-start)
			v.frame(x, y, w-1, mark(sel)+Short(t.ID)+" "+label(t.Priority), lines, color)
			if sel {
				v.focus(y, x, w-1)
				for k := range lines {
					v.focus(y+1+k, x+1, w-3)
				}
			}
		}
	}
	v.put(v.H-5, 0, i18n.T("Enter Details · E Edit · M Status / order · Shift+←→ Move"))
	v.help = i18n.T("A Agent") + "    " + i18n.T("K List    F Filter    N Create    Esc Back    ? Help")
}
