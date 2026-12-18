package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"example.com/projecthub/internal/application"
	. "example.com/projecthub/internal/domain"
	"example.com/projecthub/internal/storage/markdown"
	"slices"
	"sort"
	"strings"
	"time"
)

func csv(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}
func (m *Model) bad(e error) tea.Cmd { m.modal.err = Safe(e.Error()); return nil }
func (m *Model) stamp() time.Time {
	if m.demo {
		return m.now.UTC()
	}
	return time.Now().UTC()
}
func (m *Model) save(d Doc, value any) tea.Cmd {
	if err := Validate(d, value); err != nil {
		return m.bad(err)
	}
	if !m.demo {
		return m.write(func() error { return m.app.Save(value) })
	}
	switch v := value.(type) {
	case *Machine:
		m.C.Machine = *v
	case *Project:
		if p := m.C.Find(v.ID); p != nil {
			*p = *v
		} else {
			m.C.Projects = append(m.C.Projects, v)
		}
		v.Explain()
	case *Task:
		p := m.C.Find(v.Project)
		if e := markdown.Links(p, *v); e != nil {
			return m.bad(e)
		}
		i := slices.IndexFunc(p.Tasks, func(t Task) bool { return v.ID == t.ID })
		if i < 0 {
			p.Tasks = append(p.Tasks, *v)
		} else {
			p.Tasks[i] = *v
		}
	}
	m.modal = nil
	m.restore()
	return nil
}
func (m *Model) settings() {
	m.menu("Настройки · "+m.C.Machine.ID, []string{"Корни машины", "Диагностика"}, func(i int) tea.Cmd {
		if i == 1 {
			lines := []string{m.app.Home, "Машина: " + m.app.Machine}
			lines = append(lines, m.C.Diagnostics...)
			for _, r := range reasons(m.C) {
				lines = append(lines, r.Message+" · "+r.Action)
			}
			m.details("Диагностика", lines...)
			return nil
		}
		machine := m.C.Machine
		var a []string
		for k, v := range machine.Roots {
			a = append(a, k+"="+v)
		}
		sort.Strings(a)
		m.form("Корни машины "+machine.ID, []string{"*ID=абсолютный путь, по одному на строку"}, []string{strings.Join(a, "\n")}, func(s []string) tea.Cmd {
			machine.Roots = map[string]string{}
			for _, line := range strings.Split(s[0], "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				k, path, ok := strings.Cut(line, "=")
				if !ok || machine.Roots[k] != "" {
					return m.bad(errors.New("ожидается уникальный ID=путь"))
				}
				machine.Roots[k] = path
			}
			return m.save(machine.Doc, &machine)
		})
		return nil
	})
}
func (m *Model) editProject(old *Project) {
	p := Project{Stage: "active"}
	p.Doc = markdown.Fresh("project")
	p.Created = m.stamp()
	if old != nil {
		p = *old
	}
	m.form("Проект · "+p.ID, []string{"Название", "Этап: idea research active paused maintenance archived", "Теги через запятую", "Следующий шаг", "*Описание Markdown"}, []string{p.Title, p.Stage, strings.Join(p.Tags, ", "), p.Next, p.Body}, func(s []string) tea.Cmd {
		p.Title = s[0]
		p.Stage = s[1]
		p.Tags = csv(s[2])
		p.Next = s[3]
		p.Body = s[4]
		p.Updated = m.stamp()
		return m.save(p.Doc, &p)
	})
}
func clone(p *Project) Project {
	q := *p
	q.Repos = slices.Clone(p.Repos)
	q.Resources = slices.Clone(p.Resources)
	return q
}
func (m *Model) editRepo(p *Project, old *Repo) {
	r := Repo{ID: markdown.Fresh("repo").ID, Ref: "refs/heads/main", Release: Policy{Target: "production", Criterion: "deploy"}}
	enabled := ""
	if old != nil {
		r = *old
		enabled = "no"
		if r.Release.Enabled {
			enabled = "yes"
		}
	}
	m.form("Репозиторий · "+r.ID, []string{"Название", "Путь: root:// или абсолютный", "Локальная ветка refs/heads/...", "Контроль выпуска: yes / no", "Цель", "Критерий: deploy package tag", "Пока не выпускали: never · иначе оставьте пустым"}, []string{r.Title, r.Path, r.Ref, enabled, r.Release.Target, r.Release.Criterion, r.Release.Initial}, func(s []string) tea.Cmd {
		if s[3] != "yes" && s[3] != "no" {
			return m.bad(errors.New("укажите контроль yes или no"))
		}
		q := clone(p)
		r.Title = s[0]
		r.Path = s[1]
		r.Ref = s[2]
		r.Release = Policy{Enabled: s[3] == "yes", Target: s[4], Criterion: s[5], Initial: s[6]}
		for _, item := range q.Active() {
			if item.ID != r.ID && item.Path == r.Path {
				return m.bad(errors.New("путь уже привязан"))
			}
		}
		if old == nil {
			q.Repos = append(q.Repos, r)
		} else {
			*q.Repo(r.ID) = r
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
	m.modal.hint = "Последний известный выпуск: после сохранения 2 → R"
}
func (m *Model) editDoc(p *Project, old *Resource) {
	r := Resource{ID: markdown.Fresh("resource").ID, Type: "file"}
	if old != nil {
		r = *old
	}
	m.form("Материал · "+r.ID, []string{"Название", "Тип: file directory obsidian url", "Путь", "URL", "Vault", "Note"}, []string{r.Title, r.Type, r.Path, r.URL, r.Vault, r.Note}, func(s []string) tea.Cmd {
		q := clone(p)
		r.Title = s[0]
		r.Type = s[1]
		r.Path = s[2]
		r.URL = s[3]
		r.Vault = s[4]
		r.Note = s[5]
		if old == nil {
			q.Resources = append(q.Resources, r)
		} else {
			for i, d := range q.Resources {
				if d.ID == r.ID {
					q.Resources[i] = r
				}
			}
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
}
func (m *Model) unlink(p *Project, b int, id string) {
	m.confirm("Отвязать "+id+"?", "Оригинал и история сохранятся.", func() tea.Cmd {
		q := clone(p)
		if b == 1 {
			q.Repo(id).Inactive = true
		} else {
			for i, d := range q.Resources {
				if d.ID == id {
					q.Resources[i].Inactive = true
				}
			}
		}
		q.Updated = m.stamp()
		return m.save(q.Doc, &q)
	})
}
func (m *Model) editTask(p *Project, old *Task) {
	t := Task{Status: "todo", Priority: "normal", Project: p.ID}
	t.Doc = markdown.Fresh("task")
	t.Created = m.stamp()
	if old != nil {
		t = *old
	}
	m.form("Задача · "+t.ID, []string{"Заголовок", "Статус: idea todo doing review done archived", "Приоритет: low normal high", "ID репозиториев через запятую", "ID материалов через запятую", "*Описание и критерии Markdown · - [ ] или - [x]"}, []string{t.Title, t.Status, t.Priority, strings.Join(t.Repositories, ", "), strings.Join(t.Resources, ", "), t.Body}, func(s []string) tea.Cmd {
		t.Title = s[0]
		t.Status = s[1]
		t.Priority = s[2]
		t.Repositories = csv(s[3])
		t.Resources = csv(s[4])
		t.Body = s[5]
		t.Updated = m.stamp()
		return m.save(t.Doc, &t)
	})
	d := m.modal
	d.hint = "Ctrl+G Выбрать репозиторий · Ctrl+D Выбрать материал"
	for key, index := range map[string]int{"ctrl+g": 3, "ctrl+d": 4} {
		d.actions[key] = func() tea.Cmd {
			var names, ids []string
			if index == 3 {
				for _, r := range p.Active() {
					names = append(names, r.Title+" "+r.ID)
					ids = append(ids, r.ID)
				}
			} else {
				for _, r := range p.Docs() {
					names = append(names, r.Title+" "+r.ID)
					ids = append(ids, r.ID)
				}
			}
			m.menu("Добавить / убрать привязку", names, func(i int) tea.Cmd {
				a := csv(d.fields[index].input.Value())
				if j := slices.Index(a, ids[i]); j < 0 {
					a = append(a, ids[i])
				} else {
					a = slices.Delete(a, j, j+1)
				}
				d.fields[index].input.SetValue(strings.Join(a, ", "))
				m.modal = d
				d.focus(index)
				return nil
			})
			m.modal.prev = d
			return nil
		}
	}
}
func (m *Model) statusDialog(p *Project, t Task) {
	keys := strings.Fields("idea todo doing review done archived")
	var lines []string
	for _, k := range keys {
		lines = append(lines, labels[k])
	}
	m.menu("Статус · "+t.Title, lines, func(i int) tea.Cmd { t.Status = keys[i]; t.Updated = m.stamp(); return m.save(t.Doc, &t) })
	m.modal.idx = max(0, slices.Index(keys, t.Status))
}
func (m *Model) release(p *Project, r Repo) {
	roots := m.C.Machine.Roots
	m.form("Выпуск · "+r.Title+" · "+r.Release.Criterion, []string{"Цель", "Версия / сборка", "Фактически выпущенный SHA · Ctrl+G вершина", "Фактическое время RFC3339", "Ссылка HTTP(S)", "*Комментарий"}, []string{r.Release.Target, "", "", m.stamp().Format(time.RFC3339), "", ""}, func(s []string) tea.Cmd {
		at, e := time.Parse(time.RFC3339, s[3])
		if e != nil {
			return m.bad(e)
		}
		ev := Event{Doc: markdown.Fresh("release"), Repo: r.ID, Project: p.ID, Target: s[0], Version: s[1], SHA: s[2], Released: at.UTC(), Recorded: m.stamp(), Criterion: r.Release.Criterion, Source: "manual", Evidence: s[4]}
		ev.Body = s[5]
		var cm Commit
		confirm := func() tea.Cmd {
			m.confirm("Подтверждение выпуска", f("%s · %s · %s · %s\n%s\n%s · %s · %s\nЛокальные правки вне коммита: %d\nВыпуск: %s\nПодтверждаю, что именно этот коммит выпущен в %s\nЗапись факта не запускает деплой", r.Title, ev.Target, ev.Criterion, ev.Version, ev.SHA, cm.Title, cm.At.In(m.now.Location()).Format(time.RFC3339), r.Local(), r.Dirty, ev.Released.Format(time.RFC3339), ev.Target), func() tea.Cmd { return m.record(p, ev, roots) })
			return nil
		}
		if m.demo {
			if ev.SHA == "" || !strings.HasPrefix(r.Tip, ev.SHA) || ev.Target != r.Release.Target {
				return m.bad(errors.New("укажите цель и SHA вершины демо"))
			}
			ev.SHA = r.Tip
			if e := Validate(ev.Doc, &ev); e != nil {
				return m.bad(e)
			}
			if len(r.Log) > 0 {
				cm = r.Log[0]
			}
			return confirm()
		}
		return m.async(func() error { var err error; ev, cm, err = application.Prepare(m.ctx, p, roots, ev); return err }, confirm)
	})
	d := m.modal
	d.hint = "Ctrl+G Подставить вершину " + fit(r.Local(), 20) + " · Ctrl+S Проверить"
	d.actions["ctrl+g"] = func() tea.Cmd { d.fields[2].input.SetValue(r.Tip); d.focus(2); return nil }
}
func (m *Model) record(p *Project, ev Event, roots map[string]string) tea.Cmd {
	if !m.demo {
		return m.write(func() error { _, e := m.app.Record(m.ctx, p, roots, ev); return e })
	}
	p.Events = append(p.Events, ev)
	for i := range p.Repos {
		r := &p.Repos[i]
		if !r.Release.Enabled {
			continue
		}
		last, _ := p.Latest(*r)
		if last.ID == "" && r.ID == "infra" {
			continue
		}
		r.Last = last
		r.State = "unknown"
		if last.SHA == r.Tip {
			r.State = "current"
			r.Count = 0
			r.Changes = nil
		} else if last.SHA != "" {
			r.State = "pending"
			r.Count = len(r.Log)
			r.Changes = r.Log
		}
	}
	p.Explain()
	m.modal = nil
	m.restore()
	return nil
}
func (m *Model) releaseHistory(p *Project) {
	events := application.History(p, "")
	var lines []string
	for _, e := range events {
		s := e.Repo + " · " + e.Version + " · " + Short(e.SHA) + " · " + e.Released.Format(time.RFC3339)
		if e.Kind == "release_void" {
			s = "Отмена " + e.ReleaseID
		} else if p.Voided(e.ID) {
			s = "× " + s
		}
		lines = append(lines, s)
	}
	m.menu("История выпусков", lines, func(i int) tea.Cmd {
		old := m.modal
		m.details("Выпуск", application.Describe(events[i]))
		m.modal.prev = old
		return nil
	})
	if len(events) == 0 {
		return
	}
	d := m.modal
	d.hint = "V Отменить ошибочную запись"
	d.actions["v"] = func() tea.Cmd {
		ev := events[d.idx]
		if ev.Kind != "release" || p.Voided(ev.ID) {
			return m.bad(errors.New("выберите действующий выпуск"))
		}
		m.form("Отмена ошибочной записи", []string{"*Причина"}, []string{""}, func(s []string) tea.Cmd {
			v := Event{Doc: markdown.Fresh("release_void"), Project: p.ID, Recorded: m.stamp(), ReleaseID: ev.ID, Reason: s[0]}
			if e := Validate(v.Doc, &v); e != nil {
				return m.bad(e)
			}
			m.confirm("Отменить запись?", application.Describe(ev)+"\n"+s[0]+"\nДля корректного факта используйте R.", func() tea.Cmd { return m.record(p, v, m.C.Machine.Roots) })
			return nil
		})
		m.modal.prev = d
		return nil
	}
}
