# ProjectHub 0.8.0

ProjectHub is a local catalog of projects, resources, tasks and actual releases. The TUI and CLI share the same Markdown files. You can translate ProjectHub into other languages using [language packs](#settings-and-language-packs). A Russian language pack is included.

Use a terminal at least 80×24. Building requires the Go version in `go.mod`. Repository checks require Git on PATH. The application builds without CGO.

```sh
go build ./cmd/phub
./phub --help
./phub --home /absolute/path/to/workspace init
./phub --home /absolute/path/to/workspace
```

In Windows Terminal use `.\phub.exe` and Windows paths. Without `--home`, ProjectHub uses `PHUB_HOME`, then `~/.projecthub`. If you skip `init`, press Tab and Enter to confirm creation at startup. Press N to add the first project to the empty workspace. Keep it separate from linked working trees. You can safely repeat `init`.

## Keyboard commands and release checks

* From the catalog, press **Ctrl+E**, type **c**, press **Tab**, type **t**, press **Right**, then **Enter**. This opens a task draft for the highlighted project, even with other projects checked. **?** searches the [action map](docs/action-map.md); Enter in that browser inserts a phrase. Try `create task --title "Update dependencies" --priority high`.
* **6 → N** adds Process, Workflow, Prompt or Internal commands. [Two ready-to-use examples](docs/commands.md#interactive-commands) cover task creation and separate-terminal OpenCode. In the builder, **Ctrl+E** still edits Markdown.
* In a Prompt preview, **T** lists available terminals first and marks unavailable profiles. **Automatic** shows the detected terminal. Press **T** in the list to test a profile without running OpenCode.
* An animated text indicator in the header shows ongoing scans, indexing, commands and OpenCode sessions. It stops when the work finishes.
* The active row, tab, card or button uses the theme's accent color as its background. Arrows remain visible in monochrome mode and with `NO_COLOR`.
* Manual OpenCode launches in a repository resume the most recently updated session for that directory, including task handoffs and repository Prompt commands. With no matching session, OpenCode starts a new one. Earlier messages remain part of the resumed context.
* Select **push git** on page **6**, press **K**, enter `GP`, then **Ctrl+S**. **Ctrl+P → Ctrl+G → Ctrl+P** opens the normal preview. Press **L** to run the workflow, including the push. The pair is optional. **F1** in the palette shows assignments.
* If a release shows **Recorded · comparison unavailable**, inspect **2 → H**, then **2 → D**. [Check and repair the path](docs/release-troubleshooting.md) before considering any ledger change. There is no `lstat` program to install.

See the [verification report](docs/v0.8-verification.md) and [pending owner walkthrough](docs/review-after-v0.8.md).

## Everyday controls, workspace tasks and batches

* Press **g**, then **1–5**, to focus Repositories, Resources, Tasks, Recent events or Env in Overview. Each section uses one to seven rows based on its contents. On short screens the focused section gets priority while all five headings stay visible. Click a heading to focus or its action to add an item or open History. Plain digits still open tabs.
* Drag across visible text to copy. **Ctrl+Y** retries, **Esc** clears and **Ctrl+N** switches to native terminal selection and back. Settings also offers manual copy. **4** offers a task handoff or a task-free OpenCode session in a reviewed repository.
* **Shift+W** opens workspace tasks even before the first project exists. **V** selects projects; **Space** toggles a row, **P** selects the page and **A** all matches. Review with Enter, then Ctrl+S. Choose task distribution, sequential agent work or a workspace command. Reopen saved work with **X → Batches**. Every project requires an explicit continuation.
* **B** in the catalog creates a workspace command. **6 → N** opens the [command builder](docs/commands.md) in a project. **Ctrl+E** opens Markdown. **g 5 → N** adds a private endpoint. SSH checks require explicit confirmation and a verified host key.
* With multiple projects checked, **Ctrl+P** or **:** lists workspace commands. Choose a process or workflow, review repository bindings with **Ctrl+S**, then press **L** in the preview to run in selection order. The batch stops on failure or cancellation. Prompts and internal commands open a target list for individual previews.
* In discovery, open a repository and choose **Ctrl+G → Create a new project** or select an existing project. **Ctrl+S** marks the selection with ✓. **End → Enter** opens **Add projects** with only your selections. Confirm to save them.
* Discovered folders appear in **Repositories**, including folders marked **No Git**. To link a folder imported as a resource by an earlier version, select it under **g 2**, press **Enter → R**, then **Ctrl+S**. This keeps the original resource.
* You can also add a source folder directly under **Repositories**. ProjectHub marks folders outside Git worktrees as **No Git** without raising an alert. You can open OpenCode, run tasks with **L** and execute process commands there. Git workflows, releases and isolated background jobs require Git. A configured branch is preserved and checked again on refresh. If you left the branch blank, set it after initializing Git.

See [workspace tasks, batches and SSH](docs/workspace-batches.md), [v0.7 verification](docs/v0.7-verification.md) and the [pending owner checklist](docs/review-after-v0.7.md).

## Discovery, stack search and return to work

Press **/** to search or **F → Stack and text filters** to build a query. **R** refreshes local evidence. **U** opens unfinished work for the selected project.

Open **X → Discover projects** after configuring local roots in Settings. Review the candidates, group repositories or attach them to a project, then confirm. Document content is searchable only after you grant access in **Settings → Document permissions**. **X → Import tasks from Backlog.md…** previews a conversion into a separate home.

```sh
phub search 'lang:python' --json
phub search 'framework:spring-boot version:3.x' --json
phub search 'text:"token rotation"' --project shop --json
phub discover --root work --json
phub resume --project shop --json
phub import backlog --source /absolute/backlog --destination /absolute/new-home --json
```

Replace the example IDs and paths with your own. These commands are read-only. Confirm discovery and import in the TUI. See [search, privacy and discovery](docs/discovery.md) and [Backlog import](docs/backlog-import.md).

## Relationships and reuse

Open a consumer project and press **5 → N** to track a local branch, a confirmed release stream or a file. **Tab** switches between Uses and Used by. **Enter** shows the scoped comparison, **V** switches the comparison baseline and **A** opens review actions. Skipping an update advances the review baseline while keeping the previous adoption visible.

Press **J** in the catalog to start a project from multiple sources. Review the pinned files, resolve conflicts and save an English implementation brief. Reopen it with **5 → L**. Creating a task, launching an agent, copying files through Commands and confirming adoption are separate actions.

```sh
phub check --project CONSUMER_ID --json
phub relationship list --project SOURCE_ID --direction incoming
phub relationship show --project CONSUMER_ID --link LINK_ID --json
phub relationship diff --project CONSUMER_ID --link LINK_ID --since applied
```

See [Relationships and transfer recovery](docs/relationships.md) and [v0.5 verification](docs/v0.5-verification.md).

## Settings and language packs

Press **S → Language packs**, select Russian (`ru`) and press Enter to switch immediately. Select English (`en`) to switch back. The build includes [ru.yaml](internal/i18n/packs/ru.yaml). The language also applies to subsequent CLI runs. Commands, JSON keys, stored status values and user content stay unchanged.

**Settings** includes **Theme** (`dark`, `light`, `mono`) and **Refresh interval** (5–86400 seconds, 0 disables automatic checks). Preferences are saved in `settings.md` under `--home`. Defaults: `en`, `dark`, 60 seconds. T changes the theme for the current session. The catalog always displays a list, including when older settings specify `view: grid`.

To add a language without rebuilding, save a UTF-8 file such as `de.yaml`:

```yaml
code: de
name: Deutsch
plural: simple
messages:
  "Settings": "Einstellungen"
  "[S] Settings": "[S] Einstellungen"
  "Language packs": "Sprachpakete"
```

Under **Language packs → Install from file**, enter the absolute path, press Ctrl+S and select the language. Alternatively, copy the file to `languages/` in the workspace and choose **Reload packs**. Installation preserves existing files. Replace files manually to update them. To remove a pack, switch languages, delete the file and reload.

The filename stem must match `code` (e.g. `de` or `pt-br`). `en` and `ru` are reserved. Maximum size: 1 MiB. Use the English keys in `ru.yaml`. Preserve spaces, newline counts and the order of `%s`, `%d`, `%v`, `%w` placeholders. `simple` distinguishes one from other numbers; `slavic` also supports `.few` forms and number endings. Missing translations fall back to English. Load errors appear in **S → Diagnostics** and on CLI stderr.

## Controls

* **Catalog.** N creates a project, E edits it. Set `stage: archived` to archive. To restore, choose F → Archived and change the stage. `/` starts live search, Esc cancels. Navigate with ↑/↓, Home/End and PgUp/PgDn. Press Enter or click a project name to open it. The catalog and Overview show indexed languages and frameworks (— if unavailable). Q and Ctrl+E → `quit` ask for confirmation; Tab → Enter confirms, Esc cancels.
* **Settings (S).** Under Machine roots, enter one mapping per line, e.g. `code=/absolute/path` or `docs=C:\Documents`. `root://code/service` resolves under `code`. Absolute paths also work. `?` and `doctor` show the machine ID from `PHUB_MACHINE` or the hostname. S also opens diagnostics.
* **Project.** 1 overview, 2 releases, 3 tasks, 4 agent, 6 commands, 7 history. 0 returns to the catalog, Esc goes back. Tab and Shift+Tab move between overview sections. For repositories and resources, N adds, E edits, Enter shows details, O opens the system handler and D unlinks after confirmation. Files and history remain intact. L loads the full commit list for a repository. Use ←/→ to filter history.
* **Tasks.** N creates, E edits, M changes status. F filters, including ideas, completed and archived tasks. Open statuses: `todo`, `doing`, `review`. In the form Ctrl+G and Ctrl+D toggle repository and resource links. Use `## Acceptance Criteria`, `- [ ]` and `- [x]` in Markdown. Legacy Russian acceptance headings are recognized in every interface language. Enter inserts a newline in multiline fields.
* **Forms.** Tab and Shift+Tab move between fields and buttons. Ctrl+S validates and saves, or opens release confirmation. Esc cancels. After an external edit, the form retains your draft. Copy your changes before leaving, reload with Ctrl+R and reapply them.
* **Status.** `!` shows issues; Enter jumps to the object. `?` opens help. T cycles dark, light and monochrome themes. `NO_COLOR` disables color. R in the catalog and Ctrl+R on project pages reload data. Automatic checks run every minute by default, with up to four concurrent Git processes and a 10-second timeout per process.

## From Inbox to review

1. Press **I** in the catalog or overview, then **N**. Enter an idea and save with Ctrl+S. You can start with zero projects. Reopen Inbox, search with `/` and Ctrl+S, or press Enter on an idea to inspect, edit, archive, assign it as an idea, convert it to a task or create a project. Confirm the destination with Tab, Enter. A converted item retains its target link and leaves the active Inbox.
2. In a project press **3**, then **K** to switch between list and board. Each project remembers its view for the session. The board starts with all non-archived statuses. Move with arrows, change columns with Shift+Left/Right, or use M for status and position. At 80 columns, navigate one column at a time. F filters each view. Archived tasks are available in the list.
3. Use **E** to enter an optional deadline and reminder independently. Use local `YYYY-MM-DD HH:MM` or RFC 3339 with an offset for ambiguous times. Times are stored in UTC. Open **!** or task details, then **R** to edit, snooze for ten minutes or dismiss an occurrence. Deadlines stay visible after dismissal. Checks run while ProjectHub is open, including when automatic Git refresh is off. Completed and archived tasks suppress alerts.
4. In task details **D** opens linked decisions and **H** opens agent runs. In **7 → Decisions**, N records a decision. Enter opens it, S records a replacement, P follows the predecessor and T opens a linked task. Esc returns. The timeline also includes Git activity, releases, task transitions and agent runs.

### Optional OpenCode handoff

Press **A** on a task or **4** in a project. Use ↑/↓ and Enter to choose the repository, launch mode, template, template language and individual references. A star indicates a linked suggestion. Only checked references contribute paths. Use a file path for an Obsidian note, or a vault directory and a relative note name. Directories and URLs cannot be attached. External files can require additional permissions. PDF support depends on the tool.

* **E** edits the prompt, **G** regenerates it, **P** previews and **C** copies. If the clipboard is unavailable, select the text in the read-only dialog. These actions work without Git or OpenCode. Escape closes the draft without changing the task.
* You can choose the language of built-in implementation, planning and review instructions independently of the UI. Add plain UTF-8 templates under `templates/<id>.md` (up to 1 MiB). Use `{{task}}` for the project and task including the original Markdown, `{{paths}}` for selected paths. Missing sections are appended. Templates do not evaluate expressions.
* **Copy only** is the default. **Interactive** starts `opencode` in the selected directory; copy with C first, then paste in OpenCode. **Foreground command** sends the prompt to `opencode run` on stdin. Use a CLI supporting piped input. Press Esc to cancel the foreground process. If the CLI does not support this transport, use copy only.
* **P** previews the prompt. **L** launches the selected mode directly. Opening OpenCode from the repository picker starts the session in the chosen directory. **OpenCode can edit files and send context to its configured provider.** The external tool retains its own permissions and logging. Use trusted workspaces and review sensitive text before launching.
* On return, Git worktrees show HEAD and dirty file counts. Concurrent edits may contribute. Source folders without Git show the process result without a Git comparison. A successful process exit offers **R** to move the task to review. ProjectHub never automatically marks it done, records a release or deploys. An unfinished run is shown as unverified and is never restarted automatically.

## Custom commands and workflows

Select one project and press **Ctrl+P** or **:**. Search for `push git` and press Enter to preview. **6** opens the command editor and recent runs. Use **F** to select paths, **E** to adjust inputs and **M** to enter a commit message. Review the plan before pressing **L**: this starts the entire workflow, including commit, remote checks and push. A push leaves deployment status unchanged.

ProjectHub asks once for detected risks such as deletion, overwriting files and force pushes. Detection cannot predict arbitrary program, script, hook or agent behavior. If **ROOT_BUSY** appears, check the directory and owner PID. **C** is available only when all conflicting owners appear to have exited. Verify their children have stopped before confirming, then retry manually.

```sh
phub command list --project PROJECT_ID
phub command plan "push git" --project PROJECT_ID --json
phub command run "push git" --project PROJECT_ID --dry-run
phub command history --project PROJECT_ID
```

See the [command guide](docs/commands.md) for Markdown definitions, per-repository version settings, permissions, CLI examples and recovery. The Russian pack includes the new controls. Other packs fall back to English for missing keys.

## Checking releases

Open **! Attention** to see unstaged paths in a local changes warning. Press **Enter** for the full scrollable list in repository details. Keyboard hints use a contrasting color in both color themes; `NO_COLOR` keeps plain text.

In **! Attention**, select a warning and press **Delete**. For a failed or cancelled standalone command, confirm to permanently remove just that run and its journal. Other runs and the command definition remain intact. Warnings backed by ongoing conditions or recovery records (including batches, transfers and release campaigns) are hidden instead. Press **H** to switch between active and hidden warnings, even when the active list is empty. Press **R** in the hidden list to restore a warning.

Hidden warnings are excluded from attention counts, notifications and `check`. Preferences are stored per machine in `warnings/<machine>.md`. The hidden list shows only conditions still present. A changed Git status, such as a different set of uncommitted paths, can trigger a new warning. Hiding a warning leaves the working tree unchanged.

1. Open a project, press 2 and select a repository.
2. Press R. ProjectHub selects the only available repository and component automatically. Choose a target if there are several. Ctrl+R refreshes the available release streams. The version field suggests the next patch after the last non-voided release for the same repository, component, target and criterion (`0.3.1` → `0.3.2`, `v1.2.9` → `v1.2.10`). For a first release or a different version format, enter the version manually. Check or edit the version, SHA and release time. Ctrl+G inserts the tracked branch tip. The HTTP(S) link is optional for manual releases. Ctrl+S opens review with Back selected. Press Tab, Enter to confirm.
3. H opens release history. Press V on a mistaken record, enter a reason and confirm. This appends a `release_void` event. For an actual rollback, record a new release with the deployed SHA.

For a desktop build, edit the repository in Overview (**g 1 → E**). For a repository without components, set a target such as `desktop` and choose `package` as the criterion. For component-based repositories, configure the component's targets in `project.md`.

When linking a repository, specify a local branch such as `refs/heads/main`, tracking (`yes` or `no`), a target (usually `production`) and a criterion (`deploy`, `package` or `tag`). Enter `never` if nothing has shipped. A blank field without records means unknown. For an existing release enter the known SHA and time via 2 → R. Use the actual version and release time. **Confirmation does not deploy anything.**

By default comparison includes all tracked files. Working tree changes appear separately. ProjectHub checks the tracked local branch even when HEAD points elsewhere. A revert that restores the relevant tree produces `equivalent`. “Mixed release state” groups repositories by target; only an approved plan establishes joint delivery. Passive inspection never runs fetch, checkout, commit or push. Without Git, projects and tasks remain available and linked repositories report diagnostics. Checks skip repositories with local `clean`/`process` filters for safety. Submodule contents are not scanned separately.

## Release coordination

See [Release plans and recovery](docs/releases.md) for a two-repository walkthrough, evidence formats, migration, worktree safety and Linux background workers. Manual recording remains available without a plan. The module is now `github.com/procris/ProjectHub`; the binary is still `phub`. Existing Markdown and schema-1 command journals need no conversion.

On **2**, use **U** Status, **P** Plans, **J** Jobs, **E** Target and **N** New plan. New plans prefill the sole repository/component for the selected target even when no changes are pending. With `phub release record`, you can omit `--repo` if the project has one active repository. In Plans or Jobs, **Enter** opens details and **A** opens actions. **C** opens the selected item's command. **R**, **H** and history **V** retain their release functions. **S → Notifications** configures optional desktop alerts. `phub check --notify` shares their local deduplication history. Desktop delivery defaults to off.

Choosing a different configured target in a new plan resets the item list to the pending streams for that target.

## CLI

Place `--home DIR` before the command. See `phub --help`. Substitute your own values:

```sh
phub doctor
phub idea "Review retry behavior"
phub idea --project PROJECT_ID "Clarify timeout handling"
phub check --json
phub check --project PROJECT_ID
phub release history --project PROJECT_ID --repo REPO_ID --json
phub release record --project PROJECT_ID --repo REPO_ID --target TARGET --version VERSION --sha SHA --released-at RFC3339 --confirm
phub release void --project PROJECT_ID --id RELEASE_ID --reason TEXT --confirm
```

`record` also accepts `--evidence https://…`, `--artifact`, `--criterion` and `--component`. An abbreviated SHA must resolve to one commit and is stored in full. Times use RFC 3339. Comparison selects the latest `released_at` for each project, repository, component, target and criterion. Repeating a record is safe. Different SHAs or artifacts at the same time produce a diagnostic. Both `record` and `void` require `--confirm`.

`check` exits with 0 for no issues, 1 for attention required (including missing release baselines), 2 for errors or an incomplete snapshot. JSON on stdout includes `schema`, `checked_at`, `projects`, `diagnostics`. Errors go to stderr. Other commands return 0 on success.

## Storage and portability

The format remains `schema: 1` and needs no first-run migration. `workspace.md`, `settings.md`, `machines/<id>.md`, `inbox/*.md`, `projects/<id>/project.md` and each project's `tasks/*.md`, `releases/*.md`, `decisions/*.md` and `events/*.md` contain YAML front matter and a free-form Markdown body. Tasks can include `rank`, `origin`, `due_at`, `remind_at` and notification state. Run records contain IDs, timestamps, mode, outcome, exit code and Git observations. ProjectHub does not store prompts, transcripts, environment variables or selected document contents in run records. Generated UUIDs keep paths stable across title changes. Close the application, copy the entire workspace, configure roots on the new machine and run `doctor`. Restore unknown schemas manually from a verified backup. Keep secrets out of fields.

Writes use a short `.phub-lock`, a SHA-256 check of the original document, a temporary file, `Sync` and same-directory replacement through `os.Root`. Each document is written independently. External editors can ignore the lock. After a crash remove an empty stale lock directory only after verifying that all app and CLI processes have stopped. Network filesystems with different replacement semantics are untested.

Multi-file changes write a private `.phub-pending` recovery record containing the expected versions and intended documents. A scan or subsequent write completes known partial changes. If an external edit conflicts, back up the workspace including the marker. Restore the expected files and rescan, or move the marker aside and reconcile both versions manually. Never publish recovery records.

## Tests and screenshots

```sh
go mod tidy
go vet ./...
go test ./...
go test -race ./...
go test -v -count=1 ./internal/cli -run TestPartialReleaseLifecycle
go test -count=1 ./internal/tui -run 'TestBoard|TestReminderClock|TestDecisionTimeline|TestPromptSelection|TestAgentReturn|TestWorkflowFrames'
PHUB_SNAPSHOTS="$PWD/snapshots" go test -count=1 ./internal/tui -run '^TestFrames$'
```

PowerShell: `$env:PHUB_SNAPSHOTS="$PWD\snapshots"` then `go test -count=1 ./internal/tui -run TestFrames`. Enable color and unset `NO_COLOR` for ANSI. `*.txt` and `*.ansi` come from the real `View` using test-created records. Race checks require a host C compiler. CI runs vet, tests and CGO-free builds on Linux, Windows and macOS.

| Acceptance | Coverage |
|---|---|
| A01, A03 | `TestCreateAndConflict`, `TestMetadataAndConflict`, `TestNestedUnknownAndConcurrentWriters`: creation, restart, body, CRLF, conflicts |
| A02, A08 | `TestExternalMaterials`, `TestOpen`, `TestBrokenSiblingAndEscape`, `TestUI07`: mocked launch, unlinking, invalid documents, roots and generations |
| A04, A10 | `TestPartialReleaseLifecycle`: two temporary Git repositories, CLI and TUI, reload, W3 before confirming W2, HEAD, refs, index, files and status comparisons |
| A05–A07 | `TestGitStates`, `TestPorcelain`, `TestClassify`, `TestGroups`, `TestConcurrentRecord`, `TestFactsAndArguments`: branches, revert, shallow clones, invalid SHA, duplicates and voids |
| A09, UI01–UI03 | `TestFrames`, `TestDialogAndEmptySnapshots`, `TestUI02`, `TestUI03`: geometry, colors, sizes and Unicode |
| UI04–UI07 | `TestRecordFromTUI`, `TestUI05And06`, `TestUI07`: confirmation, keyboard, mouse, filters, resizing and empty states |
| UI08 | In a PTY with a tracked repository try Enter → 2 → R → Esc → 3 → 7 → ! → Esc → 0 → Q → Tab → Enter. Check cursor, input and screen restoration. Repeat project and task creation in a separate workspace at 80×24. |

**Manual external application checks on each OS.** In a test workspace link an external `Plan.md`, `My file.pdf`, folder, HTTPS URL and Obsidian note with spaces and `&` in its name. Open each via Enter → O. Linux uses `xdg-open`, macOS uses `open`, Windows uses `ShellExecuteW`. Verify the selected file or note. If no handler exists, check that details show the address. Unlink with D, confirm and verify that the original remains intact. For safety, automatic file opening is limited to common document and image formats listed in `internal/platform/resources.go`.
