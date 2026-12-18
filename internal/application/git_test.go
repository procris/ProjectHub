package application

import (
	"encoding/json"
	"strings"
	"testing"

	. "github.com/procris/ProjectHub/internal/domain"
)

func TestGitResumeIdentity(t *testing.T) {
	a, b := "12345678"+strings.Repeat("a", 32), "12345678"+strings.Repeat("b", 32)
	p := &Project{Repos: []Repo{{ID: "repo", Scan: Scan{Log: []Commit{{SHA: a, Title: "subject"}}}}}, Events: []Event{{Repo: "repo", SHA: b}}}
	resumeEvents(p, func(x ResumeItem) {
		label := x.Label()
		if strings.Contains(label, a) || strings.Contains(label, b) {
			t.Errorf("full SHA in label: %s", label)
		}
		if x.Kind == "commit" {
			raw, err := json.Marshal(x)
			if err != nil || !strings.Contains(string(raw), a) || !strings.Contains(label, a[:9]+" subject") {
				t.Errorf("commit: %s %s %v", label, raw, err)
			}
		} else if !strings.Contains(label, b[:9]) {
			t.Errorf("release: %s", label)
		}
	})
}
