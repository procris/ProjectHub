package application

import (
	"errors"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"strings"
	"time"
)

func (a App) Capture(project, title, body string, at time.Time) (string, error) {
	if strings.TrimSpace(title) == "" {
		return "", errors.New(i18n.T("Enter an idea title"))
	}
	meta := Meta{Title: title, Created: at, Updated: at}
	if project == "" {
		meta.Doc = markdown.Fresh("idea")
		meta.Body = body
		return meta.ID, a.Save(&Idea{Meta: meta, State: "active"})
	}
	if !ID(project) || a.Load().Find(project) == nil {
		return "", errors.New(i18n.T("Project not found"))
	}
	meta.Doc = markdown.Fresh("task")
	meta.Body = body
	return meta.ID, a.Save(&Task{Meta: meta, Project: project, Status: "idea", Priority: "normal"})
}
