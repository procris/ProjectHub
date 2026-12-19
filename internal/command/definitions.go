// Package command owns inert discovery, planning and explicitly approved runs.
package command

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/procris/ProjectHub/internal/actions"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const Builtin = "builtin/push-git"

type Service struct {
	Store         markdown.Store
	Now           func() time.Time
	mu            sync.Mutex
	trusted       map[string]bool
	beforeJournal func(EventRecord) error
}

func New(s markdown.Store) *Service {
	return &Service{Store: s, Now: func() time.Time { return time.Now().UTC() }, trusted: map[string]bool{}}
}
func (s *Service) Revoke()   { s.mu.Lock(); defer s.mu.Unlock(); clear(s.trusted) }
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func fingerprint(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return digest(b)
}

type Program struct {
	Program string   `yaml:"program"`
	Args    []string `yaml:"args"`
}
type Step struct {
	Use         string `yaml:"use"`
	Command     string `yaml:"command,omitempty"`
	Strategy    string `yaml:"strategy,omitempty"`
	MessageFrom string `yaml:"message_from,omitempty"`
}
type Definition struct {
	Schema                                        int
	Kind, ID, Title, Scope, Executor, Cwd, Select string
	CwdPath                                       string `yaml:"cwd_path,omitempty"`
	OnError                                       string `yaml:"on_error"`
	Program                                       `yaml:",inline"`
	Platforms                                     map[string]Program
	Timeout                                       int      `yaml:"timeout_seconds"`
	Env                                           []string `yaml:"env_allow"`
	Steps                                         []Step
	Disabled                                      bool
	Metadata                                      map[string]any
	Action                                        string            `yaml:"action,omitempty" json:",omitempty"`
	Terminal                                      string            `yaml:"terminal,omitempty" json:",omitempty"`
	Arguments                                     map[string]string `yaml:"arguments,omitempty" json:",omitempty"`
}
type Entry struct {
	Key         string     `json:"command_id"`
	Title       string     `json:"title"`
	Path        string     `json:"path,omitempty"`
	Problem     string     `json:"problem,omitempty"`
	Hash        string     `json:"fingerprint"`
	Description string     `json:"-"`
	Text        string     `json:"-"`
	Repo        string     `json:"repo_id,omitempty"`
	Def         Definition `json:"-"`
}

var variable = regexp.MustCompile(`\$\{([^{}]*)\}`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validProgram(p Program) bool {
	if p.Program == "" || strings.Contains(p.Program, "${") || Safe(p.Program) != p.Program {
		return false
	}
	for _, arg := range p.Args {
		if strings.ContainsRune(arg, 0) || strings.Contains(variable.ReplaceAllString(arg, ""), "${") {
			return false
		}
		for _, m := range variable.FindAllStringSubmatch(arg, -1) {
			if ph, ok := placeholder(m[1]); !ok || !ph.Process {
				return false
			}
		}
	}
	return !interpreter(programName(p.Program)) || len(p.Args) > 0 && literalScript(p.Args[0])
}

func (d Definition) mapped() bool {
	return d.Cwd == "custom" && strings.HasPrefix(d.CwdPath, "root://")
}

func (d Definition) validCwd() bool {
	if d.Cwd != "custom" {
		return d.CwdPath == "" && (d.Cwd == "repo" || d.Cwd == "workspace" && d.Scope == "workspace")
	}
	path := d.CwdPath
	if d.mapped() {
		key, rel, sub := strings.Cut(strings.TrimPrefix(path, "root://"), "/")
		if !sub {
			return ID(key)
		}
		if !ID(key) {
			return false
		}
		path = rel
	}
	if !filepath.IsLocal(path) || strings.ContainsAny(path, `\:`) || strings.Contains(path, "${") || Safe(path) != path {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Decode validates command Markdown against e.Key without filesystem access.
func Decode(e *Entry) string { return decode(e) }

func decode(e *Entry) string {
	head, body, err := markdown.SplitDocument([]byte(e.Text))
	if err != nil {
		return "INVALID_YAML"
	}
	e.Description = body
	dec := yaml.NewDecoder(strings.NewReader(head))
	dec.KnownFields(true)
	var d Definition
	if dec.Decode(&d) != nil {
		return "INVALID_FIELDS"
	}
	e.Def = d
	e.Title = redact(d.Title)
	parts := strings.Split(e.Key, "/")
	if d.Schema != 1 || d.Kind != "command" || d.ID != parts[len(parts)-1] || d.Scope != parts[0] || strings.TrimSpace(d.Title) == "" || Safe(d.Title) != d.Title {
		return "INVALID_SCOPE"
	}
	if d.Disabled {
		return "DISABLED"
	}
	// Check presence too: zero values and empty collections still belong to
	// their declared executor. YAML also coerces non-string scalars to strings.
	var fields map[string]any
	// SplitDocument removes the newline before "---". Restore it for YAML
	// block chomping in arguments without changing legacy decoded values.
	if yaml.Unmarshal([]byte(head+"\n"), &fields) != nil {
		return "INVALID_FIELDS"
	}
	if d.Executor == "prompt" || d.Executor == "internal" {
		return e.Def.validateTemplate(fields, body)
	}
	for _, key := range []string{"action", "terminal", "arguments"} {
		if _, ok := fields[key]; ok {
			return "INVALID_FIELDS"
		}
	}
	if d.Executor == "process" {
		if d.Timeout < 1 || d.Timeout > 86400 || !d.validCwd() || len(d.Steps) > 0 || d.Select != "" || d.OnError != "" {
			return "INVALID_PROCESS"
		}
		for _, name := range d.Env {
			if !envName.MatchString(name) {
				return "INVALID_ENV"
			}
		}
		for osName, p := range d.Platforms {
			if !slices.Contains([]string{"linux", "darwin", "windows"}, osName) || !validProgram(p) {
				return "INVALID_PLATFORM"
			}
		}
		if override, ok := d.Platforms[runtime.GOOS]; ok {
			e.Def.Program = override
		}
		if !validProgram(e.Def.Program) || d.Program.Program != "" && !validProgram(d.Program) {
			return "INVALID_PROGRAM"
		}
		return ""
	}
	if d.Executor != "workflow" || len(d.Steps) == 0 || d.OnError != "stop" || d.Select != "changed_repositories" && d.Select != "explicit" || d.Cwd != "" || d.CwdPath != "" || d.Timeout != 0 || d.Program.Program != "" || len(d.Args)+len(d.Env)+len(d.Platforms) > 0 {
		return "INVALID_WORKFLOW"
	}
	stage := -1
	for _, st := range d.Steps {
		if st.Use == "process" {
			if st.Command == "" || stage >= 3 || st.Strategy != "" || st.MessageFrom != "" {
				return "INVALID_STEP"
			}
			continue
		}
		n := slices.Index([]string{"preflight", "bump", "validate", "commit", "push"}, st.Use)
		if n < 0 || n <= stage || st.Command != "" || st.Strategy != "" && (n != 1 || st.Strategy != "patch") || st.MessageFrom != "" && (n != 3 || st.MessageFrom != "user") || n == 4 && stage != 3 {
			return "INVALID_STEP"
		}
		stage = n
	}
	return ""
}

func (d *Definition) validateTemplate(fields map[string]any, body string) string {
	for key := range fields {
		switch key {
		case "schema", "kind", "id", "title", "scope", "executor", "disabled", "metadata":
		case "cwd", "cwd_path", "terminal":
			if d.Executor != "prompt" {
				return "INVALID_FIELDS"
			}
		case "action", "arguments":
			if d.Executor != "internal" {
				return "INVALID_FIELDS"
			}
		default:
			return "INVALID_FIELDS"
		}
	}
	if d.Executor == "prompt" {
		if !d.validCwd() || d.Terminal != "separate" || strings.TrimSpace(body) == "" {
			return "INVALID_PROMPT"
		}
		if _, err := render(body, nil, true); err != nil {
			return err.Error()
		}
		return ""
	}
	a, ok := actions.Lookup(d.Action)
	if !ok || !a.Saved || (d.Action != a.ID && d.Action != a.Phrase) {
		return "INVALID_ACTION"
	}
	if raw, present := fields["arguments"]; present {
		args, ok := raw.(map[string]any)
		if !ok {
			return "INVALID_ARGUMENTS"
		}
		d.Arguments = make(map[string]string, len(args))
		for name, v := range args {
			value, ok := v.(string)
			if !ok {
				return "INVALID_ARGUMENTS"
			}
			d.Arguments[name] = value
		}
	}
	if actions.Validate(a, d.Arguments, false) != nil {
		return "INVALID_ARGUMENTS"
	}
	if (a.Phrase == "create task" || a.Phrase == "create workspace-task") && strings.TrimSpace(d.Arguments["title"]) == "" {
		return "Title is required"
	}
	for _, text := range d.Arguments {
		if _, err := render(text, nil, true); err != nil {
			return err.Error()
		}
	}
	return ""
}

func identity(project, repo, id, scope string) (string, string, error) {
	if !ID(id) || !ID(project) && !(project == "" && scope == "workspace") {
		return "", "", errors.New("INVALID_ID")
	}
	base := "projects/" + project + "/commands/"
	switch scope {
	case "workspace":
		return "workspace/" + id, "commands/" + id + ".md", nil
	case "project":
		return "project/" + project + "/" + id, base + id + ".md", nil
	case "repo":
		if ID(repo) {
			return "repo/" + project + "/" + repo + "/" + id, base + repo + "/" + id + ".md", nil
		}
	}
	return "", "", errors.New("INVALID_SCOPE")
}
func (s *Service) Save(project, repo, id, scope, text, hash string) error {
	key, path, err := identity(project, repo, id, scope)
	if err != nil {
		return err
	}
	if project != "" {
		p := s.Store.Load().Find(project)
		if p == nil || scope == "repo" && p.Repo(repo) == nil {
			return errors.New("INVALID_SCOPE")
		}
	}
	e := Entry{Key: key, Text: text}
	if code := decode(&e); code != "" && code != "DISABLED" {
		return errors.New(code)
	}
	return s.Store.WriteCommandFile(path, hash, text)
}
func definitionPath(key string) string {
	parts := strings.Split(key, "/")
	var project, repo string
	switch {
	case len(parts) == 2 && parts[0] == "workspace":
		project = "workspace"
	case len(parts) == 3 && parts[0] == "project":
		project = parts[1]
	case len(parts) == 4 && parts[0] == "repo":
		project, repo = parts[1], parts[2]
	default:
		return ""
	}
	_, path, _ := identity(project, repo, parts[len(parts)-1], parts[0])
	return path
}

func (s *Service) Delete(e Entry) error {
	if e.Path == "" || e.Path != definitionPath(e.Key) || e.Hash == "" {
		return errors.New("READ_ONLY")
	}
	return s.deleteWithHistory(e.Key, e.Path, e.Hash)
}

func (s *Service) MissingDefinition(key string) bool {
	path := definitionPath(key)
	if path == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.Store.Home, path))
	return errors.Is(err, fs.ErrNotExist)
}

func (s *Service) DeleteOrphanHistory(key string) error {
	if !s.MissingDefinition(key) {
		return errors.New("READ_ONLY")
	}
	return s.deleteWithHistory(key, definitionPath(key), "")
}
func (s *Service) Disable(e Entry) error {
	return s.setDisabled(e, true)
}
func (s *Service) Enable(e Entry) error {
	return s.setDisabled(e, false)
}
func (s *Service) setDisabled(e Entry, disabled bool) error {
	if e.Path == "" || e.Hash == "" {
		return errors.New("READ_ONLY")
	}
	nl := "\n"
	if strings.HasPrefix(e.Text, "---\r\n") {
		nl = "\r\n"
	}
	head, body, err := markdown.SplitDocument([]byte(e.Text))
	if err != nil {
		return err
	}
	re := regexp.MustCompile(`(?m)^disabled:[ \t]*[^#\r\n \t]*`)
	field := "disabled: false"
	if disabled {
		field = "disabled: true"
	}
	if re.MatchString(head) {
		head = re.ReplaceAllString(head, field)
	} else {
		head += nl + field
	}
	e.Text = "---" + nl + head + nl + "---" + nl + body
	if !disabled {
		// Disabled definitions skip executor validation during discovery.
		if code := decode(&e); code != "" {
			return errors.New(code)
		}
	}
	return s.Store.WriteCommandFile(e.Path, e.Hash, e.Text)
}
func (s *Service) List(p *Project) []Entry {
	b := Entry{Key: Builtin, Title: "push git", Hash: digest([]byte("push-git:1")), Def: Definition{Executor: "workflow", Select: "changed_repositories"}}
	for _, use := range []string{"preflight", "bump", "validate", "commit", "push"} {
		b.Def.Steps = append(b.Def.Steps, Step{Use: use})
	}
	out := []Entry{b}
	if p == nil || !ID(p.ID) {
		return nil
	}
	root, err := os.OpenRoot(s.Store.Home)
	if err != nil {
		return out
	}
	defer root.Close()
	discover := func(scope, repo string) {
		_, sample, _ := identity(p.ID, repo, "sample", scope)
		dir := strings.TrimSuffix(sample, "/sample.md")
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, Entry{Path: dir, Title: scope, Problem: "UNREADABLE"})
			return
		}
		for _, file := range entries {
			id, ok := strings.CutSuffix(file.Name(), ".md")
			if !ok {
				continue
			}
			key, path, err := identity(p.ID, repo, id, scope)
			e := Entry{Key: key, Path: path, Title: Safe(id), Repo: repo}
			info, statErr := file.Info()
			if err != nil || statErr != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
				e.Problem = "INVALID_FILE"
				e.Path = Safe(dir + "/" + file.Name())
			} else if data, err := root.ReadFile(path); err != nil {
				e.Problem = "UNREADABLE"
			} else {
				e.Text = string(data)
				e.Hash = digest(data)
				e.Problem = decode(&e)
				if e.Problem == "" && e.Def.Executor == "process" {
					if _, err := binary(e.Def.Program.Program, s.Store.Home); err != nil {
						e.Problem = "PROGRAM_UNAVAILABLE"
						if programName(e.Def.Program.Program) == "bash" {
							e.Problem = "BASH_UNAVAILABLE"
						}
					}
				}
			}
			out = append(out, e)
		}
	}
	discover("workspace", "")
	discover("project", "")
	for _, r := range p.Active() {
		discover("repo", r.ID)
	}
	for i, e := range out {
		if e.Problem != "" {
			continue
		}
		for _, step := range e.Def.Steps {
			if step.Use == "process" {
				q, err := lookup(out, step.Command)
				if err != nil || q.Key != step.Command || q.Problem != "" || q.Def.Executor != "process" {
					out[i].Problem = "INVALID_REFERENCE"
				}
			}
		}
	}
	return out
}
func lookup(entries []Entry, key string) (Entry, error) {
	var matches []string
	var found Entry
	for _, e := range entries {
		if key == e.Key && key != "" {
			return e, nil
		}
		if strings.EqualFold(key, e.Title) && key != "" {
			found = e
			matches = append(matches, e.Key)
		}
	}
	if len(matches) == 1 {
		return found, nil
	}
	if len(matches) > 1 {
		return Entry{}, fmt.Errorf("%s: %s", i18n.T("Ambiguous command"), strings.Join(matches, ", "))
	}
	return Entry{}, errors.New(i18n.T("Unknown command"))
}

type Approve func(context.Context, Review) bool
