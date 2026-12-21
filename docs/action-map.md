# Built-in action map

Use the phrase or stable ID to look up an operation. Keys show the normal
entry point within the named page. A route opens its owning workflow when a
selection, draft or confirmation is needed. A project argument selects one
target; checked projects belong to the selection review. Only rows marked **yes**
are available as saved internal actions.

`TestRegistry` checks metadata and lookup. `TestValidate` checks argument validation.
`TestActionMap` checks every row and the keyboard inventory below. These are
inventory checks; executing the TUI workflows requires separate integration tests.

| Binding | Page | ID | Phrase | Arguments | Required context | Route / result | Effect | Saved | Test |
|---|---|---|---|---|---|---|---|---|---|
| N | Catalog | `create.project` | `create project` |  | none | Start a blank project draft | write | — | TestRegistry |
| N | 3 Tasks / 1 Overview | `create.task` | `create task` | --project id; --title text; --priority low/normal/high (default normal); --status idea/todo/doing/review/done/archived (default todo); --body text | project | Draft one task in this project | write | yes | TestRegistry |
| B | Catalog | `create.workspace.command` | `create workspace command` |  | none | Draft a workspace command | write | — | TestRegistry |
| Shift+W → N | Workspace | `create.workspace-task` | `create workspace-task` | --title text; --priority low/normal/high (default normal); --status idea/todo/doing/review/done/archived (default todo); --body text | none | Draft an independent workspace task | write | yes | TestRegistry |
| N | 1 Overview | `create.resource` | `create resource` | --project id | project | Add a document, directory or URL | write | — | TestRegistry |
| N | 1 Overview | `create.repository` | `create repository` | --project id | project | Configure a repository and release tracking | write | — | TestRegistry |
| N | 1 Overview | `create.env` | `create env` | --project id | project | Add a private endpoint | write | — | TestRegistry |
| 0 | Global | `open.catalog` | `open catalog` |  | none | Return to the project catalog | view | — | TestRegistry |
| 1 / Enter | Global | `open.project` | `open project` | --project id | project | Show the project overview | view | yes | TestRegistry |
| 2 | Global | `open.releases` | `open releases` | --project id | project | Inspect release streams | view | — | TestRegistry |
| 3 | Global | `open.tasks` | `open tasks` | --project id | project | Show project tasks | view | yes | TestRegistry |
| 4 | Global | `open.agent` | `open agent` | --project id | project | Choose a task or task-free session | view | — | TestRegistry |
| 5 | Global | `open.relationships` | `open relationships` | --project id | project | Inspect project relationships | view | — | TestRegistry |
| 6 | Global | `open.commands` | `open commands` | --project id | project | Browse saved and built-in commands | view | — | TestRegistry |
| 7 | Global | `open.history` | `open history` | --project id | project | Browse project events | view | yes | TestRegistry |
| Ctrl+P / : | Global | `run.command` | `run command` | --project id; --command key | project | Select a command and review its preview | execute | — | TestRegistry |
| S | Global | `open.settings` | `open settings` |  | none | Review machine and display settings | view | — | TestRegistry |
| T | Global | `cycle.theme` | `cycle theme` |  | none | Switch the current color theme | view | — | TestRegistry |
| Ctrl+R / R | Global | `refresh.catalog` | `refresh catalog` |  | none | Rescan projects and reload commands | refresh | — | TestRegistry |
| ? | Global | `open.help` | `open help` |  | none | Show keyboard help | view | — | TestRegistry |
| ! | Global | `open.attention` | `open attention` |  | none | Inspect items that need attention | view | — | TestRegistry |
| Esc | Global | `go.back` | `go back` |  | none | Return or clear catalog filters | view | — | TestRegistry |
| Esc / Ctrl+C | Global | `cancel.run` | `cancel run` |  | running operation | Request cancellation of the current operation | execute | — | TestRegistry |
| Ctrl+Y | Global | `copy.selection` | `copy selection` |  | text selection | Copy selected text | clipboard | — | TestRegistry |
| Ctrl+N | Global | `toggle.native.selection` | `toggle native selection` |  | none | Switch terminal selection mode | view | — | TestRegistry |
| Ctrl+E | Catalog | `open.actions` | `open actions` |  | none | Type a built-in action | view | — | TestRegistry |
| ? | Actions | `browse.actions` | `browse actions` |  | draft | Search actions and insert a phrase | view | — | TestRegistry |
| Q / Ctrl+C | Catalog | `quit` | `quit` |  | none | Leave ProjectHub | exit | — | TestRegistry |
| X | Catalog | `open.catalog.actions` | `open catalog actions` |  | none | Show portfolio tools | view | — | TestRegistry |
| E | Catalog | `edit.project` | `edit project` | --project id | project | Edit metadata or archive the project | write | — | TestRegistry |
| J | Catalog | `create.starter` | `create starter` |  | none | Start a project from other projects | write | — | TestRegistry |
| U | Catalog | `resume.project` | `resume project` | --project id | project | Review where work stopped | view | yes | TestRegistry |
| / | Catalog | `search.projects` | `search projects` | --query text | none | Find projects by query | view | yes | TestRegistry |
| F | Catalog | `filter.projects` | `filter projects` |  | none | Set stack and text filters | view | — | TestRegistry |
| Ctrl+V | Filters | `choose.version` | `choose version` |  | filter draft | Choose a dependency version filter | view | — | TestRegistry |
| W | Catalog | `explain.match` | `explain match` | --project id | project | Inspect why the project matched | view | — | TestRegistry |
| O | Matches | `open.match` | `open match` | --project id | project match | Open the matching source | external | — | TestRegistry |
| X → Enter | Catalog | `discover.projects` | `discover projects` |  | none | Review discovered projects before import | write | — | TestRegistry |
| X → Enter | Catalog | `import.tasks` | `import tasks` |  | none | Review a Backlog.md import | write | — | TestRegistry |
| X → Enter | Catalog | `document.permissions` | `document permissions` |  | none | Review document indexing permissions | write | — | TestRegistry |
| X → Enter | Catalog | `rebuild.index` | `rebuild index` |  | none | Rebuild the search index | refresh | — | TestRegistry |
| X → Enter | Catalog | `set.resume.threshold` | `set resume threshold` |  | none | Configure the inactivity threshold | write | — | TestRegistry |
| V | Catalog | `select.projects` | `select projects` |  | none | Enter project selection mode | view | — | TestRegistry |
| Space | Selection | `toggle.project` | `toggle project` |  | selection | Check or uncheck one project | view | — | TestRegistry |
| P | Selection | `select.page` | `select page` |  | selection | Add the visible page to the selection | view | — | TestRegistry |
| A | Selection | `select.matching` | `select matching` |  | selection | Add all matching projects | view | — | TestRegistry |
| C | Selection | `clear.selection` | `clear selection` |  | selection | Clear checked projects | view | — | TestRegistry |
| Esc | Selection | `discard.selection` | `discard selection` |  | selection | Leave selection mode and discard checks | view | — | TestRegistry |
| Enter | Selection | `review.selection` | `review selection` |  | checked projects | Review targets including hidden projects | view | — | TestRegistry |
| Space | Review | `review.hidden` | `review hidden` |  | checked projects | Review a hidden target before acknowledging it | view | — | TestRegistry |
| + / - | Review | `reorder.selection` | `reorder selection` |  | checked projects | Adjust target order | view | — | TestRegistry |
| D | Review | `remove.target` | `remove target` |  | checked projects | Drop a target from review | view | — | TestRegistry |
| Ctrl+S | Review | `create.batch` | `create batch` |  | checked projects | Freeze reviewed targets and choose a batch operation | write | — | TestRegistry |
| X → Enter | Catalog | `open.batches` | `open batches` |  | none | Browse existing batches | view | — | TestRegistry |
| N | Batches | `resume.batch` | `resume batch` |  | batch | Review the next item or reconcile its outcome | execute | — | TestRegistry |
| S | Batches | `skip.batch.item` | `skip batch item` |  | batch | Supply a reason to skip the next item | write | — | TestRegistry |
| C | Batches | `cancel.batch` | `cancel batch` |  | batch | Review cancellation of remaining items | write | — | TestRegistry |
| Esc | Batches | `pause.batch` | `pause batch` |  | batch | Leave the current batch review | view | — | TestRegistry |
| T | Batches | `open.batch.task` | `open batch task` |  | batch item | Inspect the child task | view | — | TestRegistry |
| R | Batches | `open.batch.run` | `open batch run` |  | batch item | Inspect the recorded run | view | — | TestRegistry |
| I | Catalog / 1 Overview | `open.inbox` | `open inbox` |  | none | Browse captured ideas | view | — | TestRegistry |
| N | Inbox | `capture.idea` | `capture idea` |  | none | Draft an inbox idea | write | — | TestRegistry |
| / | Inbox | `search.inbox` | `search inbox` |  | none | Filter captured ideas | view | — | TestRegistry |
| Enter | Inbox | `open.idea` | `open idea` |  | idea | Inspect, edit, archive or convert an idea | view | — | TestRegistry |
| Shift+W | Catalog | `open.workspace.tasks` | `open workspace tasks` |  | none | Browse shared tasks | view | — | TestRegistry |
| Enter | Workspace | `open.workspace-task` | `open workspace-task` |  | workspace task | Inspect a workspace task and its actions | view | — | TestRegistry |
| E | Workspace | `edit.workspace-task` | `edit workspace-task` |  | workspace task | Edit a workspace task draft | write | — | TestRegistry |
| Ctrl+G | Workspace | `link.projects` | `link projects` |  | workspace draft | Pick linked projects | write | — | TestRegistry |
| S | Workspace | `change.workspace.status` | `change workspace status` |  | workspace task | Choose a workspace task status | write | — | TestRegistry |
| R | Workspace | `restore.workspace-task` | `restore workspace-task` |  | workspace task | Restore or reopen a workspace task | write | — | TestRegistry |
| D | Workspace | `complete.workspace-task` | `complete workspace-task` |  | workspace task | Mark a workspace task done | write | — | TestRegistry |
| M | Workspace | `workspace.reminder` | `workspace reminder` |  | workspace task | Review workspace reminders | write | — | TestRegistry |
| A | Workspace | `archive.workspace-task` | `archive workspace-task` |  | workspace task | Review task archival | write | — | TestRegistry |
| H | Workspace | `workspace.history` | `workspace history` |  | workspace task | Inspect workspace task events | view | — | TestRegistry |
| C | Workspace | `open.child.tasks` | `open child tasks` |  | workspace task | Browse generated project tasks | view | — | TestRegistry |
| Enter / E | 1 Overview | `open.reason` | `open reason` | --project id | project reason | Follow the project attention banner | view | — | TestRegistry |
| Enter | 1 Overview | `list.repositories` | `list repositories` | --project id | project | Show all repositories | view | — | TestRegistry |
| Enter | 1 Overview | `list.resources` | `list resources` | --project id | project | Show all resources | view | — | TestRegistry |
| Enter | 1 Overview | `open.repository` | `open repository` | --project id; --repo id | project repository | Inspect repository details | view | — | TestRegistry |
| E | Repository | `edit.repository` | `edit repository` | --project id; --repo id | project repository | Edit repository settings | write | — | TestRegistry |
| O | Repository | `open.folder` | `open folder` | --project id | project repository | Open the repository directory | external | — | TestRegistry |
| D | Repository | `unlink.repository` | `unlink repository` | --project id | project repository | Review repository removal | write | — | TestRegistry |
| L | Repository | `open.git.history` | `open git history` | --project id | project repository | Browse commits on the branch | view | — | TestRegistry |
| C | Git | `copy.sha` | `copy sha` | --project id | project commit | Copy a selected commit hash | clipboard | — | TestRegistry |
| Enter | 1 Overview | `open.resource` | `open resource` | --project id | project resource | Inspect resource metadata | view | — | TestRegistry |
| E | Resource | `edit.resource` | `edit resource` | --project id | project resource | Edit resource metadata | write | — | TestRegistry |
| O | Resource | `launch.resource` | `launch resource` | --project id | project resource | Open the resource in its application | external | — | TestRegistry |
| D | Resource | `unlink.resource` | `unlink resource` | --project id | project resource | Review resource removal | write | — | TestRegistry |
| Enter | 1 Overview | `open.env` | `open env` | --project id | project | Browse private endpoints | view | — | TestRegistry |
| E | Env | `edit.env` | `edit env` | --project id | project endpoint | Edit endpoint details | write | — | TestRegistry |
| Enter | Env | `check.ssh` | `check ssh` | --project id | project endpoint | Review identity and host key before checking SSH | network | — | TestRegistry |
| U | 2 Releases | `release.status` | `release status` | --project id | project | Show current stream status | view | — | TestRegistry |
| P | 2 Releases | `open.plans` | `open plans` | --project id | project | Inspect campaign plans | view | — | TestRegistry |
| J | 2 Releases | `open.jobs` | `open jobs` | --project id | project | Inspect delivery jobs | view | — | TestRegistry |
| E | 2 Releases | `filter.releases` | `filter releases` | --project id | project | Choose a target environment | view | — | TestRegistry |
| N | 2 Releases | `create.plan` | `create plan` | --project id | project | Draft a delivery plan | write | — | TestRegistry |
| R | 2 Releases | `record.release` | `record release` | --project id; --repo id; --stream id | project stream | Record a manual release fact | write | — | TestRegistry |
| D / Ctrl+D | 2 Releases / Repository | `diagnose.repository` | `diagnose repository` | --project id; --repo id | project repository | Check the configured path and working tree | view | — | TestRegistry |
| Ctrl+R / R | Release form / Diagnosis | `recheck.repository` | `recheck repository` | --project id | project repository | Refresh repository state and available streams | refresh | — | TestRegistry |
| C | Diagnosis | `copy.diagnostic` | `copy diagnostic` | --project id | project repository | Copy the redacted repository diagnostic | clipboard | — | TestRegistry |
| M / Enter | Diagnosis / Settings | `edit.roots` | `edit roots` |  | none | Review machine root mappings | write | — | TestRegistry |
| Ctrl+G | Release form | `fill.branch.tip` | `fill branch tip` | --project id | project stream | Populate the released SHA from the branch tip | view | — | TestRegistry |
| H | 2 Releases | `release.history` | `release history` | --project id | project | Browse recorded releases | view | — | TestRegistry |
| V | Release history | `void.release` | `void release` | --project id | project release | Give a reason to void a record | write | — | TestRegistry |
| Enter | 2 Releases | `delivery.details` | `delivery details` | --project id | project plan or job | Inspect the plan item or job | view | — | TestRegistry |
| A | 2 Releases | `delivery.actions` | `delivery actions` | --project id | project plan or job | Review plan actions, job cancellation or cleanup | write | — | TestRegistry |
| C | 2 Releases | `delivery.command` | `delivery command` | --project id | project run | Inspect the linked command run | view | — | TestRegistry |
| K | 3 Tasks | `open.board` | `open board` | --project id | project | Show tasks grouped by status | view | yes | TestRegistry |
| K | Board | `open.list` | `open list` | --project id | project | Return to the task list | view | — | TestRegistry |
| F | 3 Tasks | `filter.tasks` | `filter tasks` | --project id | project | Filter task rows or board columns | view | — | TestRegistry |
| Enter | 3 Tasks | `open.task` | `open task` | --project id; --task id | project task | Inspect task details | view | — | TestRegistry |
| E | 3 Tasks | `edit.task` | `edit task` | --project id; --task id | project task | Edit a task draft | write | — | TestRegistry |
| M | 3 Tasks | `change.status` | `change status` | --project id; --task id | project task | Choose a new task status | write | — | TestRegistry |
| Shift+Left / Shift+Right | Board | `move.task` | `move task` | --project id | project task | Move the task to an adjacent status | write | — | TestRegistry |
| Ctrl+G | Task form | `link.repositories` | `link repositories` | --project id | project draft | Choose task repositories | write | — | TestRegistry |
| Ctrl+D | Task form | `link.resources` | `link resources` | --project id | project draft | Choose task resources | write | — | TestRegistry |
| R | Task | `task.reminder` | `task reminder` | --project id | project task | Manage task reminders | write | — | TestRegistry |
| H | Task | `task.runs` | `task runs` | --project id | project task | Browse task agent runs | view | — | TestRegistry |
| D | Task | `task.decisions` | `task decisions` | --project id | project task | Browse task decisions | view | — | TestRegistry |
| A | 3 Tasks | `run.task` | `run task` | --project id; --task id | project task | Prepare a task handoff for review | execute | — | TestRegistry |
| 4 → Enter | 4 Agent | `open.opencode` | `open opencode` | --project id | project | Review a task-free OpenCode session | execute | — | TestRegistry |
| B | 4 Agent | `setup.delivery` | `setup delivery` | --project id | project draft | Prepare a delivery job for this task | write | — | TestRegistry |
| L | 4 Agent | `launch.agent` | `launch agent` | --project id | project draft | Review launch settings before starting | execute | — | TestRegistry |
| G | 4 Agent | `regenerate.prompt` | `regenerate prompt` | --project id | project draft | Rebuild the handoff text | view | — | TestRegistry |
| E | 4 Agent | `edit.prompt` | `edit prompt` | --project id | project draft | Edit handoff text | view | — | TestRegistry |
| P | 4 Agent | `preview.prompt` | `preview prompt` | --project id | project draft | Inspect handoff text | view | — | TestRegistry |
| C | 4 Agent | `copy.prompt` | `copy prompt` | --project id | project draft | Copy handoff text | clipboard | — | TestRegistry |
| Enter / Space | 4 Agent | `configure.agent` | `configure agent` | --project id | project draft | Choose repository, mode, template, language or resources | view | — | TestRegistry |
| L | 5 Relationships | `open.starters` | `open starters` | --project id | project | Browse saved starters | view | — | TestRegistry |
| U / Tab | 5 Relationships | `open.dependencies` | `open dependencies` | --project id | project | Inspect outgoing relationships | view | — | TestRegistry |
| B / Tab | 5 Relationships | `open.consumers` | `open consumers` | --project id | project | Inspect incoming relationships | view | — | TestRegistry |
| F | 5 Relationships | `filter.relationships` | `filter relationships` | --project id | project | Filter by source, type or state | view | — | TestRegistry |
| N | 5 Relationships | `create.relationship` | `create relationship` | --project id | project | Draft a project link | write | — | TestRegistry |
| O | 5 Relationships | `open.source` | `open source` | --project id | project link | Visit the source project | view | — | TestRegistry |
| O / A / Enter | 5 Relationships | `open.consumer` | `open consumer` | --project id | project incoming link | Visit the owning relationship | view | — | TestRegistry |
| E | 5 Relationships | `edit.relationship` | `edit relationship` | --project id | project link | Edit a project link | write | — | TestRegistry |
| D | 5 Relationships | `archive.relationship` | `archive relationship` | --project id | project link | Review archival or restoration | write | — | TestRegistry |
| A | 5 Relationships | `relationship.actions` | `relationship actions` | --project id | project link | Review the available link operations | write | — | TestRegistry |
| Enter | 5 Relationships | `open.relationship` | `open relationship` | --project id | project link | Inspect changes since review | view | — | TestRegistry |
| V | 5 Relationships | `compare.relationship` | `compare relationship` | --project id | project link | Compare reviewed and applied revisions | view | — | TestRegistry |
| C | Relationship | `relationship.command` | `relationship command` | --project id | project link | Inspect the linked command | view | — | TestRegistry |
| T | Relationship | `relationship.task` | `relationship task` | --project id | project link | Inspect the linked task | view | — | TestRegistry |
| Ctrl+G | Link form | `choose.source` | `choose source` | --project id | project draft | Pick a source project | view | — | TestRegistry |
| Ctrl+T | Link form | `choose.type` | `choose type` | --project id | project draft | Pick a custom relationship type | view | — | TestRegistry |
| N | 6 Commands | `create.command` | `create command` | --project id | project | Draft a command definition | write | — | TestRegistry |
| H | 6 Commands | `command.history` | `command history` | --project id | project | Inspect recent command runs | view | — | TestRegistry |
| Enter | 6 Commands | `preview.command` | `preview command` | --project id | project command | Inspect a command plan | view | — | TestRegistry |
| E | 6 Commands | `edit.command` | `edit command` | --project id | project command | Edit a command definition | write | — | TestRegistry |
| K | 6 Commands | `set.shortcut` | `set shortcut` | --project id | project command | Assign a palette shortcut | write | — | TestRegistry |
| F1 | 6 Commands / Palette | `shortcut.help` | `shortcut help` | --project id | project | Review shortcut assignments and conflicts | view | — | TestRegistry |
| F2 | Shortcut | `record.shortcut` | `record shortcut` | --project id | project command | Capture two Ctrl letters for validation | view | — | TestRegistry |
| O | 6 Commands | `open.command.file` | `open command file` | --project id | project command | Open the Markdown definition | external | — | TestRegistry |
| D | 6 Commands | `disable.command` | `disable command` | --project id | project command | Review enabling or disabling this definition | write | — | TestRegistry |
| Del | 6 Commands | `delete.command` | `delete command` | --project id | project command | Confirm deletion of a custom command file | write | — | TestRegistry |
| Ctrl+E | Builder | `edit.markdown` | `edit markdown` | --project id | project draft | Edit the command source | view | — | TestRegistry |
| Ctrl+Space / F2 | Builder | `insert.placeholder` | `insert placeholder` | --project id | project draft | Pick a placeholder for this field | view | — | TestRegistry |
| Ctrl+Up / Ctrl+Down | Builder | `move.command.row` | `move command row` | --project id | project draft | Reorder entries in the command draft | view | — | TestRegistry |
| D | Builder | `remove.command.row` | `remove command row` | --project id | project draft | Remove an entry from the command draft | view | — | TestRegistry |
| Ctrl+D | Builder | `choose.directory` | `choose directory` | --project id | project draft | Choose a working directory for the command | view | — | TestRegistry |
| M | Preview | `commit.message` | `commit message` | --project id | project command | Set the commit message | view | — | TestRegistry |
| E | Preview | `command.inputs` | `command inputs` | --project id | project command | Choose repositories and branches | view | — | TestRegistry |
| R | Preview | `command.repository` | `command repository` | --project id | project command | Choose one repository | view | — | TestRegistry |
| F | Preview | `command.files` | `command files` | --project id | project command | Review explicit files | view | — | TestRegistry |
| L | Preview | `launch.command` | `launch command` | --project id | project command | Review the plan before execution | execute | — | TestRegistry |
| A | Command run | `compare.adoption` | `compare adoption` | --project id | project run | Compare copied inputs before confirming adoption | view | — | TestRegistry |
| R | Command run | `resume.command` | `resume command` | --project id | project run | Review an unfinished run | execute | — | TestRegistry |
| R | Command run | `reconcile.task` | `reconcile task` | --project id | project run | Check for an already published task | view | — | TestRegistry |
| M | Preview | `prompt.mode` | `prompt mode` | --project id | project command | Choose interactive or noninteractive mode | view | — | TestRegistry |
| T | Preview | `terminal.profile` | `terminal profile` | --project id | project command | Choose a separate terminal | view | — | TestRegistry |
| T → T | Preview | `test.terminal` | `test terminal` | --project id | project command | Check the selected terminal profile | execute | — | TestRegistry |
| Left / Right | 7 History | `filter.history` | `filter history` | --project id | project | Choose an event source | view | — | TestRegistry |
| Enter | 7 History | `open.event` | `open event` | --project id | project event | Inspect the selected event | view | — | TestRegistry |
| N | 7 History | `create.decision` | `create decision` | --project id | project | Draft a decision in history or on a task | write | — | TestRegistry |
| P | Decision | `previous.decision` | `previous decision` | --project id | project decision | Follow the previous decision link | view | — | TestRegistry |
| S | Decision | `supersede.decision` | `supersede decision` | --project id | project decision | Draft a replacement decision | write | — | TestRegistry |
| T | Decision | `decision.task` | `decision task` | --project id | project decision | Show the associated task | view | — | TestRegistry |
| T | Agent run | `run.details.task` | `run details task` | --project id | project run | Inspect the task associated with this run | view | — | TestRegistry |
| R | Agent run | `review.task` | `review task` | --project id | project run | Move the completed run's task to review | write | — | TestRegistry |
| A | Resume | `campaign.actions` | `campaign actions` | --project id | project campaign | Review available campaign actions | write | — | TestRegistry |
| Ctrl+G | Discovery | `group.projects` | `group projects` |  | discovery candidate | Group or attach discovery candidates | view | — | TestRegistry |
| Ctrl+D | Discovery | `exclude.candidate` | `exclude candidate` |  | discovery candidate | Exclude a discovery candidate | view | — | TestRegistry |
| Ctrl+M | Import | `add.mapping` | `add mapping` |  | import draft | Add a Backlog.md import mapping | view | — | TestRegistry |
| U / D | Starter | `move.source` | `move source` |  | starter draft | Reorder starter sources | view | — | TestRegistry |
| X | Starter | `remove.source` | `remove source` |  | starter draft | Remove a source from the draft | view | — | TestRegistry |
| P | Starter | `preview.starter` | `preview starter` |  | starter draft | Review the proposed starter | view | — | TestRegistry |
| S | Starter | `save.starter` | `save starter` |  | starter draft | Confirm saving a starter | write | — | TestRegistry |
| F | Starter / Transfer | `file.decisions` | `file decisions` |  | starter draft | Review file choices before saving or running | view | — | TestRegistry |
| T | Starters | `create.starter.task` | `create starter task` | --project id | project starter | Prepare a task from a starter | write | — | TestRegistry |
| P | Starters | `preview.starter.prompt` | `preview starter prompt` | --project id | project starter | Inspect the starter OpenCode prompt | view | — | TestRegistry |
| F | Starters | `prepare.transfer` | `prepare transfer` | --project id | project starter | Review a starter transfer plan | view | — | TestRegistry |
| L | Transfer | `run.transfer` | `run transfer` | --project id | project starter | Review transfer before execution | execute | — | TestRegistry |

## Keyboard inventory

Arrows, Home/End, PgUp/PgDn, Tab/Shift+Tab and g then 1–5
move the cursor, scroll or focus controls. Text entry, paste, deletion,
completion and editor navigation stay with the active input. Enter/Space
choose an option, Ctrl+S submits the active draft for validation or review,
F3 opens the full dialog error, and Esc dismisses the active view.
These controls cannot supply consent through arguments.
The table lists context-specific operations on those keys separately.

The following source inventory tracks key comparisons, switch cases and
dialog registrations, including repeated uses and input mechanics. Review
each change against the table before regenerating with
`UPDATE_ACTION_MAP=1 go test ./internal/actions -run TestActionMap -count=1`.

```text
action_input.go:edit backspace ctrl+a ctrl+e ctrl+u delete end home left right
action_input.go:actionInputKey ? down enter esc right tab up up
action_input.go:referenceKey ctrl+down ctrl+up down enter esc pgdown pgup up
agent.go:agentKey b c down e enter g l p shift+tab space tab up
backlog.go:importForm ctrl+m enter
batches.go:bindTargets l
batches.go:batchDetail c n r s t
builder.go:commandBuilder ctrl+e ctrl+e enter left right space space
builder_editor.go:editorKey backspace ctrl+end ctrl+home ctrl+s ctrl+space delete down end enter esc f2 home left left pgdown pgup right right tab up
builder_rows.go:builderRows ctrl+down ctrl+up d
builder_rows.go:platformRows enter
builder_rows.go:cwdActions ctrl+d ctrl+d
builder_typed.go:insertAction ctrl+space f2
choices.go:pick backspace enter
choices.go:choiceKey ctrl+s enter left left right space space
commands.go:commandKey d delete e enter f1 h k n o r
commands.go:preview e f l m r
commands.go:showCommand a delete r r
commands.go:showConflict c
decisions.go:showDecision p s t
delivery.go:deliveryKey a c c e enter h j n p r u
details.go:object d e o r
details.go:repoDetail 2 ctrl+d d d e e l o o
details.go:taskDetail d h n r
dialog.go:dialogKey ctrl+s ctrl+s ctrl+v down down end enter enter enter enter enter enter esc f3 home left pgdown pgup right shift+tab shift+tab shift+tab shift+tab shift+tab shift+tab tab tab tab tab tab up up
discover.go:discoveryChoices ctrl+d ctrl+g
forms.go:editTask ctrl+d ctrl+g
forms.go:release ctrl+d ctrl+g ctrl+r
forms.go:releaseHistory v
git.go:gitDetail c
inbox.go:inbox / n
interactive_commands.go:interactivePreview e l m r t t
mouse.go:mouseKey ctrl+n ctrl+y esc
navigation.go:input ! 0 1 2 3 4 5 6 7 : ? ctrl+c ctrl+c ctrl+e ctrl+p ctrl+r down end esc esc esc g home i k left left left left pgdown pgup q right right right s shift+left shift+right shift+tab shift+tab shift+w t tab up v
portfolio.go:guided ctrl+v
portfolio.go:why o
project_keys.go:catalogKey / b ctrl+c e e enter f j n q r u w x
project_keys.go:projectKey a d e e e e e enter enter enter enter enter enter enter enter enter f h m n n n n r u
relationships.go:relationshipKey a a b b d e enter enter f l n o o tab tab u v v
relationships.go:linkDetail a c l t v
relationships.go:linkForm ctrl+g ctrl+t
release.go:diagnose c e m r
resume.go:resumeOpen a
runs.go:showRun r t
selection.go:selectionKey a c enter esc p p space space v
selection.go:reviewSelection + - ctrl+s d space space space
shortcut_palette.go:key backspace backspace ctrl+c enter esc f1
shortcuts.go:editShortcut ctrl+c esc f2
starter.go:compose d p x
starter.go:previewStarter f s
starter.go:savedStarters f p t
starter.go:transferPreview f l
workspace_tasks.go:workspaceTasks n
workspace_tasks.go:editWorkspaceTask ctrl+g
workspace_tasks.go:workspaceTaskDetail a c d e enter h m r r s
```
