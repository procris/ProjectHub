# ProjectHub commands

Open a project and press **6**, or use **Ctrl+P** or **:** on a highlighted project or task. The palette searches titles, IDs and descriptions. Enter previews the selected definition. Esc returns. Preview uses local evidence, including cached upstream refs that can be stale. It creates no journal, runs no user code and contacts no remote. `WORKSPACE_BUSY` means a lock or pending Markdown write prevented a consistent preview. Finish normal workspace recovery and preview again.

## Define a command

Use **N** to create, **E** to edit, **O** to open the file, **D** to disable, **R** to reload, **H** for runs and **X** to revoke session trust. Keep the form ID, scope and front matter consistent. Built-ins are read-only. You can also use an external editor.

### Builder and Bash example

Choose a process or workflow preset. Scope defines where the command is stored. Choose the working directory separately. Use arrows on choices, Tab between fields, Enter to edit argument rows, Ctrl+↑/↓ to reorder and D to remove. Ctrl+D shows the working directory and Ctrl+F selects a script. Ctrl+E opens the scrolling Markdown source. Ctrl+S there validates and applies to the draft; Ctrl+S in the builder saves the definition. Esc lets you discard changes. Review the executable, script fingerprints and resolved arguments before granting trust.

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

Approval applies to the displayed program, script, working root, machine and inputs for this session. Changes require new review. A run still needs confirmation. Programs, Git hooks, signing tools and credential helpers have your permissions and can write files or contact the network. Only approve code you trust. Local-only means ProjectHub performs no remote Git operation. Keep Git identity, signing and authentication configured in Git; use a credential helper or agent that works without a terminal prompt.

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

Review the local plan, version edits, validators and message. ProjectHub validates participants before the first commit and asks you to review the resulting staged diff. An interruption can leave staged files or version edits. ProjectHub performs no automatic rollback. Decline verification to finish locally. Otherwise inspect the live remote tips, outgoing range, exact destination refs and approved SHAs before allowing sequential pushes. A clean repository with outgoing commits can participate without another commit. Missing or divergent targets require investigation. Pushing never records a deployment.

## Recovery

Open **!** or **7 → Commands**, inspect the run, then use **R** to resume. Each `runs/<id>/run.md` contains a frozen plan. Ordered `events/*.md` store attempts and evidence. These schema 1 Markdown records have JSON bodies. Older task, agent and release documents keep their existing formats. History can contain local paths; protect workspace backups.

* `COMMAND_PARTIAL`: check the failed step, repair the cause and resume the same ID. Completed commits and verified pushes are preserved.
* `COMMAND_UNCERTAIN`: inspect external effects. Verify bumps by hash, commits by parent/tree/message, and delivery by a permitted live ref check. An unknown custom process needs explicit retry approval.
* `COMMAND_DRIFT`: inspect changed inputs, files, index, configuration, scripts and destination. Rebuild the preview if the approved evidence no longer matches. Review existing edits and commits first.

Commands and OpenCode share per-user working-root leases under the OS user cache directory in `projecthub/leases`. A crash can leave `*.lock` files. Stop all ProjectHub instances and verify that no child, Git process or external writer remains before removing a confirmed stale lease. The first field is the owner's PID; age alone proves nothing. Workspace `.phub-lock` and `.phub-pending` are separate; follow the README for Markdown recovery.
