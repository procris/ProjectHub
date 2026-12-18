package tui

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/platform"
)

func builderRows[T any](m *Model, title string, rows *[]T, caption func(T) string, edit func(*T, func(T)), update func()) {
	parent := m.modal
	var show func(int)
	show = func(idx int) {
		lines := make([]string, 0, len(*rows)+1)
		for i, item := range *rows {
			lines = append(lines, f("%d · %s", i+1, caption(item)))
		}
		lines = append(lines, "+ "+i18n.T("Add"))
		m.menu(title, lines, func(i int) tea.Cmd {
			var old *T
			if i < len(*rows) {
				old = &(*rows)[i]
			}
			edit(old, func(next T) {
				if old == nil {
					*rows = append(*rows, next)
				} else {
					*old = next
				}
				update()
				show(i)
			})
			return nil
		})
		menu := m.modal
		menu.idx, menu.prev = idx, parent
		menu.hint = i18n.T("D Remove · Ctrl+↑/↓ Move")
		menu.actions["d"] = func() tea.Cmd {
			i := menu.idx
			if i < len(*rows) {
				*rows = slices.Delete(*rows, i, i+1)
				update()
				show(i)
			}
			return nil
		}
		for key, delta := range map[string]int{"ctrl+up": -1, "ctrl+down": 1} {
			menu.actions[key] = func() tea.Cmd {
				i, j := menu.idx, menu.idx+delta
				if i < len(*rows) && j >= 0 && j < len(*rows) {
					a := *rows
					a[i], a[j] = a[j], a[i]
					update()
					show(j)
				}
				return nil
			}
		}
	}
	show(0)
}

func (m *Model) argumentRows(args *[]string, update func(), context builderContext) {
	builderRows(m, i18n.T("Arguments"), args, func(s string) string { return fmt.Sprintf("%q", s) }, func(old *string, commit func(string)) {
		menu := m.modal
		s := ""
		if old != nil {
			s = *old
		}
		m.form(i18n.T("Arguments"), []string{i18n.T("One argument (spaces preserved)")}, []string{s}, func(a []string) tea.Cmd { commit(a[0]); return nil })
		m.modal.prev = menu
		m.insertAction(context, true)
	}, update)
}

func (m *Model) workflowRows(steps *[]command.Step, update func()) {
	builderRows(m, i18n.T("Steps"), steps, func(s command.Step) string { return s.Use + " " + s.Command + " " + s.Strategy + " " + s.MessageFrom }, func(old *command.Step, commit func(command.Step)) {
		menu := m.modal
		s := command.Step{Use: "preflight"}
		if old != nil {
			s = *old
		}
		m.form(i18n.T("Steps"), []string{"use", "command", "strategy", "message_from"}, []string{s.Use, s.Command, s.Strategy, s.MessageFrom}, func(a []string) tea.Cmd {
			st := command.Step{Use: a[0]}
			switch st.Use {
			case "process":
				st.Command = a[1]
			case "bump":
				st.Strategy = a[2]
			case "commit":
				st.MessageFrom = a[3]
			}
			commit(st)
			return nil
		})
		d := m.modal
		d.prev = menu
		d.choices(0, "preflight", "process", "bump", "validate", "commit", "push")
		for _, e := range m.entries {
			if e.Def.Executor == "process" && e.Problem == "" {
				d.fields[1].options = append(d.fields[1].options, choice{id: e.Key, caption: e.Title + " · " + e.Key})
			}
		}
		d.choices(2, "", "patch")
		d.choices(3, "", "user")
		d.hidden = func(i int) bool {
			return i > 0 && i < 4 && d.fields[0].input.Value() != []string{"", "process", "bump", "commit"}[i]
		}
	}, update)
}

func (m *Model) platformRows(def *command.Definition, update func(), context builderContext) {
	parent := m.modal
	var items []choice
	for _, name := range []string{"linux", "darwin", "windows"} {
		items = append(items, choice{id: name, caption: name + " · " + def.Platforms[name].Program})
	}
	m.pick(i18n.T("Platform overrides"), "", items, func(name string) tea.Cmd {
		p := def.Platforms[name]
		p.Args = slices.Clone(p.Args)
		m.form(name, []string{i18n.T("Program"), i18n.T("Arguments")}, []string{p.Program, f("%q", p.Args)}, func(a []string) tea.Cmd {
			p.Program = a[0]
			if p.Program == "" {
				delete(def.Platforms, name)
			} else {
				if def.Platforms == nil {
					def.Platforms = map[string]command.Program{}
				}
				def.Platforms[name] = p
			}
			m.modal = parent
			update()
			return nil
		})
		d := m.modal
		d.prev = parent
		d.hint = i18n.T("Clear program to remove override")
		d.choices(1, d.fields[1].input.Value())
		d.onKey = func(k string, _ tea.Msg) bool {
			if k == "enter" && d.idx == 1 {
				m.argumentRows(&p.Args, func() { s := f("%q", p.Args); d.fields[1].input.SetValue(s); d.choices(1, s) }, context)
				return true
			}
			return false
		}
		return nil
	})
}

func (b *commandDraft) cwdActions(m *Model, p *domain.Project, d *dialog, update func()) {
	for _, key := range []string{"ctrl+d", "ctrl+f"} {
		d.actions[key] = func() tea.Cmd {
			s := d.values()
			if s[cmdExecutor] != "process" && !(key == "ctrl+d" && s[cmdExecutor] == "prompt") {
				return nil
			}
			var binding, base, sub string
			switch {
			case s[cmdCwd] == "workspace":
				binding, base = "workspace", m.app.Home
			case s[cmdCwd] == "custom" && strings.HasPrefix(s[cmdPath], "root://"):
				binding, base = s[cmdPath], s[cmdPath]
			default:
				r := p.Repo(s[cmdRepo])
				if r == nil {
					d.err = i18n.T("Choose repository")
					return nil
				}
				base, binding = r.Path, r.ID+" · "+r.Path
				if s[cmdCwd] == "custom" {
					sub = s[cmdPath]
					if !fs.ValidPath(sub) || !filepath.IsLocal(sub) || strings.ContainsAny(sub, `:\`) {
						d.err = "INVALID_CWD"
						return nil
					}
					binding += "/" + sub
				}
			}
			dir, err := platform.Resolve(base, m.C.Machine.Roots)
			if err != nil {
				d.err = err.Error()
				return nil
			}
			if key == "ctrl+d" {
				m.details(i18n.T("Working directory"), binding, filepath.Join(dir, sub))
				m.modal.prev = d
				return nil
			}
			if !filepath.IsAbs(dir) {
				d.err = "INVALID_CWD"
				return nil
			}
			m.scriptPicker(dir, sub, "", func(path string) {
				if len(b.def.Args) == 0 {
					b.def.Args = []string{path}
				} else {
					b.def.Args[0] = path
				}
				update()
			})
			return nil
		}
	}
}

// Reopen beneath the approved directory on every selection. Never follow
// a directory entry outside the selected cwd, even if it is replaced.
func (m *Model) scriptPicker(dir, sub, prefix string, commit func(string)) {
	parent := m.modal
	root, err := os.OpenRoot(dir)
	if err != nil {
		parent.err = err.Error()
		return
	}
	defer root.Close()
	if sub != "" {
		root, err = root.OpenRoot(sub)
		if err != nil {
			parent.err = err.Error()
			return
		}
		defer root.Close()
	}
	items, err := fs.ReadDir(root.FS(), filepath.ToSlash(filepath.Clean(prefix)))
	if err != nil {
		parent.err = err.Error()
		return
	}
	var files []choice
	if prefix != "" {
		files = append(files, choice{id: "../", caption: "../"})
	}
	for _, item := range items {
		name := item.Name()
		if name == ".git" || domain.Safe(name) != name {
			continue
		}
		if item.IsDir() {
			name += "/"
		} else if !item.Type().IsRegular() {
			continue
		}
		files = append(files, choice{id: name, caption: name})
	}
	m.pick(i18n.T("Bash script")+" · "+prefix, "", files, func(name string) tea.Cmd {
		switch {
		case name == "../":
			up, _ := filepath.Split(strings.TrimSuffix(prefix, "/"))
			m.scriptPicker(dir, sub, up, commit)
		case strings.HasSuffix(name, "/"):
			m.scriptPicker(dir, sub, prefix+name, commit)
		default:
			commit(prefix + name)
		}
		return nil
	})
}
