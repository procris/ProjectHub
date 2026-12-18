package tui

import (
	. "github.com/procris/ProjectHub/internal/domain"
)

func (m *Model) jump(r Reason) {
	if id, ok := r.Facts["batch_id"].(string); ok {
		m.batchDetail(id)
		return
	}
	if r.Project == "" && r.Task != "" {
		m.workspaceTasks(r.Task)
		return
	}
	if id, ok := r.Facts["link_id"].(string); ok {
		if p := m.C.Find(r.Project); p != nil {
			m.openRelationship(p, id)
		}
		return
	}
	if p := m.C.Find(r.Project); p != nil {
		if id, ok := r.Facts["campaign_id"].(string); ok {
			item, _ := r.Facts["item_id"].(string)
			m.openDelivery(p, id, item)
			return
		}
		if id, ok := r.Facts["job_id"].(string); ok {
			m.openDelivery(p, "", id)
			return
		}
	}
	if id, ok := r.Facts["run_id"].(string); ok {
		m.showCommand(id)
		return
	}
	p := m.C.Find(r.Project)
	if p == nil {
		return
	}
	if r.Task != "" {
		if t := p.Task(r.Task); t != nil {
			m.goPage(p, "3", 0)
			m.taskFilter = "all"
			m.selected = t.ID
			m.restore()
			m.taskDetail(p, *t)
		}
		return
	}
	if r.Resource != "" {
		m.goPage(p, "1", 0)
		m.block = 2
		m.object(p, 2, r.Resource, false)
		return
	}
	if r.Code != "WORKTREE_DIRTY" {
		for i, q := range tracked(p) {
			if q.ID == r.Repo && (r.Facts["component_id"] == nil || r.Facts["component_id"] == DefaultComponent(q.Component.ID) && r.Facts["target"] == q.Release.Target && r.Facts["criterion"] == q.Release.Criterion) {
				m.goPage(p, "2", i)
				return
			}
		}
	}
	m.goPage(p, "1", 0)
	m.block = 1
	m.object(p, 1, r.Repo, false)
}
