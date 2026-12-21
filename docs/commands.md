# ProjectHub commands

Press **B** in the catalog or type `create workspace command` in **Ctrl+E** to create a workspace definition. With multiple projects checked, **Ctrl+P** lists only workspace commands. See [sequential execution](workspace-batches.md#freeze-and-confirm).

Open a project and press **6**, or use **Ctrl+P** or **:** on a highlighted project or task. The palette searches titles, IDs and descriptions. Enter previews the selected definition. Esc returns. Preview uses local evidence, including cached upstream refs that can be stale. It creates no journal, runs no user code and contacts no remote. `WORKSPACE_BUSY` means a lock or pending Markdown write prevented a consistent preview. Finish normal workspace recovery and preview again.

## Catalog actions

**Ctrl+E** opens the action input on the project list. Start `create task`, accept one word at a time with Tab or Right, and press Enter to open the form. Up/Down cycles alternatives. Brackets distinguish the completion under `NO_COLOR`. A partial phrase does not run. **?** opens the searchable [reference](action-map.md); Enter inserts the chosen phrase, Esc restores the draft. Inside a quoted value `?` is literal. English phrases work in both language packs.

Use `create task --project api --title "Review dependencies" --priority high` for one project. Prefer exact IDs when names repeat. `record release --repo backend` opens the normal stream chooser or draft. For an exact stream use `--stream backend/default/production/deploy`. `select matching` adds matches to the review set. Singular actions never distribute tasks to checked projects.

## Palette shortcuts

Open **6**, select `builtin/push-git`, press **K**, type `GP` or `^gp`, and save with **Ctrl+S**. Alternatively use **F2** to record two Ctrl letters. Clear the field to remove the binding. The builder's Shortcut choice opens this editor after saving. `command-shortcuts.md` stores uppercase pairs by qualified ID separately from command files and trust. Reassignment asks for confirmation. Conflicting manual edits disable that pair. **F1** shows stale assignments and conflicts.

Open **Ctrl+P** or **:**. Press **Ctrl+G** to see all `^G_` matches regardless of earlier search text. Hold Ctrl and press P or release and press Ctrl+P again. Arrows and Enter work too. Both paths open one preview. Press **L** to run. Esc or Backspace restores the previous search and row; Esc again closes. Ordinary text resumes search. Ctrl+C is reserved. Some terminals alias Ctrl+H/I/J/M or intercept combinations. Check with F2 and keep text search available.

## Interactive commands

Save this as `commands/dependency-review.md` in the workspace:

```yaml
---
schema: 1
kind: command
id: dependency-review
title: Create dependency review
scope: workspace
executor: internal
action: create task
arguments:
  title: "Review dependencies in ${project.title}"
  priority: high
  status: todo
  body: |
    Check direct dependencies for project ${project.id}.
    Include upgrade risks and a rollback plan.
---
Creates one project task for the highlighted project.
```

Select a project, review the rendered fields and press **L** to run. The Markdown body describes the command; `arguments.body` becomes the task text. A created task uses its operation ID. After an interrupted acknowledgement, inspect **6 → H** and use **R** on an uncertain internal run to reconcile a published task. Starting a new invocation deliberately creates a different ID.

Saved actions support `create task`, `create workspace-task`, `open project`, `open tasks`, `open board`, `open history`, `search projects` and `resume project`. Other actions remain available through their normal workflows. Prompt and Internal require interactive review. They cannot run as release methods, batch children or unattended CLI process plans.

Save the following as `projects/<project-id>/commands/audit-tests.md`:

```yaml
---
schema: 1
kind: command
id: audit-tests
title: Review test coverage
scope: project
executor: prompt
cwd: repo
terminal: separate
---
Review test coverage in `${project.title}`.
Focus on `${repo.id}` and suggest three missing tests.
```

* **R** selects one repository. Review its resolved directory. A prompt also supports `cwd: custom` with `cwd_path`, or `cwd: workspace` in a workspace definition. **E** opens the definition editor. Review multiline text, including trailing newlines.
* **T** opens the machine-local terminal menu. Available profiles appear first. **Automatic** shows the first usable launcher. Press **T** again to test the highlighted profile without running OpenCode. Selecting an unavailable profile explains the problem and keeps the previous setting.
* Linux requires a graphical session (`DISPLAY` or `WAYLAND_DISPLAY`). ProjectHub checks executables on `PATH` in this order: `ptyxis`, `kgx`, `gnome-terminal`, `konsole`, `xfce4-terminal`, `kitty`, `alacritty`, `wezterm`, `ghostty`, `xterm`. XTerm requires `DISPLAY` even on Wayland. Detection checks executable availability and session variables; use the profile test to verify that a window opens.
* macOS uses `/usr/bin/open` and Terminal with a fixed helper document. Windows uses a new native console. Automatic detection never falls back to running in ProjectHub's own terminal.
* **M** selects interactive startup or explicit noninteractive [OpenCode Run](https://opencode.ai/docs/cli/). Press **L** to check the displayed executable and launch. Interactive requires advertised `--prompt` support; Run checks `opencode run --help`. No prompt is sent during the probe. Run waits for Enter before closing. ProjectHub remains usable.
* For a repository-bound prompt, ProjectHub runs `opencode session list --format json --max-count 10000` in the working directory. It passes `--session` with the most recently updated top-level session matching that exact directory, excluding other worktrees. If none matches, OpenCode starts a new session. If the lookup fails, launch stops and shows a diagnostic. Workspace-only prompts, unattended jobs and batch runs keep separate contexts.
* The helper authenticates a short-lived request over local loopback, rechecks identities and holds the writer lease until OpenCode exits. A launcher exit alone cannot establish success. Inspect **6 → H** for the outcome. An uncertain launch is never automatically repeated. Check the other window, working tree and running processes before any new invocation.
* Never include secrets. OpenCode may send text to a provider. The argument can be visible to local process inspection. The command Markdown contains the template. The run journal stores a digest instead of rendered prompt text. A prompt must be nonblank UTF-8, at most 12,000 bytes, without NUL.

### Placeholder insertion

Use **F2 Insert placeholder** or **Ctrl+Space** in a supported field or editor. Text substitution occurs once. Use `$${project.id}` for a literal `${project.id}` in a prompt or internal argument. Process expansion keeps its existing rules. Project values include `project.id`, `project.title`, `project.stage`, `project.next_step` and sorted `project.tags`. A bound repository supplies `repo.id`, `repo.title` and local `repo.path`. An existing task supplies `task.id` and `task.title`. Missing context blocks expansion. Version and release variables retain their process-only restrictions.

## Define a command

Use **N** to create, **E** to edit, **O** to open the file, **D** to disable or enable the selected command, **R** to reload and **H** for runs. Enabling validates the definition without running it. If validation fails, use **E** to correct the definition and try again. Keep the form ID, scope and front matter consistent. Built-ins are read-only. You can also use an external editor.

Press **Del** on a custom command and check the path before confirming permanent deletion. This removes the definition and all run journals and errors for its qualified ID across projects. Shortcut assignments remain. An unfinished run blocks deletion.

For a previously deleted command, open a run from **! Attention** or **6 → H**, press **Del** and confirm cleanup. This removes its history across projects. Cleanup does not stop child processes, release locks or undo command effects. If you see `CHILD_UNCERTAIN`, verify the child has stopped before retrying any operation.

Save errors wrap in the form and Markdown editor. Press **F3** to scroll through a long error and **Esc** to return to the draft.

### Builder and Bash example

Choose a process or workflow preset. Scope defines where the command is stored. Choose the working directory separately. Use arrows on choices, Tab between fields, Enter to edit argument rows, Ctrl+↑/↓ to reorder and D to remove. Ctrl+D shows the working directory and Ctrl+F selects a script. Ctrl+E opens the scrolling Markdown source. Ctrl+S there validates and applies to the draft; Ctrl+S in the builder saves the definition. Esc lets you discard changes. Review the executable, script fingerprints and resolved arguments before running.

```yaml
---
schema: 1
kind: command
id: check-script
title: Run repository checks
scope: project
executor: process
cwd: repo
program: bash
args: ["scripts/check.sh", "--verbose"]
timeout_seconds: 300
env_allow: []
---
```

Install Bash on the host. The first argument must be a literal local script inside the resolved working directory. Keep a path containing spaces in one argument. Options such as `-c`, dynamic script names and path escapes are rejected. There is no interpreter fallback.

For a process, `cwd: custom` and `cwd_path: services/api` select an existing subdirectory of an explicitly chosen repository. Alternatively use a mapped directory such as `cwd_path: root://tools/checks`. Review the resolved physical location after a machine mapping changes. Git worktrees and common directories participate in writer leases. Release commands still require the release repository. Keep `cwd: workspace` limited to workspace scope.

| Workspace-relative path | Qualified ID |
|---|---|
| `commands/verify.md` | `workspace/verify` |
| `projects/app/commands/verify.md` | `project/app/verify` |
| `projects/app/commands/web/verify.md` | `repo/app/web/verify` |

Use portable IDs as for projects. No definitions are discovered in attached repositories. A workspace definition is visible in every project. Each invocation has exactly one project owner. Use qualified IDs to resolve duplicate names.

Example `commands/verify.md` for a repository containing `tools/verify.py`:

```markdown
---
schema: 1
kind: command
id: verify
title: Verify repository
scope: workspace
executor: process
cwd: repo
program: python3
args: ["tools/verify.py", "--project", "${project.id}"]
timeout_seconds: 300
env_allow: []
metadata: {team: example}
---
Run the local verification script.
```

Use `cwd: workspace` only with `scope: workspace`. Timeouts are 1–86400 seconds. Optional `platforms` maps `windows`, `darwin` or `linux` to `{program: ..., args: [...]}`. Use `disabled: true` to pause discovery as a runnable command. Keep unrelated metadata under `metadata`. Invalid definitions appear with a diagnostic.

Arguments support `${project.id}`, `${project.title}`, `${repo.id}`, `${repo.path}`, `${task.id}`, `${version.current}` and `${version.next}` when available. They are passed as argv, with one substitution pass. Use a native program on a trusted PATH or an absolute path. Use an explicit interpreter with a literal script path under the working directory as its first argument. Avoid shell fragments, command strings and Windows batch files. Only PATH, required Windows environment entries and explicitly allowed variables go to custom programs. Never put secrets in definitions, paths, command names, arguments, messages or output.

Review the preview before pressing **L**. A run proceeds without separate trust and stage prompts. ProjectHub requests a single confirmation for detected risks such as `rm`, `purge`, SQL `DROP`, `git push --force`, deleting refs, overwriting transferred files and retrying an uncertain process. Detection uses resolved arguments, planned changes, explicit interpreter scripts and agent prompt text. Scripts larger than 1 MiB require confirmation. Detection can miss indirect effects or flag harmless text. Programs, scripts, Git hooks, signing tools and credential helpers run with your permissions. Only run code you trust. Keep Git identity, signing and authentication configured in Git; use a credential helper or agent that works without a terminal prompt.

## Workflow and version policy

`builtin/push-git` is available without a file. For a local-only workflow, create `projects/app/commands/prepare.md`:

```markdown
---
schema: 1
kind: command
id: prepare
title: Prepare local changes
scope: project
executor: workflow
select: changed_repositories
on_error: stop
steps:
  - {use: preflight}
  - {use: bump, strategy: patch}
  - {use: validate}
  - {use: commit, message_from: user}
---
```

For a process-only workflow use `select: explicit` with steps such as `- {use: process, command: workspace/verify}`. References must resolve to process definitions. A final `- {use: push}` after commit enables separate remote review.

Add a `commands` block inside each relevant `repositories` entry in `projects/app/project.md`:

```yaml
commands:
  version:
    adapter: npm
    strategy: patch
    path: package.json
    lockfile: package-lock.json
    include: ["src/**", "package.json"]
    exclude: ["docs/**"]
  validate: ["workspace/verify"]
```

* `version` patches a single stable `X.Y.Z` in `VERSION`. `npm` patches the package and matching root versions in a declared npm lockfile (versions 1–3). Workspaces and mismatches block the operation.
* `maven` handles the direct `pom.xml` project version or `${revision}` backed by the local revision property. Inherited versions, modules and SNAPSHOT need manual handling.
* `external` requires `command`, `files`, `current` and `next` in `version`. Each tracked target must contain exactly one occurrence of the current value. The trusted process must produce exactly the reviewed replacement.
* Use `adapter: none` or explicitly skip a bump for a repository. Missing policies and manual version edits need review. No version comes from a release tag.

By default tracked code is selected. Review exclusions, docs, untracked paths, renames and deletions. **F** or repeated `--file REPO_ID:path` sets an explicit list for that repository. Sensitive paths stay excluded. Resolve mixed staging, unrelated staged entries, conflicts, unsafe filters, nested repositories, submodules or linked worktrees before continuing. Use **R** or repeated `--repo` to restrict the plan. **E** accepts IDs to skip bumps or an explicit branch mapping. The working branch must already be checked out.

## CLI and approvals

Replace uppercase placeholders. Global `--home DIR` precedes `command`. Use a real terminal for execution. Type `yes` at each requested approval; Enter declines. JSON goes to stdout and interaction to stderr.

```sh
phub command list --project PROJECT_ID --json
phub command plan "push git" --project PROJECT_ID --json
phub command run "push git" --project PROJECT_ID --dry-run
phub command run "push git" --project PROJECT_ID --message "Update navigation"
phub command run workspace/verify --project PROJECT_ID --repo REPO_ID
phub command history --project PROJECT_ID --json
phub command show RUN_ID --json
phub command resume RUN_ID
```

Optional inputs: `--task TASK_ID`, `--no-bump REPO_ID`, `--branch REPO_ID=refs/heads/local:origin:refs/heads/target`. Use `--message` on resume if an outstanding commit still requires the original message. Exit codes: 0 complete or no work, 1 blocked or incomplete, 2 invalid request or unreadable plan, 130 interrupted.

Review the local plan, version edits, validators, message and destination refs before running. ProjectHub validates participants before the first commit, checks the remote tips and proceeds with sequential pushes. An interruption can leave staged files or version edits. ProjectHub performs no automatic rollback. A clean repository with outgoing commits can participate without another commit. Missing or divergent targets require investigation. Pushing never records a deployment.

## Recovery

Open **!** or **7 → Commands**, inspect the run, then use **R** to resume. Each `runs/<id>/run.md` contains a frozen plan. Ordered `events/*.md` store attempts and evidence. These schema 1 Markdown records have JSON bodies. Older task, agent and release documents keep their existing formats. History can contain local paths; protect workspace backups.

* `COMMAND_PARTIAL`: check the failed step, repair the cause and resume the same ID. Completed commits and verified pushes are preserved.
* `COMMAND_UNCERTAIN`: inspect external effects. Verify bumps by hash, commits by parent/tree/message, and delivery by a permitted live ref check. An unknown custom process needs explicit retry approval.
* `COMMAND_DRIFT`: inspect changed inputs, files, index, configuration, scripts and destination. Rebuild the preview if the approved evidence no longer matches. Review existing edits and commits first.

Commands and OpenCode share per-user working-root leases under the OS user cache directory in `projecthub/leases`. `ROOT_BUSY` reports overlapping paths and owner PIDs, or the underlying filesystem error. A crash or `CHILD_UNCERTAIN` can leave `*.lock` files. When all conflicting owners have exited, verify that no child, Git process or external writer remains. Press **C** in the TUI and confirm to clear only the matching locks. ProjectHub rechecks ownership and file identity before removal. Retry the original action manually. Workspace `.phub-lock` and `.phub-pending` are separate; follow the README for Markdown recovery.
