package markdown

import (
	"errors"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"io/fs"
	"os"
	"strings"
)

// Command files never enter the workspace recovery queue.
func (s Store) WriteCommandFile(path, before, data string) error {
	parts := strings.Split(strings.TrimSuffix(path, ".md"), "/")
	bad := errors.New(i18n.T("Invalid document"))
	if !strings.HasSuffix(path, ".md") {
		return bad
	}
	for _, v := range parts {
		if !domain.ID(v) {
			return bad
		}
	}
	switch {
	case len(parts) == 2 && parts[0] == "commands":
	case (len(parts) == 4 || len(parts) == 5) && parts[0] == "projects" && parts[2] == "commands":
	case len(parts) == 3 && parts[0] == "runs" && parts[2] == "run":
	case len(parts) == 4 && parts[0] == "runs" && parts[2] == "events" && before == "":
	default:
		return bad
	}
	if _, _, _, err := parse([]byte(data)); err != nil {
		return err
	}
	return s.locked(func(root *os.Root) error {
		if _, err := root.Stat("workspace.md"); err != nil {
			return err
		}
		current := ""
		for _, part := range strings.Split(path, "/") {
			current += part
			info, err := root.Lstat(current)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				return bad
			}
			current += "/"
		}
		return (mutation{path, before, data}).apply(root)
	})
}
func SplitDocument(data []byte) (string, string, error) {
	_, _, nl, err := parse(data)
	if err != nil {
		return "", "", err
	}
	head, body, _ := strings.Cut(string(data[3+len(nl):]), nl+"---"+nl)
	if strings.HasSuffix(head, nl+"---") && body == "" {
		head = strings.TrimSuffix(head, nl+"---")
	}
	return head, body, nil
}
