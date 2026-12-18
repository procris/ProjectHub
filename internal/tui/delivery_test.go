package tui

import (
	. "github.com/procris/ProjectHub/internal/domain"
	"strings"
	"testing"
)

func TestDeliveryAttention(t *testing.T) {
	m := taskModel(t)
	p := m.C.Find(m.project)
	p.Campaigns = []CampaignView{{Plan: Campaign{Doc: Doc{ID: "plan"}, Target: "production"}, Confirmed: 1, Total: 2, Items: []Delivery{
		{ReleaseItem: ReleaseItem{ID: "api"}, State: "confirmed"},
		{ReleaseItem: ReleaseItem{ID: "web", Stream: Stream{Repo: "frontend", Component: "web"}, SHA: strings.Repeat("a", 40)}, State: "uncertain", Next: "reconcile", Run: "failed", Tip: strings.Repeat("b", 40)},
	}}}
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m.W = size[0]
		m.H = size[1]
		m.jump(Reason{Project: p.ID, Facts: map[string]any{"campaign_id": "plan", "item_id": "web", "run_id": "failed"}})
		if m.releaseView != "plans" || m.row != 1 || !strings.Contains(view(m), "1/2") || !strings.Contains(view(m), "frontend/web") {
			t.Fatal(view(m))
		}
		press(m, "enter")
		if m.modal == nil || !strings.Contains(view(m), "bbbbbbb") {
			t.Fatal(view(m))
		}
		press(m, "esc")
		press(m, "c")
		if m.modal == nil {
			t.Fatal("missing command link")
		}
		press(m, "esc")
		press(m, "j")
		if m.releaseView != "jobs" {
			t.Fatal(view(m))
		}
		press(m, "u")
	}
}
