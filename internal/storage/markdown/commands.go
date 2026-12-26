package markdown

import (
	"errors"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// Command files never enter the workspace recovery queue.
func (s Store) WriteCommandFile(path, before, data string) error {
	return s.changeCommandFile(path, before, &data, nil, "")
}

// Check the source while holding the deletion lock, so a previously planned
// command cannot publish a new journal after its definition is removed.
func (s Store) StartCommandRun(id, data, definition string) error {
	return s.changeCommandFile("runs/"+id+"/run.md", "", &data, nil, definition)
}

// An empty fingerprint permits history cleanup only if the definition is absent.
// Discover the journals under the same lock used to append events.
func (s Store) DeleteCommandFile(path, before string, journals func(*os.Root) ([]string, error)) error {
	if journals == nil || strings.HasPrefix(path, "runs/") {
		return errors.New(i18n.T("Invalid document"))
	}
	return s.changeCommandFile(path, before, nil, journals, "")
}

func (s Store) DeleteCommandRun(id string, validate func(*os.Root) error) error {
	return s.locked(func(root *os.Root) error {
		if !domain.ID(id) || validate == nil {
			return errors.New(i18n.T("Invalid document"))
		}
		if _, err := root.Stat("workspace.md"); err != nil {
			return err
		}
		for _, path := range []string{"runs", "runs/" + id} {
			if info, err := root.Lstat(path); err != nil || !info.IsDir() {
				return errors.New(i18n.T("Invalid document"))
			}
		}
		if err := validate(root); err != nil {
			return err
		}
		return removeCommandData(root, []string{"runs/" + id})
	})
}

func (s Store) changeCommandFile(path, before string, data *string, journals func(*os.Root) ([]string, error), required string) error {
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
	if data != nil {
		if _, _, _, err := parse([]byte(*data)); err != nil {
			return err
		}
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
		if data == nil {
			ids, err := journals(root)
			if err != nil {
				return err
			}
			var paths []string
			for _, id := range ids {
				if !domain.ID(id) {
					return bad
				}
				paths = append(paths, "runs/"+id)
			}
			info, err := root.Lstat(path)
			if before == "" && errors.Is(err, fs.ErrNotExist) {
				return removeCommandData(root, paths)
			}
			if err != nil || !info.Mode().IsRegular() {
				return bad
			}
			content, err := root.ReadFile(path)
			if err != nil {
				return err
			}
			if hash(content) != before {
				return errors.New(i18n.T("Write conflict: press Esc and reload with R"))
			}
			return removeCommandData(root, append(paths, path))
		}
		if parts[0] == "runs" && len(parts) == 4 {
			required = "runs/" + parts[1] + "/run.md"
		}
		if required != "" {
			if info, err := root.Lstat(required); err != nil || !info.Mode().IsRegular() {
				return bad
			}
		}
		return (mutation{path, before, *data}).apply(root)
	})
}

// Move the validated journals and definition aside together so a failed rename
// can be rolled back before any data is erased.
func removeCommandData(root *os.Root, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	tmp := ".phub-delete-" + Fresh("command").ID
	if err := root.Mkdir(tmp, 0700); err != nil {
		return err
	}
	var moved []string
	for i, path := range paths {
		dest := tmp + "/" + strconv.Itoa(i)
		if err := root.Rename(path, dest); err != nil {
			for j := len(moved) - 1; j >= 0; j-- {
				err = errors.Join(err, root.Rename(moved[j], paths[j]))
			}
			return errors.Join(err, root.Remove(tmp))
		}
		moved = append(moved, dest)
	}
	return root.RemoveAll(tmp)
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
