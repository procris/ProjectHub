package markdown

import (
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"os"
	"time"
)

type Destination struct{ Project, Task string }

func destination(c Catalog, v Idea) (Destination, error) {
	p := c.Find(v.Project)
	if p == nil || v.Task == "" && p.Origin != v.ID || v.Task != "" && (p.Task(v.Task) == nil || p.Task(v.Task).Origin != v.ID) {
		return Destination{}, errors.New(i18n.T("Conversion target missing or replaced"))
	}
	return Destination{v.Project, v.Task}, nil
}
func (s Store) Convert(v Idea, project, status string, at time.Time) (dest Destination, err error) {
	err = s.locked(func(root *os.Root) error {
		c := s.Load()
		for _, old := range c.Inbox {
			if old.ID != v.ID {
				continue
			}
			if old.State == "converted" {
				var e error
				dest, e = destination(c, old)
				return e
			}
			if old.Hash != v.Hash || old.State != "active" {
				return conflict()
			}
			b, e := conversion(root, c, old, project, status, at, &dest)
			if e != nil {
				return e
			}
			return b.commit(root)
		}
		return conflict()
	})
	return
}
func conversion(root *os.Root, c Catalog, v Idea, project, status string, at time.Time, dest *Destination) (batch, error) {
	var b batch
	meta := Meta{Title: v.Title, Created: at, Updated: at}
	if status == "project" {
		meta.Doc = Fresh("project")
		meta.Body = v.Body
		p := Project{Meta: meta, Stage: "idea", Origin: v.ID}
		project = p.ID
		if err := b.prepare(root, "projects/"+p.ID+"/project.md", p.Doc, &p); err != nil {
			return nil, err
		}
	} else {
		p := c.Find(project)
		if p == nil {
			return nil, errors.New(i18n.T("Project not found"))
		}
		meta.Doc = Fresh("task")
		meta.Body = v.Body
		t := Task{Meta: meta, Status: status, Priority: "normal", Project: p.ID, Origin: v.ID, Rank: 1024}
		if col := p.Filter(status); len(col) > 0 {
			t.Rank = col[len(col)-1].Rank + 1024
		}
		if err := b.prepare(root, "projects/"+p.ID+"/tasks/"+t.ID+".md", t.Doc, &t); err != nil {
			return nil, err
		}
		v.Task = t.ID
	}
	v.State = "converted"
	v.Operation = Fresh("conversion").ID
	v.Project = project
	v.Updated = at
	*dest = Destination{project, v.Task}
	err := b.prepare(root, "inbox/"+v.ID+".md", v.Doc, &v)
	return b, err
}
