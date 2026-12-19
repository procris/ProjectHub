package tui

import (
	tea "charm.land/bubbletea/v2"
	. "github.com/procris/ProjectHub/internal/domain"
)

func (m *Model) catalogKey(k string) tea.Cmd {
	ps := m.visible()
	switch k {
	case "u":
		return m.resume()
	case "x":
		return m.builtin("open catalog actions", nil)
	case "w":
		m.why()
		return nil
	case "q", "ctrl+c":
		return m.builtin("quit", nil)
	case "r":
		return m.builtin("refresh catalog", nil)
	case "/":
		return m.builtin("search projects", nil)
	case "f":
		return m.builtin("filter projects", nil)
	case "n":
		return m.builtin("create project", nil)
	case "b":
		return m.builtin("create workspace command", nil)
	case "j":
		return m.builtin("create starter", nil)
	case "e", "enter":
		if m.row < len(ps) {
			if k == "e" {
				return m.builtin("edit project", ps[m.row])
			} else {
				return m.builtin("open project", ps[m.row])
			}
		}
	}
	return nil
}
func (m *Model) projectKey(p *Project, k string) tea.Cmd {
	if m.page == "6" {
		return m.commandKey(p, k)
	}
	switch m.page {
	case "5":
		return m.relationshipKey(p, k)
	case "1":
		if m.block == 5 {
			switch {
			case k == "n" || k == "enter" && len(p.Endpoints) == 0:
				m.editEnv(p, nil)
			case k == "enter" && m.row >= min(overviewBlocks[4].limit, len(p.Endpoints)):
				m.envList(p)
			case k == "enter":
				m.envDetail(p, p.Endpoints[m.row])
			case k == "e" && m.row < min(overviewBlocks[4].limit, len(p.Endpoints)):
				m.editEnv(p, &p.Endpoints[m.row])
			}
			return nil
		}
		if k == "u" {
			return m.resume()
		}
		a := m.ids()
		id := ""
		if m.row < len(a) {
			id = a[m.row]
		}
		if k == "n" || k == "enter" && (id == "" || m.block == 3 && len(p.Filter("")) == 0 && m.row == 0) {
			switch m.block {
			case 1:
				m.editRepo(p, nil)
			case 2:
				m.editDoc(p, nil)
			case 3:
				m.editTask(p, nil)
			}
			return nil
		}
		if k == "enter" && id == "more" {
			switch m.block {
			case 1, 2:
				m.objects(p, m.block)
			case 3:
				m.goPage(p, "3", 0)
			case 4:
				m.goPage(p, "7", 0)
			}
			return nil
		}
		if k == "enter" || k == "e" {
			switch m.block {
			case 0:
				if len(p.Reasons) > 0 {
					m.jump(p.Reasons[0])
				}
			case 1, 2:
				m.object(p, m.block, id, k == "e")
			case 3:
				if m.row < len(p.Filter("")) {
					t := p.Filter("")[m.row]
					if k == "e" {
						m.editTask(p, &t)
					} else {
						m.taskDetail(p, t)
					}
				}
			case 4:
				m.goPage(p, "7", m.row)
				m.event(p)
			}
		}
	case "2":
		if handled, cmd := m.deliveryKey(p, k); handled {
			return cmd
		}
		if k == "h" {
			m.releaseHistory(p)
			return nil
		}
		a := m.deliveryRows(p)
		if m.row < len(a) {
			r := a[m.row].repo
			switch k {
			case "d":
				m.diagnoseRepo(p, r)
			case "r":
				m.release(p, r)
			case "enter":
				m.repoDetail(p, r)
			}
		}
	case "3":
		if k == "n" {
			return m.builtin("create task", p)
		} else if k == "f" {
			m.filterDialog(true)
		} else if a := m.taskRows(p); m.row < len(a) {
			t := a[m.row]
			switch k {
			case "a":
				m.handoff(p, &t)
			case "enter":
				m.taskDetail(p, t)
			case "e":
				m.editTask(p, &t)
			case "m":
				m.statusDialog(p, t)
			}
		}
	case "7":
		if k == "n" && m.source == historyDecisions {
			m.newDecision(p, "", "")
		}
		if k == "enter" {
			m.event(p)
		}
	}
	return nil
}
