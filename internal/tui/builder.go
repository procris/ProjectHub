package tui

import (
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/procris/ProjectHub/internal/command"
	"github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
)

const (
	cmdPreset = iota
	cmdID
	cmdTitle
	cmdScope
	cmdRepo
	cmdCwd
	cmdPath
	cmdExecutor
	cmdProgram
	cmdCustom
	cmdArgs
	cmdTimeout
	cmdEnv
	cmdPlatforms
	cmdSelect
	cmdError
	cmdSteps
	cmdMarkdown
)

func (b *commandDraft) load(raw string, d command.Definition) {
	b.raw, b.baseline, b.def = raw, d, d
	b.def.Args = slices.Clone(d.Args)
	b.def.Steps = slices.Clone(d.Steps)
	b.def.Platforms = maps.Clone(d.Platforms)
}

func (m *Model) commandBuilder(p *domain.Project, e command.Entry) {
	b := &commandDraft{original: e, repo: e.Repo}
	if e.Key != "" {
		d, err := b.parse(e.Text, e.Repo)
		if err != nil {
			m.details(i18n.T("Read-only command"), err.Error(), e.Path, e.Text)
			return
		}
		b.load(e.Text, d)
	} else {
		b.def = command.Definition{Schema: 1, Kind: "command", Scope: "project", Executor: "process", Cwd: "repo", Timeout: 300}
	}
	repos := p.Active()
	if b.repo == "" && len(repos) == 1 {
		b.repo = repos[0].ID
	}
	programs := []string{"bash", "sh", "python", "node", "go"}
	for _, item := range m.entries {
		name := item.Def.Program.Program
		if name != "" && name != "custom" && !slices.Contains(programs, name) {
			programs = append(programs, name)
		}
	}
	values := func() []string {
		t := b.def
		program, custom := t.Program.Program, ""
		if !slices.Contains(programs, program) {
			program, custom = "custom", program
		}
		preset := "Blank process"
		if t.Executor == "workflow" {
			preset = "Existing workflow"
		} else if b.raw != "" {
			preset = "Existing process"
		}
		var steps, overrides []string
		for _, step := range t.Steps {
			steps = append(steps, strings.TrimSpace(step.Use+" "+step.Command+step.Strategy+step.MessageFrom))
		}
		for _, name := range slices.Sorted(maps.Keys(t.Platforms)) {
			p := t.Platforms[name]
			overrides = append(overrides, f("%s: %s %q", name, p.Program, p.Args))
		}
		return []string{preset, t.ID, t.Title, t.Scope, b.repo, t.Cwd, t.CwdPath, t.Executor, program, custom,
			f("%q", t.Args), strconv.Itoa(t.Timeout), strings.Join(t.Env, ", "), strings.Join(overrides, " · "),
			t.Select, t.OnError, strings.Join(steps, " → "), "Ctrl+E"}
	}
	labels := []string{"Preset", "ID (blank: generate from title)", "Title", "Definition scope", "Repository (owner or preview target)", "Working directory", "cwd_path · subdirectory / root://", "Executor", "Program", "Custom executable", "Arguments", "Timeout (seconds)", "Environment names (comma-separated)", "Platform overrides", "Selection", "On error", "Steps", "Markdown"}
	for i := range labels {
		labels[i] = i18n.T(labels[i])
	}
	initial := values()
	m.form(i18n.T("Command definition"), labels, initial, nil)
	d := m.modal
	set := func(i int, s string) { d.fields[i].input.SetValue(s) }
	get := func(i int) string { return d.fields[i].input.Value() }
	presets := []string{"Blank process", "Bash script", "New workflow"}
	if b.raw != "" {
		presets = append([]string{initial[0]}, presets...)
	}
	d.choices(cmdPreset, presets...)
	d.fields[cmdPreset].options[slices.Index(presets, "Bash script")].help = i18n.T("Requires Bash. Use a local script under cwd, e.g. scripts/check.sh, then --verbose as a separate argument. No -c.")
	d.choices(cmdScope, "project", "workspace", "repo")
	for i := range d.fields[cmdScope].options {
		d.fields[cmdScope].options[i].help = i18n.T("Scope controls where the command is saved. Working directory controls where it runs.")
	}
	d.choices(cmdRepo, "")
	for _, r := range repos {
		d.fields[cmdRepo].options = append(d.fields[cmdRepo].options, choice{id: r.ID, caption: r.Title + " · " + r.ID, help: r.Path})
	}
	d.choices(cmdExecutor, "process", "workflow")
	d.fields[cmdExecutor].options[0].help = i18n.T("Run one executable with separate arguments")
	d.fields[cmdExecutor].options[1].help = i18n.T("Run a sequence of validated steps")
	d.choices(cmdProgram, append(programs, "custom")...)
	for i, opt := range d.fields[cmdProgram].options {
		if opt.id != "custom" {
			if _, err := exec.LookPath(opt.id); err != nil {
				d.fields[cmdProgram].options[i].help = i18n.T("Executable unavailable on this host") + ": " + opt.id
			}
		}
	}
	d.choices(cmdSelect, "explicit", "changed_repositories")
	d.choices(cmdError, "stop")
	refresh := func() {
		d.choices(cmdCwd, "repo", "custom")
		if get(cmdScope) == "workspace" {
			d.choices(cmdCwd, "repo", "custom", "workspace")
		}
		for _, i := range []int{cmdArgs, cmdPlatforms, cmdSteps, cmdMarkdown} {
			value := get(i)
			d.fields[i].options = []choice{{id: value, caption: value + " ↵"}}
		}
		d.hint = i18n.T("Ctrl+E Markdown · Ctrl+F Script · Ctrl+D Resolved cwd")
		if get(cmdExecutor) == "workflow" {
			d.hint = "Ctrl+E Markdown"
		}
	}
	refresh()
	d.hidden = func(i int) bool {
		workflow := get(cmdExecutor) == "workflow"
		switch i {
		case cmdRepo:
			return get(cmdScope) != "repo" && (workflow || get(cmdCwd) == "workspace" || get(cmdCwd) == "custom" && strings.HasPrefix(get(cmdPath), "root://"))
		case cmdPath:
			return workflow || get(cmdCwd) != "custom"
		case cmdCustom:
			return workflow || get(cmdProgram) != "custom"
		case cmdSelect, cmdError, cmdSteps:
			return !workflow
		case cmdCwd, cmdProgram, cmdArgs, cmdTimeout, cmdEnv, cmdPlatforms:
			return workflow
		}
		return false
	}
	preset, executor := initial[0], initial[cmdExecutor]
	d.changed = func(i int) tea.Cmd {
		if i == cmdScope && get(i) != "workspace" && get(cmdCwd) == "workspace" {
			set(cmdCwd, "repo")
		}
		if i != cmdPreset && i != cmdExecutor {
			refresh()
			return nil
		}
		target := get(i)
		if i == cmdExecutor && target == executor || i == cmdPreset && target == preset {
			return nil
		}
		set(cmdPreset, preset)
		set(cmdExecutor, executor)
		apply := func() tea.Cmd {
			m.modal = d
			preset = target
			if i == cmdExecutor {
				preset = map[string]string{"workflow": "New workflow", "process": "Blank process"}[target]
			}
			if strings.HasPrefix(preset, "Existing ") {
				b.load(b.raw, b.baseline)
			} else {
				b.def = command.Definition{Schema: 1, Kind: "command", Scope: get(cmdScope), Executor: "process", Cwd: "repo", Timeout: 300, Metadata: b.def.Metadata, Disabled: b.def.Disabled}
				switch preset {
				case "Bash script":
					b.def.Program = command.Program{Program: "bash", Args: []string{"scripts/check.sh", "--verbose"}}
					if get(cmdTitle) == "" {
						set(cmdTitle, "Run repository checks")
					}
					if get(cmdID) == "" && e.Key == "" {
						set(cmdID, "check-script")
					}
				case "New workflow":
					b.def.Executor, b.def.Select, b.def.OnError = "workflow", "explicit", "stop"
					b.def.Steps = []command.Step{{Use: "preflight"}}
				}
			}
			executor = b.def.Executor
			set(cmdPreset, preset)
			a := values()
			for j := cmdCwd; j < cmdMarkdown; j++ {
				set(j, a[j])
			}
			refresh()
			return nil
		}
		if b.raw != "" || executor == "workflow" || get(cmdProgram) != "custom" || get(cmdCustom) != "" || len(b.def.Args)+len(b.def.Platforms) > 0 || get(cmdEnv) != "" || get(cmdCwd) != "repo" || get(cmdTimeout) != "300" {
			m.confirm(i18n.T("Replace executor settings?"), i18n.T("Arguments, overrides and steps will be reset"), apply)
			return nil
		}
		return apply()
	}
	d.save = func(s []string) tea.Cmd {
		t, err := b.definition(s)
		if err != nil {
			d.err = err.Error()
			return nil
		}
		raw, err := b.source(t)
		if err == nil {
			_, err = b.parse(raw, s[cmdRepo])
		}
		if err != nil {
			d.err = err.Error()
			return nil
		}
		repo := ""
		if t.Scope == "repo" {
			repo = s[cmdRepo]
			if repo == "" {
				d.err = i18n.T("Choose repository")
				d.focus(cmdRepo)
				return nil
			}
		}
		return m.write(func() error { return m.app.Commands.Save(p.ID, repo, t.ID, t.Scope, raw, e.Hash) })
	}
	d.actions["ctrl+e"] = func() tea.Cmd {
		s := d.values()
		t, err := b.definition(s)
		if err != nil {
			d.err = err.Error()
			return nil
		}
		raw, err := b.source(t)
		if err != nil {
			d.err = err.Error()
			return nil
		}
		d.focus(cmdMarkdown)
		d.err = ""
		ed := &b.editor
		ed.original, ed.source, ed.err = raw, raw, ""
		ed.apply = func(src string) error {
			parsed, err := b.parse(src, s[cmdRepo])
			if err != nil {
				return err
			}
			b.repo = s[cmdRepo]
			b.load(src, parsed)
			a := values()
			preset, executor = a[0], parsed.Executor
			if !slices.Contains(presets, preset) {
				presets = append(presets, preset)
				d.fields[cmdPreset].options = append(d.fields[cmdPreset].options, choice{id: preset, caption: i18n.T(preset)})
			}
			for j := 0; j < cmdMarkdown; j++ {
				set(j, a[j])
			}
			if src != e.Text {
				set(cmdMarkdown, "Ctrl+E *")
			} else {
				set(cmdMarkdown, "Ctrl+E")
			}
			refresh()
			return nil
		}
		d.editor = ed
		return nil
	}
	d.onKey = func(k string, msg tea.Msg) bool {
		if k != "enter" && k != " " && k != "space" && k != "left" && k != "right" {
			return false
		}
		update := func() {
			a := values()
			for _, i := range []int{cmdArgs, cmdPlatforms, cmdSteps} {
				set(i, a[i])
			}
			refresh()
		}
		switch d.idx {
		case cmdMarkdown:
			d.actions["ctrl+e"]()
		case cmdArgs:
			m.argumentRows(&b.def.Args, update)
		case cmdSteps:
			m.workflowRows(&b.def.Steps, update)
		case cmdPlatforms:
			m.platformRows(&b.def, update)
		default:
			return false
		}
		return true
	}
	b.cwdActions(m, p, d, func() { set(cmdArgs, values()[cmdArgs]); refresh() })
}
