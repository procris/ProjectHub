package tui

import (
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceAttentionRoute(t *testing.T) {
	m := formsModel(t, domain.Catalog{})
	task := domain.WorkspaceTask{Meta: domain.Meta{Doc: markdown.Fresh("workspace_task"), Title: "Upgrade"}, Status: "todo", Priority: "normal", Due: time.Now().UTC().Add(-time.Hour)}
	if err := m.app.SaveWorkspaceTask(&task); err != nil {
		t.Fatal(err)
	}
	m.C = m.app.Scan(t.Context(), "")
	press(m, "!", "enter")
	if m.modal == nil || !strings.Contains(view(m), "Upgrade") {
		t.Fatal(view(m))
	}
	m.modal = nil
	press(m, "W")
	if m.modal == nil || !strings.Contains(view(m), "Upgrade") {
		t.Fatal(view(m))
	}
}
