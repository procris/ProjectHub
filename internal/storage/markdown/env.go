package markdown

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/procris/ProjectHub/internal/domain"
)

var errEnvironment = errors.New("Invalid endpoint or project reference")

func envProject(root *os.Root, project string) (*Project, error) {
	if !ID(project) {
		return nil, errEnvironment
	}
	base := "projects/" + project
	for _, name := range []string{"projects", base, base + "/project.md", base + "/environments"} {
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) && name == base+"/environments" {
			break
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errEnvironment
		}
	}
	var p Project
	return &p, read(root, base+"/project.md", project, &p.Doc, &p)
}

func readEnv(root *os.Root, p *Project, id string) (Environment, error) {
	e := Environment{Port: 22}
	if !ID(id) {
		return e, errEnvironment
	}
	path := "projects/" + p.ID + "/environments/" + id + ".md"
	info, err := root.Lstat(path)
	if err != nil {
		return e, err
	}
	if !info.Mode().IsRegular() {
		return e, errEnvironment
	}
	data, err := root.ReadFile(path)
	if err != nil {
		return e, err
	}
	node, body, _, err := parse(data)
	if err != nil {
		return e, errEnvironment
	}
	// Never carry unknown credential or identity fields through Markdown merge.
	for i := 0; i < len(node.Content); i += 2 {
		switch node.Content[i].Value {
		case "id", "schema", "kind", "project_id", "title", "host", "port", "user", "repo_id", "component_id", "target_id", "active":
		default:
			return e, errEnvironment
		}
	}
	if node.Decode(&e) != nil {
		return e, errEnvironment
	}
	e.Body, e.Hash = body, hash(data)
	if e.ID != id || Validate(e.Doc, &e) != nil || !e.Linked(p) {
		return e, errEnvironment
	}
	return e, nil
}

func (s Store) SaveEnvironment(e Environment) error {
	if err := Validate(e.Doc, &e); err != nil {
		return err
	}
	return s.locked(func(root *os.Root) error {
		p, err := envProject(root, e.Project)
		if err != nil {
			return err
		}
		if !e.Linked(p) {
			return errEnvironment
		}
		if e.Hash != "" {
			if _, err := readEnv(root, p, e.ID); err != nil {
				return err
			}
		}
		return write(root, "projects/"+p.ID+"/environments/"+e.ID+".md", e.Doc, &e)
	})
}

func (s Store) Environments(project string) ([]Environment, error) {
	root, err := os.OpenRoot(s.Home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p, err := envProject(root, project)
	if err != nil {
		return nil, err
	}
	files, err := fs.ReadDir(root.FS(), "projects/"+project+"/environments")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Environment
	var problems []error
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".md")
		if !ok {
			continue
		}
		e, err := readEnv(root, p, id)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", Safe(file.Name()), err))
			continue
		}
		e.Local, err = s.envCheck(e)
		if err != nil {
			problems = append(problems, err)
		}
		out = append(out, e)
	}
	return out, errors.Join(problems...)
}

type cachedCheck struct {
	EnvCheck
	Machine, Binding string
}

func (s Store) envCache(e Environment) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	home, err := filepath.Abs(s.Home)
	if err != nil {
		return "", err
	}
	if !ID(s.Machine) || !ID(e.Project) || !ID(e.ID) {
		return "", errEnvironment
	}
	return filepath.Join(dir, "projecthub", "ssh", hash([]byte(home)), e.Project, e.ID+".json"), nil
}

func (s Store) envBinding(e Environment, identity string) string {
	return hash(fmt.Appendf(nil, "%q", []string{s.Machine, e.Project, e.ID, e.Hash, e.User, e.Host, fmt.Sprint(e.Port), identity}))
}

func (s Store) envCheck(e Environment) (EnvCheck, error) {
	path, err := s.envCache(e)
	if err != nil {
		return EnvCheck{}, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return EnvCheck{}, nil
	}
	if err != nil {
		return EnvCheck{}, err
	}
	var c cachedCheck
	if json.Unmarshal(b, &c) != nil || c.Checked.IsZero() {
		return EnvCheck{}, errors.New("Invalid local SSH result")
	}
	if c.Machine != s.Machine {
		return EnvCheck{State: "stale"}, nil
	}
	if c.Binding != s.envBinding(e, c.Identity) {
		c.State = "stale"
	}
	return c.EnvCheck, nil
}

func (s Store) SaveEnvCheck(e Environment, identity, state string) error {
	switch state {
	case "authenticated", "rejected", "no_identity", "unknown_host", "mismatch", "timeout", "unreachable", "cancelled", "invalid":
	default:
		return errEnvironment
	}
	if e.Hash == "" || !e.Active || identity != "" && (!filepath.IsAbs(identity) || Safe(identity) != identity) {
		return errEnvironment
	}
	path, err := s.envCache(e)
	if err != nil {
		return err
	}
	c := cachedCheck{EnvCheck{Identity: identity, State: state, Checked: time.Now().UTC()}, s.Machine, s.envBinding(e, identity)}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".check-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
