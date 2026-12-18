package markdown

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

func workspaceTaskPath(id string) string { return "tasks/" + id + ".md" }
func workspaceChangePath(e WorkspaceChange) string {
	return "tasks/" + e.Task + "/history/" + e.ID + ".md"
}

func (s Store) workspaceRecords(dir string, visit func(*os.Root, string, string) error) error {
	root, err := os.OpenRoot(s.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if !safeCoord(root, dir) {
		return fs.ErrInvalid
	}
	files, err := fs.ReadDir(root.FS(), dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var problems []error
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".md")
		if !ok {
			continue
		}
		path := dir + "/" + file.Name()
		if !ID(id) || !file.Type().IsRegular() || !safeCoord(root, path) {
			err = fs.ErrInvalid
		} else {
			err = visit(root, path, id)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
		}
	}
	return errors.Join(problems...)
}

func (s Store) WorkspaceTasks() ([]WorkspaceTask, error) {
	var tasks []WorkspaceTask
	err := s.workspaceRecords("tasks", func(root *os.Root, path, id string) error {
		var t WorkspaceTask
		if err := read(root, path, id, &t.Doc, &t); err != nil {
			return err
		}
		tasks = append(tasks, t)
		return nil
	})
	slices.SortFunc(tasks, func(a, b WorkspaceTask) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), a.Created.Compare(b.Created), strings.Compare(a.ID, b.ID))
	})
	return tasks, err
}

func (s Store) WorkspaceHistory(id string) ([]WorkspaceChange, error) {
	if !ID(id) {
		return nil, fs.ErrInvalid
	}
	var history []WorkspaceChange
	err := s.workspaceRecords("tasks/"+id+"/history", func(root *os.Root, path, key string) error {
		var e WorkspaceChange
		if err := read(root, path, key, &e.Doc, &e); err != nil {
			return err
		}
		if e.Task != id {
			return fs.ErrInvalid
		}
		history = append(history, e)
		return nil
	})
	slices.SortFunc(history, func(a, b WorkspaceChange) int {
		return cmp.Or(b.Recorded.Compare(a.Recorded), strings.Compare(a.ID, b.ID))
	})
	return history, err
}

func (s Store) WorkspaceAlerts() []Reason {
	tasks, _ := s.WorkspaceTasks() // List surfaces diagnostics; retain alerts for valid documents.
	now := time.Now()
	var alerts []Reason
	for _, t := range tasks {
		if r, ok := t.Alert(now); ok {
			alerts = append(alerts, r)
		}
	}
	return alerts
}

func workspaceFields(old, t WorkspaceTask) []string {
	if old.ID == "" {
		return []string{"Created"}
	}
	var fields []string
	add := func(changed bool, name string) {
		if changed {
			fields = append(fields, name)
		}
	}
	add(t.Title != old.Title, "Title")
	add(t.Body != old.Body, "Markdown description")
	add(t.Status != old.Status, "Status")
	add(t.Priority != old.Priority, "Priority")
	add(t.Rank != old.Rank, "Rank")
	add(!slices.Equal(t.Links, old.Links), "Linked projects")
	add(!t.Due.Equal(old.Due), "Due")
	add(!t.Remind.Equal(old.Remind), "Reminder")
	add(!t.Snooze.Equal(old.Snooze) || !t.DueSnooze.Equal(old.DueSnooze), "Snooze")
	add(!t.Dismissed.Equal(old.Dismissed) || !t.DueDismissed.Equal(old.DueDismissed), "Dismiss")
	return fields
}

func (s Store) SaveWorkspaceTask(t *WorkspaceTask) error {
	if !ID(t.ID) {
		return fs.ErrInvalid
	}
	if t.Hash == "" {
		if err := s.Init(); err != nil {
			return err
		}
	}
	return s.locked(func(root *os.Root) error {
		var w Workspace
		if err := read(root, "workspace.md", "", &w.Doc, &w); err != nil {
			return err
		}
		v := *t
		path := workspaceTaskPath(v.ID)
		if !safeCoord(root, path) {
			return fs.ErrInvalid
		}
		var old WorkspaceTask
		if v.Hash != "" {
			if err := read(root, path, v.ID, &old.Doc, &old); err != nil {
				return err
			}
			if v.Hash != old.Hash {
				return conflict()
			}
			v.Created = old.Created
			if !old.Due.Equal(v.Due) {
				v.DueSnooze, v.DueDismissed = time.Time{}, time.Time{}
			}
			if !old.Remind.Equal(v.Remind) {
				v.Snooze, v.Dismissed = time.Time{}, time.Time{}
			}
		}
		v.Updated = time.Now().UTC()
		if v.Created.IsZero() {
			v.Created = v.Updated
		}
		v.Created, v.Due, v.Remind = v.Created.UTC(), v.Due.UTC(), v.Remind.UTC()
		v.ArchivedFrom = ""
		if v.Status == "archived" {
			v.ArchivedFrom = old.Status
			if old.Status == "archived" {
				v.ArchivedFrom = old.ArchivedFrom
			}
		}
		if err := Validate(v.Doc, &v); err != nil {
			return err
		}
		for _, id := range v.Links {
			if slices.Contains(old.Links, id) {
				continue
			}
			var p Project
			if err := read(root, "projects/"+id+"/project.md", id, &p.Doc, &p); err != nil || p.Stage == "archived" {
				return fmt.Errorf("%s: %s", i18n.T("Project not found"), id)
			}
		}
		fields := workspaceFields(old, v)
		if len(fields) == 0 {
			return nil
		}
		e := WorkspaceChange{Doc: Fresh("workspace_change"), Task: v.ID, Actor: s.Machine, From: old.Status, To: v.Status, Fields: fields, Recorded: v.Updated}
		if !safeCoord(root, workspaceChangePath(e)) {
			return fs.ErrInvalid
		}
		var b batch
		if err := b.prepare(root, path, v.Doc, &v); err != nil {
			return err
		}
		if err := b.prepare(root, workspaceChangePath(e), e.Doc, &e); err != nil {
			return err
		}
		if err := b.commit(root); err != nil {
			return err
		}
		v.Hash = hash([]byte(b[0].Data))
		*t = v
		return nil
	})
}
