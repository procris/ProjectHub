package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
)

func TestResumeThreshold(t *testing.T) {
	now := time.Date(2026, 1, 20, 12, 0, 0, 0, time.FixedZone("local", 3*3600))
	p := &Project{Stage: "active", Activity: now}
	p.Updated = now
	if SuggestResume(p, Machine{}, now) || BuildResume(p, now, false).Activity != nil {
		t.Fatal("missing activity inferred from scan")
	}
	p.Stage = "paused"
	zero := 0
	if !SuggestResume(p, Machine{}, now) || SuggestResume(p, Machine{ResumeDays: &zero}, now) {
		t.Fatal("paused/disabled")
	}
	p.Stage = "active"
	p.Tasks = []Task{{Meta: Meta{Updated: now.UTC().AddDate(0, 0, -14)}}}
	if !SuggestResume(p, Machine{}, now) || SuggestResume(p, Machine{}, now.Add(-time.Second)) {
		t.Fatal("UTC boundary")
	}
	days := 15
	if SuggestResume(p, Machine{ResumeDays: &days}, now) {
		t.Fatal("custom threshold")
	}
	p.Stage = "archived"
	if SuggestResume(p, Machine{}, now) {
		t.Fatal("archived")
	}
}

func TestResumePriorities(t *testing.T) {
	now := time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)
	p := &Project{Stage: "active", Next: "  exact next  ",
		Commands:  []CommandSummary{{ID: "run", State: "uncertain"}},
		Campaigns: []CampaignView{{Plan: Campaign{Doc: Doc{ID: "plan"}}, Confirmed: 1, Total: 2, Items: []Delivery{{ReleaseItem: ReleaseItem{ID: "item"}, State: "failed", Next: "reconcile"}}}},
		Tasks: []Task{
			{Meta: Meta{Doc: Doc{ID: "doing"}}, Status: "doing"},
			{Meta: Meta{Doc: Doc{ID: "late"}}, Status: "todo", Due: now.Add(-time.Hour)},
		},
		Uses: []*Relationship{{Link: Link{Doc: Doc{ID: "link"}, Active: true, Mode: "track"}, Code: "UPSTREAM_CHANGED", Observed: "rev", Run: "transfer"}},
	}
	check := func(want string) {
		t.Helper()
		r := BuildResume(p, now, false)
		x := r.Sections[0].Items[0]
		if x.ID != want {
			t.Fatalf("want %s, got %+v", want, x)
		}
		if p.Next != "" && (x.Text != p.Next || len(r.Sections[1].Items) != 3 || len(r.Sections[2].Items) != 2) {
			t.Fatal("manual next obscured urgent work")
		}
	}
	check("")
	p.Next = ""
	check("run")
	p.Commands[0].State = "succeeded"
	check("plan")
	p.Campaigns[0].Items[0].State = "confirmed"
	check("late")
	p.Tasks[1].DueSnooze = now.Add(time.Hour)
	check("doing")
	p.Tasks[0].Status = "done"
	check("link")
	p.Uses[0].Until = now.Add(time.Hour)
	check("")
	p.Tasks[1].Status = "done"
	check("")
}

func TestResumeReadOnly(t *testing.T) {
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Init(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)
	a.Commands.Now = func() time.Time { return now }
	p := &Project{Stage: "active", Next: "SECRET /home/user/private"}
	p.Doc = markdown.Fresh("project")
	p.Title = "SECRET"
	p.Created = now.AddDate(0, 0, -20)
	p.Updated = p.Created
	if err = a.Save(p); err != nil {
		t.Fatal(err)
	}
	before := a.Load().Find(p.ID).Hash
	var first string
	for range 2 {
		r, err := a.Resume(context.Background(), p.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(r)
		if err != nil || !r.Complete || r.Activity != nil || !r.To.Equal(now) || r.Schema != 1 || strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "/home/") {
			t.Fatal(string(b), err)
		}
		if first != "" && first != string(b) {
			t.Fatal("non-deterministic result")
		}
		first = string(b)
	}
	if a.Load().Find(p.ID).Hash != before {
		t.Fatal("resume changed project")
	}
}
