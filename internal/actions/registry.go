// Package actions describes built-in operations. The TUI owns context resolution
// and confirmation; no argument in this registry represents user consent.
package actions

import (
	"fmt"
	"slices"
	"strings"
)

type Action struct {
	ID, Phrase, Label, Help, Keys, Page, Context, Effect, Preview string
	Aliases                                                       []string
	Args                                                          []Arg
	Saved                                                         bool
}

type Arg struct {
	Name, Kind, Default string
	Required            bool
	Values              []string
}

var All = inventory()

func inventory() []Action {
	var all []Action
	// Order is also the completion preference.
	add := func(page, context, keys, phrase, effect, help string) {
		a := Action{ID: strings.ReplaceAll(phrase, " ", "."), Phrase: phrase, Label: strings.ToUpper(phrase[:1]) + phrase[1:],
			Page: page, Context: context, Keys: keys, Effect: effect, Help: help, Preview: "view"}
		if effect != "view" {
			a.Preview = "owner workflow"
		}
		if strings.HasPrefix(context, "project") {
			a.Args = append(a.Args, Arg{Name: "project", Kind: "id"})
		}
		switch phrase {
		case "create task", "create workspace-task":
			a.Args = append(a.Args, Arg{Name: "title", Kind: "text"}, Arg{Name: "priority", Kind: "enum", Default: "normal", Values: []string{"low", "normal", "high"}},
				Arg{Name: "status", Kind: "enum", Default: "todo", Values: []string{"idea", "todo", "doing", "review", "done", "archived"}}, Arg{Name: "body", Kind: "text"})
			a.Preview = "draft"
		case "search projects":
			a.Args = append(a.Args, Arg{Name: "query", Kind: "text"})
		case "record release":
			a.Args = append(a.Args, Arg{Name: "repo", Kind: "id"}, Arg{Name: "stream", Kind: "id"})
		case "run task", "open task", "edit task", "change status":
			a.Args = append(a.Args, Arg{Name: "task", Kind: "id"})
		case "run command":
			a.Args = append(a.Args, Arg{Name: "command", Kind: "key"})
		case "open repository", "edit repository", "diagnose repository":
			a.Args = append(a.Args, Arg{Name: "repo", Kind: "id"})
		case "open project":
			a.Aliases = []string{"open overview"}
		case "open help":
			a.Aliases = []string{"show help"}
		}
		switch phrase {
		case "create task", "create workspace-task", "open project", "open tasks", "open board", "open history", "search projects", "resume project":
			a.Saved = true
		}
		all = append(all, a)
	}
	add("Catalog", "none", "N", "create project", "write", "Start a blank project draft")
	add("3 Tasks / 1 Overview", "project", "N", "create task", "write", "Draft one task in this project")
	add("Catalog", "none", "B", "create workspace command", "write", "Draft a workspace command")
	add("Workspace", "none", "Shift+W → N", "create workspace-task", "write", "Draft an independent workspace task")
	add("1 Overview", "project", "N", "create resource", "write", "Add a document, directory or URL")
	add("1 Overview", "project", "N", "create repository", "write", "Configure a repository and release tracking")
	add("1 Overview", "project", "N", "create env", "write", "Add a private endpoint")
	add("Global", "none", "0", "open catalog", "view", "Return to the project catalog")
	add("Global", "project", "1 / Enter", "open project", "view", "Show the project overview")
	add("Global", "project", "2", "open releases", "view", "Inspect release streams")
	add("Global", "project", "3", "open tasks", "view", "Show project tasks")
	add("Global", "project", "4", "open agent", "view", "Choose a task or task-free session")
	add("Global", "project", "5", "open relationships", "view", "Inspect project relationships")
	add("Global", "project", "6", "open commands", "view", "Browse saved and built-in commands")
	add("Global", "project", "7", "open history", "view", "Browse project events")
	add("Global", "project", "Ctrl+P / :", "run command", "execute", "Select a command and review its preview")
	add("Global", "none", "S", "open settings", "view", "Review machine and display settings")
	add("Global", "none", "T", "cycle theme", "view", "Switch the current color theme")
	add("Global", "none", "Ctrl+R / R", "refresh catalog", "refresh", "Rescan projects and reload commands")
	add("Global", "none", "?", "open help", "view", "Show keyboard help")
	add("Global", "none", "!", "open attention", "view", "Inspect items that need attention")
	add("Global", "none", "Esc", "go back", "view", "Return or clear catalog filters")
	add("Global", "running operation", "Esc / Ctrl+C", "cancel run", "execute", "Request cancellation of the current operation")
	add("Global", "text selection", "Ctrl+Y", "copy selection", "clipboard", "Copy selected text")
	add("Global", "none", "Ctrl+N", "toggle native selection", "view", "Switch terminal selection mode")
	add("Catalog", "none", "Ctrl+E", "open actions", "view", "Type a built-in action")
	add("Actions", "draft", "?", "browse actions", "view", "Search actions and insert a phrase")
	add("Catalog", "none", "Q / Ctrl+C", "quit", "exit", "Leave ProjectHub")
	add("Catalog", "none", "X", "open catalog actions", "view", "Show portfolio tools")
	add("Catalog", "project", "E", "edit project", "write", "Edit metadata or archive the project")
	add("Catalog", "none", "J", "create starter", "write", "Start a project from other projects")
	add("Catalog", "project", "U", "resume project", "view", "Review where work stopped")
	add("Catalog", "none", "/", "search projects", "view", "Find projects by query")
	add("Catalog", "none", "F", "filter projects", "view", "Set stack and text filters")
	add("Filters", "filter draft", "Ctrl+V", "choose version", "view", "Choose a dependency version filter")
	add("Catalog", "project", "W", "explain match", "view", "Inspect why the project matched")
	add("Matches", "project match", "O", "open match", "external", "Open the matching source")
	add("Catalog", "none", "X → Enter", "discover projects", "write", "Review discovered projects before import")
	add("Catalog", "none", "X → Enter", "import tasks", "write", "Review a Backlog.md import")
	add("Catalog", "none", "X → Enter", "document permissions", "write", "Review document indexing permissions")
	add("Catalog", "none", "X → Enter", "rebuild index", "refresh", "Rebuild the search index")
	add("Catalog", "none", "X → Enter", "set resume threshold", "write", "Configure the inactivity threshold")
	add("Catalog", "none", "V", "select projects", "view", "Enter project selection mode")
	add("Selection", "selection", "Space", "toggle project", "view", "Check or uncheck one project")
	add("Selection", "selection", "P", "select page", "view", "Add the visible page to the selection")
	add("Selection", "selection", "A", "select matching", "view", "Add all matching projects")
	add("Selection", "selection", "C", "clear selection", "view", "Clear checked projects")
	add("Selection", "selection", "Esc", "discard selection", "view", "Leave selection mode and discard checks")
	add("Selection", "checked projects", "Enter", "review selection", "view", "Review targets including hidden projects")
	add("Review", "checked projects", "Space", "review hidden", "view", "Review a hidden target before acknowledging it")
	add("Review", "checked projects", "+ / -", "reorder selection", "view", "Adjust target order")
	add("Review", "checked projects", "D", "remove target", "view", "Drop a target from review")
	add("Review", "checked projects", "Ctrl+S", "create batch", "write", "Freeze reviewed targets and choose a batch operation")
	add("Catalog", "none", "X → Enter", "open batches", "view", "Browse existing batches")
	add("Batches", "batch", "N", "resume batch", "execute", "Review the next item or reconcile its outcome")
	add("Batches", "batch", "S", "skip batch item", "write", "Supply a reason to skip the next item")
	add("Batches", "batch", "C", "cancel batch", "write", "Review cancellation of remaining items")
	add("Batches", "batch", "Esc", "pause batch", "view", "Leave the current batch review")
	add("Batches", "batch item", "T", "open batch task", "view", "Inspect the child task")
	add("Batches", "batch item", "R", "open batch run", "view", "Inspect the recorded run")
	add("Catalog / 1 Overview", "none", "I", "open inbox", "view", "Browse captured ideas")
	add("Inbox", "none", "N", "capture idea", "write", "Draft an inbox idea")
	add("Inbox", "none", "/", "search inbox", "view", "Filter captured ideas")
	add("Inbox", "idea", "Enter", "open idea", "view", "Inspect, edit, archive or convert an idea")
	add("Catalog", "none", "Shift+W", "open workspace tasks", "view", "Browse shared tasks")
	add("Workspace", "workspace task", "Enter", "open workspace-task", "view", "Inspect a workspace task and its actions")
	add("Workspace", "workspace task", "E", "edit workspace-task", "write", "Edit a workspace task draft")
	add("Workspace", "workspace draft", "Ctrl+G", "link projects", "write", "Pick linked projects")
	add("Workspace", "workspace task", "S", "change workspace status", "write", "Choose a workspace task status")
	add("Workspace", "workspace task", "R", "restore workspace-task", "write", "Restore or reopen a workspace task")
	add("Workspace", "workspace task", "D", "complete workspace-task", "write", "Mark a workspace task done")
	add("Workspace", "workspace task", "M", "workspace reminder", "write", "Review workspace reminders")
	add("Workspace", "workspace task", "A", "archive workspace-task", "write", "Review task archival")
	add("Workspace", "workspace task", "H", "workspace history", "view", "Inspect workspace task events")
	add("Workspace", "workspace task", "C", "open child tasks", "view", "Browse generated project tasks")
	add("1 Overview", "project reason", "Enter / E", "open reason", "view", "Follow the project attention banner")
	add("1 Overview", "project", "Enter", "list repositories", "view", "Show all repositories")
	add("1 Overview", "project", "Enter", "list resources", "view", "Show all resources")
	add("1 Overview", "project repository", "Enter", "open repository", "view", "Inspect repository details")
	add("Repository", "project repository", "E", "edit repository", "write", "Edit repository settings")
	add("Repository", "project repository", "O", "open folder", "external", "Open the repository directory")
	add("Repository", "project repository", "D", "unlink repository", "write", "Review repository removal")
	add("Repository", "project repository", "L", "open git history", "view", "Browse commits on the branch")
	add("Git", "project commit", "C", "copy sha", "clipboard", "Copy a selected commit hash")
	add("1 Overview", "project resource", "Enter", "open resource", "view", "Inspect resource metadata")
	add("Resource", "project resource", "E", "edit resource", "write", "Edit resource metadata")
	add("Resource", "project resource", "O", "launch resource", "external", "Open the resource in its application")
	add("Resource", "project resource", "D", "unlink resource", "write", "Review resource removal")
	add("1 Overview", "project", "Enter", "open env", "view", "Browse private endpoints")
	add("Env", "project endpoint", "E", "edit env", "write", "Edit endpoint details")
	add("Env", "project endpoint", "Enter", "check ssh", "network", "Review identity and host key before checking SSH")
	add("2 Releases", "project", "U", "release status", "view", "Show current stream status")
	add("2 Releases", "project", "P", "open plans", "view", "Inspect campaign plans")
	add("2 Releases", "project", "J", "open jobs", "view", "Inspect delivery jobs")
	add("2 Releases", "project", "E", "filter releases", "view", "Choose a target environment")
	add("2 Releases", "project", "N", "create plan", "write", "Draft a delivery plan")
	add("2 Releases", "project stream", "R", "record release", "write", "Record a manual release fact")
	add("2 Releases / Repository", "project repository", "D / Ctrl+D", "diagnose repository", "view", "Check the configured path and working tree")
	add("Release form / Diagnosis", "project repository", "Ctrl+R / R", "recheck repository", "refresh", "Refresh repository state and available streams")
	add("Diagnosis", "project repository", "C", "copy diagnostic", "clipboard", "Copy the redacted repository diagnostic")
	add("Diagnosis / Settings", "none", "M / Enter", "edit roots", "write", "Review machine root mappings")
	add("Release form", "project stream", "Ctrl+G", "fill branch tip", "view", "Populate the released SHA from the branch tip")
	add("2 Releases", "project", "H", "release history", "view", "Browse recorded releases")
	add("Release history", "project release", "V", "void release", "write", "Give a reason to void a record")
	add("2 Releases", "project plan or job", "Enter", "delivery details", "view", "Inspect the plan item or job")
	add("2 Releases", "project plan or job", "A", "delivery actions", "write", "Review plan actions, job cancellation or cleanup")
	add("2 Releases", "project run", "C", "delivery command", "view", "Inspect the linked command run")
	add("3 Tasks", "project", "K", "open board", "view", "Show tasks grouped by status")
	add("Board", "project", "K", "open list", "view", "Return to the task list")
	add("3 Tasks", "project", "F", "filter tasks", "view", "Filter task rows or board columns")
	add("3 Tasks", "project task", "Enter", "open task", "view", "Inspect task details")
	add("3 Tasks", "project task", "E", "edit task", "write", "Edit a task draft")
	add("3 Tasks", "project task", "M", "change status", "write", "Choose a new task status")
	add("Board", "project task", "Shift+Left / Shift+Right", "move task", "write", "Move the task to an adjacent status")
	add("Task form", "project draft", "Ctrl+G", "link repositories", "write", "Choose task repositories")
	add("Task form", "project draft", "Ctrl+D", "link resources", "write", "Choose task resources")
	add("Task", "project task", "R", "task reminder", "write", "Manage task reminders")
	add("Task", "project task", "H", "task runs", "view", "Browse task agent runs")
	add("Task", "project task", "D", "task decisions", "view", "Browse task decisions")
	add("3 Tasks", "project task", "A", "run task", "execute", "Prepare a task handoff for review")
	add("4 Agent", "project", "4 → Enter", "open opencode", "execute", "Review a task-free OpenCode session")
	add("4 Agent", "project draft", "B", "setup delivery", "write", "Prepare a delivery job for this task")
	add("4 Agent", "project draft", "L", "launch agent", "execute", "Review launch settings before starting")
	add("4 Agent", "project draft", "G", "regenerate prompt", "view", "Rebuild the handoff text")
	add("4 Agent", "project draft", "E", "edit prompt", "view", "Edit handoff text")
	add("4 Agent", "project draft", "P", "preview prompt", "view", "Inspect handoff text")
	add("4 Agent", "project draft", "C", "copy prompt", "clipboard", "Copy handoff text")
	add("4 Agent", "project draft", "Enter / Space", "configure agent", "view", "Choose repository, mode, template, language or resources")
	add("5 Relationships", "project", "L", "open starters", "view", "Browse saved starters")
	add("5 Relationships", "project", "U / Tab", "open dependencies", "view", "Inspect outgoing relationships")
	add("5 Relationships", "project", "B / Tab", "open consumers", "view", "Inspect incoming relationships")
	add("5 Relationships", "project", "F", "filter relationships", "view", "Filter by source, type or state")
	add("5 Relationships", "project", "N", "create relationship", "write", "Draft a project link")
	add("5 Relationships", "project link", "O", "open source", "view", "Visit the source project")
	add("5 Relationships", "project incoming link", "O / A / Enter", "open consumer", "view", "Visit the owning relationship")
	add("5 Relationships", "project link", "E", "edit relationship", "write", "Edit a project link")
	add("5 Relationships", "project link", "D", "archive relationship", "write", "Review archival or restoration")
	add("5 Relationships", "project link", "A", "relationship actions", "write", "Review the available link operations")
	add("5 Relationships", "project link", "Enter", "open relationship", "view", "Inspect changes since review")
	add("5 Relationships", "project link", "V", "compare relationship", "view", "Compare reviewed and applied revisions")
	add("Relationship", "project link", "C", "relationship command", "view", "Inspect the linked command")
	add("Relationship", "project link", "T", "relationship task", "view", "Inspect the linked task")
	add("Link form", "project draft", "Ctrl+G", "choose source", "view", "Pick a source project")
	add("Link form", "project draft", "Ctrl+T", "choose type", "view", "Pick a custom relationship type")
	add("6 Commands", "project", "N", "create command", "write", "Draft a command definition")
	add("6 Commands", "project", "H", "command history", "view", "Inspect recent command runs")
	add("6 Commands", "project command", "Enter", "preview command", "view", "Inspect a command plan")
	add("6 Commands", "project command", "E", "edit command", "write", "Edit a command definition")
	add("6 Commands", "project command", "K", "set shortcut", "write", "Assign a palette shortcut")
	add("6 Commands / Palette", "project", "F1", "shortcut help", "view", "Review shortcut assignments and conflicts")
	add("Shortcut", "project command", "F2", "record shortcut", "view", "Capture two Ctrl letters for validation")
	add("6 Commands", "project command", "O", "open command file", "external", "Open the Markdown definition")
	add("6 Commands", "project command", "D", "disable command", "write", "Review enabling or disabling this definition")
	add("6 Commands", "project command", "Del", "delete command", "write", "Confirm deletion of a custom command file")
	add("Builder", "project draft", "Ctrl+E", "edit markdown", "view", "Edit the command source")
	add("Builder", "project draft", "Ctrl+Space / F2", "insert placeholder", "view", "Pick a placeholder for this field")
	add("Builder", "project draft", "Ctrl+Up / Ctrl+Down", "move command row", "view", "Reorder entries in the command draft")
	add("Builder", "project draft", "D", "remove command row", "view", "Remove an entry from the command draft")
	add("Builder", "project draft", "Ctrl+D", "choose directory", "view", "Choose a working directory for the command")
	add("Preview", "project command", "M", "commit message", "view", "Set the commit message")
	add("Preview", "project command", "E", "command inputs", "view", "Choose repositories and branches")
	add("Preview", "project command", "R", "command repository", "view", "Choose one repository")
	add("Preview", "project command", "F", "command files", "view", "Review explicit files")
	add("Preview", "project command", "L", "launch command", "execute", "Review the plan before execution")
	add("Command run", "project run", "A", "compare adoption", "view", "Compare copied inputs before confirming adoption")
	add("Command run", "project run", "R", "resume command", "execute", "Review an unfinished run")
	add("Command run", "project run", "R", "reconcile task", "view", "Check for an already published task")
	add("Preview", "project command", "M", "prompt mode", "view", "Choose interactive or noninteractive mode")
	add("Preview", "project command", "T", "terminal profile", "view", "Choose a separate terminal")
	add("Preview", "project command", "T → T", "test terminal", "execute", "Check the selected terminal profile")
	add("7 History", "project", "Left / Right", "filter history", "view", "Choose an event source")
	add("7 History", "project event", "Enter", "open event", "view", "Inspect the selected event")
	add("7 History", "project", "N", "create decision", "write", "Draft a decision in history or on a task")
	add("Decision", "project decision", "P", "previous decision", "view", "Follow the previous decision link")
	add("Decision", "project decision", "S", "supersede decision", "write", "Draft a replacement decision")
	add("Decision", "project decision", "T", "decision task", "view", "Show the associated task")
	add("Agent run", "project run", "T", "run details task", "view", "Inspect the task associated with this run")
	add("Agent run", "project run", "R", "review task", "write", "Move the completed run's task to review")
	add("Resume", "project campaign", "A", "campaign actions", "write", "Review available campaign actions")
	add("Discovery", "discovery candidate", "Ctrl+G", "group projects", "view", "Group or attach discovery candidates")
	add("Discovery", "discovery candidate", "Ctrl+D", "exclude candidate", "view", "Exclude a discovery candidate")
	add("Import", "import draft", "Ctrl+M", "add mapping", "view", "Add a Backlog.md import mapping")
	add("Starter", "starter draft", "U / D", "move source", "view", "Reorder starter sources")
	add("Starter", "starter draft", "X", "remove source", "view", "Remove a source from the draft")
	add("Starter", "starter draft", "P", "preview starter", "view", "Review the proposed starter")
	add("Starter", "starter draft", "S", "save starter", "write", "Confirm saving a starter")
	add("Starter / Transfer", "starter draft", "F", "file decisions", "view", "Review file choices before saving or running")
	add("Starters", "project starter", "T", "create starter task", "write", "Prepare a task from a starter")
	add("Starters", "project starter", "P", "preview starter prompt", "view", "Inspect the starter OpenCode prompt")
	add("Starters", "project starter", "F", "prepare transfer", "view", "Review a starter transfer plan")
	add("Transfer", "project starter", "L", "run transfer", "execute", "Review transfer before execution")
	return all
}

func Lookup(phraseOrID string) (Action, bool) {
	key := strings.ToLower(strings.TrimSpace(phraseOrID))
	for _, a := range All {
		if a.ID == key || a.Phrase == key || slices.Contains(a.Aliases, key) {
			return a, true
		}
	}
	return Action{}, false
}

// Validate checks supplied values without reading the catalog. Missing optional
// context and draft fields are resolved by the owning picker or form.
func Validate(a Action, args map[string]string, partial bool) error {
	for name, value := range args {
		i := slices.IndexFunc(a.Args, func(arg Arg) bool { return arg.Name == name })
		if i < 0 {
			return fmt.Errorf("unknown argument --%s", name)
		}
		arg := a.Args[i]
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("NUL in --%s", name)
		}
		if (arg.Required || arg.Kind == "id" || arg.Kind == "key") && strings.TrimSpace(value) == "" {
			return fmt.Errorf("empty --%s", name)
		}
		if len(arg.Values) > 0 && !slices.Contains(arg.Values, value) {
			return fmt.Errorf("--%s: expected %s", name, strings.Join(arg.Values, ", "))
		}
	}
	if !partial {
		for _, arg := range a.Args {
			if _, ok := args[arg.Name]; !ok && arg.Required && arg.Default == "" {
				return fmt.Errorf("missing --%s", arg.Name)
			}
		}
	}
	return nil
}
