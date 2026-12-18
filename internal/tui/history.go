package tui

import (
	"github.com/procris/ProjectHub/internal/application"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

func (m *Model) event(p *Project) {
	a := feed(p, m.source)
	if m.row >= len(a) {
		return
	}
	e := a[m.row]
	switch e.source {
	case "BATCH":
		m.batchDetail(e.id)
	case string(historyLinks):
		m.openRelationship(p, e.detail)
	case "COMMAND":
		m.showCommand(e.id)
	case "RUN":
		for _, r := range p.Runs {
			if r.ID == e.id {
				m.showRun(p, r, false)
				break
			}
		}
	case "DECISION":
		m.showDecision(p, e.id)
	case "GIT":
		m.gitDetail(e.obj, e.detail, e.msg, e.branch, e.at.Local().String())
	case "TASK":
		for _, t := range p.Tasks {
			if t.ID == e.id {
				m.taskDetail(p, t)
			}
		}
	case "RELEASE":
		for _, v := range p.Campaigns {
			if v.Plan.ID == e.detail {
				m.openDelivery(p, e.detail, e.branch)
				return
			}
		}
		for _, v := range p.Events {
			if v.ID == e.id {
				m.details(i18n.T("Release record"), application.Describe(v))
			}
		}
	}
}
