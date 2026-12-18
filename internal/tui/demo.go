package tui

import (
	. "example.com/projecthub/internal/domain"
	"fmt"
	"strings"
	"time"
)

func Demo() Catalog {
	now := time.Date(2026, 12, 18, 12, 48, 0, 0, time.FixedZone("Europe/Moscow", 10800))
	c := Catalog{Workspace: Workspace{Title: "Личные проекты"}, Checked: now, Machine: Machine{Doc: Doc{ID: "demo"}}}
	for i, d := range []struct {
		name, stage, next  string
		age                time.Duration
		tasks, repos, docs int
	}{
		{"Japan Travel", "active", "Проверить выпуск клиентской части", 12 * time.Minute, 7, 3, 12},
		{"ИНТЕЛМАТ", "active", "Обновить каталог инструментов", 2 * time.Hour, 4, 2, 8},
		{"Человек в штате", "working", "Подготовить монтаж второй серии", 24 * time.Hour, 5, 1, 34},
		{"SaaS Monitor", "research", "Проверить источники данных", 48 * time.Hour, 3, 0, 9},
		{"Преза", "maintenance", "Проверить экспорт презентации", 144 * time.Hour, 2, 2, 5},
		{"GeoPin", "paused", "Оценить интерес пользователей", 672 * time.Hour, 1, 1, 2},
	} {
		p := &Project{Stage: d.stage, Next: d.next, Activity: now.Add(-d.age)}
		p.ID = fmt.Sprintf("project-%d", i)
		p.Title = d.name
		for j := range d.tasks {
			t := Task{Status: "todo", Priority: "normal"}
			t.ID = fmt.Sprintf("t-%d", j)
			t.Title = "Задача " + t.ID
			p.Tasks = append(p.Tasks, t)
		}
		for j := range d.docs {
			n := fmt.Sprintf("doc-%d", j)
			p.Resources = append(p.Resources, Resource{ID: n, Type: "file", Title: n + ".md"})
		}
		for j := range d.repos {
			r := Repo{ID: []string{"web", "api", "infra"}[j], Title: []string{"Frontend", "Backend", "Infra"}[j], Ref: "refs/heads/main", Release: Policy{Enabled: i == 0 || i == 1 && j == 0 || i == 4, Target: "production", Criterion: "deploy"}}
			r.State = "disabled"
			r.Branch = "main"
			r.Head = fmt.Sprintf("%040x", j+1)
			r.Tip = r.Head
			if i == 1 {
				r.Title = []string{"Landing", "Tools"}[j]
			}
			if i == 2 {
				r.Dirty = 3
				r.Unstaged = 3
			}
			if r.Release.Enabled {
				r.State = "current"
				e := Event{Doc: Doc{ID: "rel-" + r.ID, Kind: "release"}, Project: p.ID, Repo: r.ID, Version: []string{"1.6.2", "2.8.0", "1.2.0"}[j], Target: "production", Criterion: "deploy", SHA: r.Tip, Released: now.Add(-time.Hour * 72)}
				if j == 1 {
					e.Released = now.Add(-88 * time.Minute)
					r.Log = []Commit{{SHA: r.Tip, Title: "feat: async route generation", At: now.Add(-48 * time.Hour)}}
				}
				if j == 2 {
					e.Released = now.Add(-96 * time.Hour)
				}
				if j == 0 && i != 4 {
					r.State = "pending"
					e.SHA = "6f839dc" + strings.Repeat("0", 33)
					r.Tip = "a8c240e" + strings.Repeat("0", 33)
					r.Head = r.Tip
					r.Count = 1
					r.Log = []Commit{{SHA: r.Tip, Title: "feat: progress indicator", At: p.Activity}}
					if i == 0 {
						r.Count = 3
						r.Files = 7
						r.Plus = 184
						r.Minus = 32
						r.Log = append(r.Log, Commit{SHA: "b16a3fd", Title: "fix: routing state after reload", At: now.Add(-116 * time.Minute)}, Commit{SHA: "821c40b", Title: "feat: add async status API", At: now.Add(-24 * time.Hour)})
					}
					r.Changes = r.Log
				}
				e.Recorded = e.Released
				r.Last = e
				if j != 2 {
					p.Events = append(p.Events, e)
				}
			}
			p.Repos = append(p.Repos, r)
		}
		if i == 0 {
			p.Body = "Планировщик путешествий по Японии"
			for j, name := range []string{"Architecture.md", "Исследование рынка.pdf", "Алгоритм маршрутизации", "API.md"} {
				p.Resources[j].Title = name
			}
			p.Resources[2].Type = "obsidian"
			for j, name := range []string{"Прогресс маршрута", "Избранные места", "Проверить ошибки API", "Фильтр по времени", "Мобильная вёрстка", "Кэширование маршрутов", "Список поездок"} {
				t := &p.Tasks[j]
				t.Title = name
				t.ID = fmt.Sprintf("jt-%d", []int{42, 46, 44, 47, 45, 51, 52}[j])
				t.Status = []string{"doing", "todo", "review", "todo", "review", "todo", "todo"}[j]
				t.Priority = []string{"high", "normal", "high", "normal", "normal", "normal", "low"}[j]
				t.Repositories = strings.Fields([]string{"web api", "api", "api", "web", "web", "api", "web"}[j])
			}
			t := &p.Tasks[0]
			t.Updated = now.Add(-153 * time.Minute)
			t.Resources = []string{"doc-0", "doc-3"}
			t.Body = "После онбординга показать этап генерации маршрута.\n\n## Приёмка\n\n- [x] Этап виден на странице поездки.\n- [ ] Прогресс восстанавливается после обновления страницы."
		}
		p.Explain()
		c.Projects = append(c.Projects, p)
	}
	return c
}
