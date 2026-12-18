package markdown

import (
	"errors"
	"fmt"
	. "github.com/procris/ProjectHub/internal/domain"
	"io/fs"
	"os"
	"time"
)

func (s Store) PublishBatch(b Batch) error {
	return s.locked(func(root *os.Root) error {
		if Validate(b.Doc, &b) != nil {
			return conflict()
		}
		base := "batches/" + b.ID + "/batch.md"
		var prior Batch
		if err := read(root, base, b.ID, &prior.Doc, &prior); err == nil {
			if prior.Fingerprint != b.Fingerprint {
				return conflict()
			}
			for _, t := range b.Targets {
				if t.Child != "" {
					var task Task
					if read(root, "projects/"+t.Project+"/tasks/"+t.Child+".md", t.Child, &task.Doc, &task) != nil || task.Batch != b.ID || task.Project != t.Project {
						return conflict()
					}
				}
			}
			return nil
		}
		var ops batch
		if err := ops.prepare(root, base, b.Doc, &b); err != nil {
			return err
		}
		if b.Source != "" && !isDraft(b) {
			data, err := root.ReadFile("tasks/" + b.Source + ".md")
			if err != nil || hash(data) != b.Revision {
				return conflict()
			}
		}
		for _, t := range b.Targets {
			prefix := "projects/" + t.Project + "/"
			data, err := root.ReadFile(prefix + "project.md")
			if err != nil || hash(data) != t.ProjectHash {
				return conflict()
			}
			if t.Child != "" {
				task := b.Child(t)
				if err := ops.prepare(root, prefix+"tasks/"+t.Child+".md", task.Doc, &task); err != nil {
					return err
				}
			}
		}
		return ops.commit(root)
	})
}
func isDraft(b Batch) bool { return b.Source == b.ID }
func loadBatch(root *os.Root, id string) (BatchView, error) {
	v := BatchView{ID: id, Schema: 1, Counts: map[string]int{}}
	if !ID(id) {
		return v, conflict()
	}
	base := "batches/" + id + "/"
	b := &v.Batch
	if err := read(root, base+"batch.md", id, &b.Doc, b); err != nil {
		return v, err
	}
	v.Created, v.Action, v.Source = b.Created, b.Action, b.Source
	for _, t := range b.Targets {
		it := BatchItem{Project: t.Project, Repo: t.Repo, Child: t.Child, State: "ready"}
		if b.Action == "tasks" {
			it.State = "succeeded"
		}
		if it.Child != "" {
			var task Task
			it.Status = "missing"
			if read(root, "projects/"+t.Project+"/tasks/"+it.Child+".md", it.Child, &task.Doc, &task) == nil && task.Project == t.Project && task.Batch == id {
				it.Status = task.Status
			}
		}
		v.Items = append(v.Items, it)
	}
	entries, err := fs.ReadDir(root.FS(), base+"events")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return v, err
	}
	for i, f := range entries {
		var e BatchEvent
		seq := fmt.Sprintf("%08d", i+1)
		if f.Name() != seq+".md" || read(root, base+"events/"+f.Name(), seq, &e.Doc, &e) != nil || !v.Apply(e) {
			return v, errors.New("INVALID_BATCH_JOURNAL")
		}
	}
	for _, it := range v.Items {
		v.Counts[it.State]++
	}
	return v, nil
}
func (s Store) Batch(id string) (BatchView, error) {
	root, err := os.OpenRoot(s.Home)
	if err != nil {
		return BatchView{}, err
	}
	defer root.Close()
	return loadBatch(root, id)
}
func (s Store) Batches() ([]BatchView, error) {
	out := []BatchView{}
	root, err := os.OpenRoot(s.Home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files, err := fs.ReadDir(root.FS(), "batches")
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if !f.IsDir() {
			continue
		}
		v, err := loadBatch(root, f.Name())
		if err != nil {
			return out, err
		}
		out = append(out, v)
	}
	return out, nil
}

// AdvanceBatch compares the entire journal cursor while holding the workspace
// lock. No lock is retained during a child process or an approval prompt.
func (s Store) AdvanceBatch(old BatchView, state, run, reason string) error {
	return s.locked(func(root *os.Root) error {
		v, err := loadBatch(root, old.ID)
		if err != nil || v.Cursor() != old.Cursor() || v.Next() < 0 {
			return conflict()
		}
		it := v.Items[v.Next()]
		n := len(v.Events) + 1
		e := BatchEvent{Doc: Fresh("batch_event"), Batch: v.ID, Project: it.Project, Child: it.Child, Previous: v.Cursor(), Run: run, Reason: reason, Sequence: n, Attempt: max(1, it.Attempt), State: state, At: time.Now().UTC()}
		if state == "running" {
			e.Attempt = it.Attempt + 1
		}
		e.ID = fmt.Sprintf("%08d", n)
		if !v.Apply(e) {
			return conflict()
		}
		return write(root, "batches/"+v.ID+"/events/"+e.ID+".md", e.Doc, &e)
	})
}
