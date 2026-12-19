package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/procris/ProjectHub/internal/actions"
	"github.com/procris/ProjectHub/internal/command"
	. "github.com/procris/ProjectHub/internal/domain"
	"github.com/procris/ProjectHub/internal/i18n"
	"github.com/procris/ProjectHub/internal/storage/markdown"
	"slices"
	"strings"
)

func (m *Model) builtin(phrase string, p *Project) tea.Cmd {
	a, ok := actions.Lookup(phrase)
	if !ok {
		return m.notify(i18n.T("Unknown action"))
	}
	return m.route(a, nil, p)
}
func (m *Model) actionReason(a actions.Action, id string) string {
	switch a.Context {
	case "checked projects":
		if len(m.picks) == 0 {
			return i18n.T("Select projects with Space")
		}
	case "running operation":
		if m.cancelRun == nil {
			return i18n.T("No running operation")
		}
	case "text selection":
		if m.copyBuffer == "" {
			return i18n.T("Select text first")
		}
	}
	if !strings.HasPrefix(a.Context, "project") {
		return ""
	}
	p := m.C.Find(id)
	if p == nil {
		return i18n.T("Select a project")
	}
	if p.Stage == "archived" || p.Invalid {
		return i18n.T("Project unavailable")
	}
	switch a.Context {
	case "project task":
		if len(p.Tasks) == 0 {
			return i18n.T("Create a task first")
		}
	case "project endpoint":
		if len(p.Endpoints) == 0 {
			return i18n.T("Add an endpoint first")
		}
	case "project stream":
		if len(tracked(p)) == 0 {
			return i18n.T("Enable release tracking first")
		}
	case "project repository", "project commit":
		if len(p.Active()) == 0 {
			return i18n.T("Add a repository first")
		}
	}
	return ""
}

func (m *Model) dispatchAction(a actions.Action, args map[string]string, id string) tea.Cmd {
	fail := func(msg string) tea.Cmd {
		if m.modal != nil {
			return m.bad(errors.New(msg))
		}
		return m.notify(msg)
	}
	if err := actions.Validate(a, args, false); err != nil {
		return fail(err.Error())
	}
	if explicit := args["project"]; explicit != "" {
		id = explicit
		if m.C.Find(id) == nil {
			var matches []string
			for _, p := range m.C.Projects {
				if strings.EqualFold(p.Title, id) {
					matches = append(matches, p.ID)
				}
			}
			if len(matches) != 1 {
				return fail(i18n.T("Unknown or ambiguous project. Use its ID"))
			}
			id = matches[0]
		}
	}
	p := m.C.Find(id)
	if strings.HasPrefix(a.Context, "project") {
		if p != nil && m.deferred != nil {
			fresh := m.deferred.c.Find(id)
			if fresh == nil || fresh.Stage == "archived" || fresh.Hash != p.Hash {
				return fail(i18n.T("Project changed. Refresh and retry"))
			}
			p = fresh
		}
		if p != nil && args["project"] == "" && m.project == "" && !slices.ContainsFunc(m.visible(), func(q *Project) bool { return q.ID == id }) {
			return fail(i18n.T("Project unavailable"))
		}
	}
	if reason := m.actionReason(a, id); reason != "" {
		return fail(reason)
	}
	m.modal = nil
	return m.route(a, args, p)
}

// Contextual operations enter the same owning picker or review as a direct
// gesture. The command line never supplies confirmation or an implicit row.
func (m *Model) route(a actions.Action, args map[string]string, p *Project) tea.Cmd {
	phrase := a.Phrase
	switch phrase {
	case "create project":
		m.editProject(nil)
	case "create task":
		m.editTask(p, nil)
		for k, i := range map[string]int{"title": 0, "status": 1, "priority": 2, "body": 5} {
			if v, ok := args[k]; ok {
				m.modal.fields[i].input.SetValue(v)
			}
		}
	case "create workspace-task":
		t := WorkspaceTask{Meta: Meta{Doc: markdown.Fresh("workspace_task"), Title: args["title"]}, Status: "todo", Priority: "normal"}
		t.Body = args["body"]
		if args["priority"] != "" {
			t.Priority = args["priority"]
		}
		if args["status"] != "" {
			t.Status = args["status"]
		}
		m.editWorkspaceTask(t)
	case "create resource":
		m.editDoc(p, nil)
	case "create repository":
		m.editRepo(p, nil)
	case "create env":
		m.editEnv(p, nil)
	case "edit project":
		m.editProject(p)
	case "open project":
		m.goPage(p, "1", 0)
	case "open relationships":
		m.goPage(p, "5", 0)
	case "open workspace tasks":
		m.workspaceTasks("")
	case "open tasks", "open board", "open list", "filter tasks", "move task":
		m.goPage(p, "3", 0)
		m.board = phrase == "open board" || phrase == "move task"
		if phrase == "filter tasks" {
			m.filterDialog(true)
		}
	case "open history", "filter history", "open event":
		m.goPage(p, "7", 0)
	case "create decision":
		m.newDecision(p, "", "")
	case "open agent":
		m.agentChooser(p)
	case "open opencode":
		m.interactiveRepos(p)
	case "open commands":
		m.commandScope = nil
		m.loadCommands(p)
		m.goPage(p, "6", 0)
	case "run command":
		if key := args["command"]; key != "" {
			m.preview(command.Request{Project: p.ID, Name: key}, nil)
		} else {
			m.palette(p, nil)
		}
	case "open settings":
		m.settings()
	case "edit roots":
		m.editRoots()
	case "open help":
		m.helpDialog()
	case "open attention", "open reason":
		m.attention()
	case "refresh catalog":
		return m.scan()
	case "cycle theme":
		m.theme = (m.theme + 1) % 3
	case "copy selection":
		return m.copyText(m.copyBuffer)
	case "toggle native selection":
		m.nativeMouse = !m.nativeMouse
	case "cancel run":
		m.cancelRun()
	case "open actions", "browse actions":
		m.openActionInput(p)
		if phrase == "browse actions" {
			in := m.modal.actionInput
			in.reference = &actionLine{}
			in.filterReference()
		}
	case "quit":
		m.confirm(i18n.T("Quit ProjectHub?"), "", func() tea.Cmd { return tea.Quit })
	case "go back", "open catalog":
		m.home()
		m.restore()
	case "open catalog actions":
		m.actions()
	case "create starter":
		m.newStarter()
	case "resume project":
		return m.resumeProject(p)
	case "search projects":
		m.search()
		if q, ok := args["query"]; ok {
			m.modal.fields[0].input.SetValue(q)
			m.query = q
			m.validateQuery()
		}
	case "filter projects", "choose version":
		m.filterDialog(false)
	case "explain match", "open match":
		i := slices.IndexFunc(m.visible(), func(q *Project) bool { return q.ID == p.ID })
		if i < 0 {
			return m.notify(i18n.T("Project unavailable"))
		}
		old := m.row
		m.row = i
		m.why()
		m.row = old
	case "discover projects", "group projects", "exclude candidate":
		m.discoveryForm()
	case "import tasks", "add mapping":
		m.importIntro()
	case "document permissions":
		m.permissions()
	case "rebuild index":
		return m.refreshIndex(true)
	case "set resume threshold":
		m.resumeSettings()
	case "select projects":
		m.selectProjects()
	case "select matching", "select page":
		m.selectProjects()
		rows := m.visible()
		if phrase == "select page" {
			start, end := m.catalogRange(len(rows))
			rows = rows[start:end]
		}
		m.addProjects(rows)
	case "toggle project":
		m.selectProjects()
		m.toggleProject(m.row)
	case "clear selection":
		m.picks = nil
	case "discard selection":
		m.selectionUI = selectionUI{}
	case "open inbox", "search inbox", "open idea":
		m.inbox("")
	case "open batches":
		m.batches("")
	case "capture idea":
		m.ideaForm(Idea{})
	case "list repositories":
		m.objects(p, 1)
	case "list resources":
		m.objects(p, 2)
	case "open env", "edit env", "check ssh":
		m.envList(p)
	case "open releases", "release status", "open plans", "open jobs", "filter releases", "delivery details", "delivery actions", "delivery command":
		m.goPage(p, "2", 0)
		if phrase == "open jobs" {
			m.releaseView = "jobs"
		} else if phrase == "open plans" || strings.HasPrefix(phrase, "delivery ") {
			m.releaseView = "plans"
		}
		if phrase == "filter releases" {
			m.filterTargets(p)
		}
	case "create plan":
		m.newPlan(p)
	case "release history", "void release":
		m.releaseHistory(p)
	case "record release", "fill branch tip":
		var rows []Repo
		var names []string
		for _, r := range tracked(p) {
			key := r.Stream(p.ID).Key() + "/" + r.Release.Target + "/" + r.Release.Criterion
			if args["repo"] != "" && args["repo"] != r.ID || args["stream"] != "" && args["stream"] != key {
				continue
			}
			rows = append(rows, r)
			names = append(names, r.Title+" · "+key)
		}
		if len(rows) == 1 {
			m.release(p, rows[0])
		} else {
			m.menu(i18n.T("Choose release stream"), names, func(i int) tea.Cmd { m.release(p, rows[i]); return nil })
		}
	case "open repository", "edit repository", "diagnose repository", "recheck repository", "copy diagnostic", "open folder", "unlink repository", "copy sha", "open git history":
		var rows []Repo
		var names []string
		for _, r := range p.Active() {
			if args["repo"] == "" || args["repo"] == r.ID {
				rows = append(rows, r)
				names = append(names, r.Title+" · "+r.ID)
			}
		}
		choose := func(i int) tea.Cmd {
			r := rows[i]
			switch phrase {
			case "edit repository":
				m.editRepo(p, &r)
			case "diagnose repository", "copy diagnostic", "recheck repository":
				m.diagnoseRepo(p, r)
			case "unlink repository":
				m.unlink(p, 1, r.ID)
			case "copy sha", "open git history":
				m.gitHistory(r.Title, r.Log)
			default:
				m.repoDetail(p, r)
			}
			return nil
		}
		if len(rows) == 1 {
			return choose(0)
		}
		m.menu(i18n.T("Choose repository"), names, choose)
	case "open resource", "edit resource", "launch resource", "unlink resource":
		docs := p.Docs()
		var names []string
		for _, r := range docs {
			names = append(names, r.Title+" · "+r.ID)
		}
		m.menu(i18n.T("Resources"), names, func(i int) tea.Cmd {
			if phrase == "unlink resource" {
				m.unlink(p, 2, docs[i].ID)
			} else {
				m.object(p, 2, docs[i].ID, phrase == "edit resource")
			}
			return nil
		})
	case "run task", "open task", "edit task", "change status", "task reminder", "task runs", "task decisions":
		choose := func(t Task) {
			switch phrase {
			case "run task":
				m.handoff(p, &t)
			case "change status":
				m.statusDialog(p, t)
			case "edit task":
				m.editTask(p, &t)
			case "task reminder":
				m.reminderMenu(p, t)
			default:
				m.taskDetail(p, t)
			}
		}
		if id := args["task"]; id != "" {
			if t := p.Task(id); t != nil {
				choose(*t)
			} else {
				return m.notify(i18n.T("Task not found"))
			}
		} else {
			var names []string
			for _, t := range p.Tasks {
				names = append(names, t.Title+" · "+t.ID)
			}
			m.menu(i18n.T("Tasks"), names, func(i int) tea.Cmd { choose(p.Tasks[i]); return nil })
		}
	case "link repositories", "link resources":
		m.editTask(p, nil)
	case "open starters":
		m.savedStarters(p)
	case "create relationship", "choose source", "choose type":
		m.newLink(p)
	case "filter relationships":
		m.filterLinks()
	case "create command", "edit markdown", "insert placeholder", "move command row", "remove command row", "choose directory":
		m.editCommand(p, command.Entry{})
	case "shortcut help":
		m.loadCommands(p)
		m.shortcutHelp(p, m.shortcuts)
	case "revoke trust":
		m.app.Commands.Revoke()
		return m.notify(i18n.T("Trust revoked"))
	case "command history", "compare adoption", "resume command", "reconcile task":
		m.commandHistory(p)
	case "set shortcut", "record shortcut", "edit command", "disable command", "delete command", "open command file":
		rows := m.app.Commands.List(p)
		var names []string
		for _, e := range rows {
			names = append(names, entryText(e))
		}
		m.menu(i18n.T("Commands"), names, func(i int) tea.Cmd {
			e := rows[i]
			if phrase == "set shortcut" || phrase == "record shortcut" {
				m.editShortcut(p, e)
				return nil
			}
			if e.Path == "" || e.Hash == "" && phrase == "delete command" {
				return m.bad(errors.New("Read-only command"))
			}
			if phrase == "delete command" {
				m.confirmDeleteCommand(e)
			} else if phrase == "edit command" {
				m.editCommand(p, e)
			} else {
				m.loadCommands(p)
				m.modal = nil
				m.goPage(p, "6", i)
			}
			return nil
		})
	default:
		switch a.Page {
		case "Review", "Selection":
			m.reviewProjects(0, nil)
		case "Workspace":
			m.workspaceTasks("")
		case "Batches":
			m.batches("")
		case "4 Agent":
			m.pickAgentTask(p)
		case "5 Relationships", "Relationship":
			m.goPage(p, "5", 0)
			m.incoming = phrase == "open consumers" || phrase == "open consumer"
		case "Preview", "6 Commands":
			m.palette(p, nil)
		case "Decision", "Agent run":
			m.goPage(p, "7", 0)
		case "Resume":
			return m.resumeProject(p)
		case "Starter", "Starter / Transfer":
			m.newStarter()
		case "Starters", "Transfer":
			m.savedStarters(p)
		default:
			return m.notify(i18n.T("Unknown action"))
		}
	}
	return nil
}
