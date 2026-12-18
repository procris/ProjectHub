package gitcli

import (
	"github.com/procris/ProjectHub/internal/domain"
	"testing"
)

func TestPorcelain(t *testing.T) {
	var s domain.Scan
	status("# branch.head feature\x001 MM x тест\x002 R. x new\x00? old\x00u UU x conflict\x00? новый файл\x00! ignore\x00", &s)
	if s.Staged != 3 || s.Unstaged != 2 || s.Untracked != 1 || s.Dirty != 4 || s.Branch != "feature" {
		t.Fatal(s)
	}
}
