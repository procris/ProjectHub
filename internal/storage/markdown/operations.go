package markdown

import (
	"encoding/json"
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"io/fs"
	"math"
	"os"
	"slices"
)

// Keep exact encoded after-images so recovery never re-encodes external edits.
type mutation struct{ Path, Before, Data string }
type batch []mutation

const pending = ".phub-pending"

// A recovery record is workspace input. Apply the same type, ID and path
// checks as a normal save, even if the record was edited outside ProjectHub.
func (op mutation) valid() bool {
	node, body, _, err := parse([]byte(op.Data))
	if err != nil {
		return false
	}
	var d Doc
	if node.Decode(&d) != nil || !ID(d.ID) {
		return false
	}
	var value any
	switch d.Kind {
	case "batch":
		value = &Batch{}
	case "starter":
		value = &Starter{}
	case "starter_brief":
		value = &Brief{}
	case "relationship":
		value = &Link{}
	case "link_event":
		value = &LinkFact{}
	case "project":
		value = &Project{}
	case "idea":
		value = &Idea{}
	case "task":
		value = &Task{}
	case "transition":
		value = &Change{}
	case "workspace_task":
		value = &WorkspaceTask{}
	case "workspace_change":
		value = &WorkspaceChange{}
	default:
		return false
	}
	if b, ok := value.(*Batch); ok {
		b.Body = body
	}
	if node.Decode(value) != nil || Validate(d, value) != nil {
		return false
	}
	switch v := value.(type) {
	case *Batch:
		return op.Before == "" && op.Path == "batches/"+v.ID+"/batch.md"
	case *Starter:
		return op.Before == "" && op.Path == "projects/"+v.Project+"/starters/"+v.ID+".md"
	case *Brief:
		return op.Before == "" && op.Path == "projects/"+v.Project+"/briefs/"+v.ID+".md"
	case *Link:
		return op.Path == linkPath(*v)
	case *LinkFact:
		return op.Before == "" && op.Path == factPath(*v)
	case *Project:
		return op.Before == "" && op.Path == "projects/"+v.ID+"/project.md"
	case *Idea:
		return v.State == "converted" && op.Before != "" && op.Path == "inbox/"+v.ID+".md"
	case *Task:
		return op.Path == "projects/"+v.Project+"/tasks/"+v.ID+".md"
	case *Change:
		return op.Before == "" && op.Path == "projects/"+v.Project+"/events/"+v.ID+".md"
	case *WorkspaceTask:
		return op.Path == workspaceTaskPath(v.ID)
	case *WorkspaceChange:
		return op.Before == "" && op.Path == workspaceChangePath(*v)
	}
	return false
}

func conflict() error { return errors.New(i18n.T("Write conflict: press Esc and reload with R")) }
func (b batch) stage(root *os.Root) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return (mutation{pending, "", string(data)}).apply(root)
}
func (b batch) commit(root *os.Root) error {
	if len(b) == 1 {
		return b[0].apply(root)
	}
	if err := b.stage(root); err != nil {
		return err
	}
	for _, op := range b {
		if err := op.apply(root); err != nil {
			return err
		}
	}
	return root.Remove(pending)
}
func recoverPending(root *os.Root) error {
	data, err := root.ReadFile(pending)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var b, remaining batch
	bad := errors.New(i18n.T("Recovery conflict: back up .phub-pending; restore expected files or move the marker aside and reconcile manually"))
	if json.Unmarshal(data, &b) != nil || len(b) < 2 {
		return bad
	}
	seen := map[string]bool{}
	for _, op := range b {
		if !op.valid() || seen[op.Path] || !safeCoord(root, op.Path) {
			return bad
		}
		seen[op.Path] = true
		current, err := root.ReadFile(op.Path)
		if err == nil && hash(current) == hash([]byte(op.Data)) {
			continue
		}
		if err == nil && hash(current) != op.Before || err != nil && (!errors.Is(err, fs.ErrNotExist) || op.Before != "") {
			return bad
		}
		remaining = append(remaining, op)
	}
	for _, op := range remaining {
		if err := op.apply(root); err != nil {
			return err
		}
	}
	return root.Remove(pending)
}
func (s Store) Recover() error {
	root, err := os.OpenRoot(s.Home)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err = root.Stat(pending); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return s.locked(func(*os.Root) error { return nil })
}
func (s Store) Reorder(t Task, delta int) error {
	return s.locked(func(root *os.Root) error { return s.task(root, t, delta) })
}
func (s Store) task(root *os.Root, t Task, delta int) error {
	if err := Validate(t.Doc, &t); err != nil {
		return err
	}
	p := s.Load().Find(t.Project)
	if p == nil {
		return errors.New(i18n.T("Project not found"))
	}
	if err := Links(p, t); err != nil {
		return err
	}
	prev := p.Task(t.ID)
	if prev == nil && t.Hash != "" || prev != nil && prev.Hash != t.Hash {
		return conflict()
	}
	base := "projects/" + p.ID + "/"
	var b batch
	add := func(v Task) error { return b.prepare(root, base+"tasks/"+v.ID+".md", v.Doc, &v) }
	if delta != 0 || prev == nil || prev.Status != t.Status {
		column := p.Filter(t.Status)
		index := len(column)
		if delta != 0 {
			i := slices.IndexFunc(column, func(v Task) bool { return v.ID == t.ID })
			if i < 0 || delta != 1 && delta != -1 {
				return conflict()
			}
			index = i + delta
			if index < 0 || index >= len(column) {
				return nil
			}
			column = slices.Delete(column, i, i+1)
		}
		const gap = 1024
		switch {
		case len(column) == 0:
			t.Rank = gap
		case index == len(column) && column[index-1].Rank < math.MaxInt64-gap:
			t.Rank = column[index-1].Rank + gap
		case index == 0 && column[0].Rank > math.MinInt64+gap:
			t.Rank = column[0].Rank - gap
		case index > 0 && index < len(column) && column[index-1].Rank+1 < column[index].Rank && column[index-1].Rank < math.MaxInt64:
			lo, hi := column[index-1].Rank, column[index].Rank
			t.Rank = lo + int64(uint64(hi-lo)/2)
		default:
			column = slices.Insert(column, index, t)
			for j, v := range column {
				rank := int64(j+1) * gap
				if j == index {
					t.Rank = rank
					continue
				}
				if v.Rank != rank {
					v.Rank = rank
					if err := add(v); err != nil {
						return err
					}
				}
			}
		}
	}
	if err := add(t); err != nil {
		return err
	}
	if prev != nil && prev.Status != t.Status {
		ev := Change{Doc: Fresh("transition"), Project: p.ID, Task: t.ID, From: prev.Status, To: t.Status, Actor: s.Machine, Recorded: t.Updated}
		if prev.Updated.After(prev.Created) && !slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Task == t.ID && c.Recorded.Equal(prev.Updated) }) {
			ev.PreviousUpdate = prev.Updated
		}
		if err := b.prepare(root, base+"events/"+ev.ID+".md", ev.Doc, &ev); err != nil {
			return err
		}
	}
	return b.commit(root)
}
