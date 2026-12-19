# Workspace tasks, batches and SSH

## Git and navigation

In Overview use Tab and Shift+Tab or jump with `g` and a digit. Open a repository to distinguish the checked-out branch, local working tree and tracked release ref. Staged compares index to HEAD; unstaged compares tracked working files to the index. A partially staged file contributes to both. Unmerged paths contribute to both totals and have a conflict count. Untracked excludes ignored paths. A failed scan reports unavailable. Clean says nothing about push or deployment. Release tracking starts off. Enable it explicitly, choose the target and criterion and record the baseline, or choose never released only when true. Use L, Enter and C for full commit identity and copying.

## Independent work

Open Shift+W or X → Workspace tasks. N creates a task. Write criteria as `- [ ]` in the Markdown body. Link projects with Ctrl+G. A link can break if a project is archived or removed. The task stays under `tasks/<id>.md`, with changes under `tasks/<id>/history/`. Use ! for reminders. Open the task and press C for its distributions. Inbox remains for untriaged ideas. Completion, archive, restore and reminders belong to each task independently.

## Freeze and confirm

For a direct command run, check multiple projects with **V → Space** and press **Ctrl+P**. The palette shows workspace definitions only. Select a process or workflow, set repository bindings and press **Ctrl+S** to preview all targets. **L** saves the batch and runs it in order, stopping on failure, cancellation or drift. Review any risk warnings before continuing. Prompt and internal commands show an ordered target list. Launch each preview separately; task creation and successful terminal exits advance to the next preview when the catalog is idle. Navigation actions open the selected page. The **Enter** flow below lets you advance manually.

1. Search, for example `framework:spring-boot version:3.x`. Inspect evidence with lowercase w. In V mode use Space or checkboxes, P for the current page, A for all matches, C to clear, Esc to discard. Filtering keeps selected IDs. New matches are excluded until selected.
2. Press Enter. Review hidden entries with Space, reorder with minus/plus and remove with D. Resolve stale or unavailable targets before Ctrl+S. Match evidence is a hint; review each repository binding yourself.
3. Choose **Create tasks only**, **Create tasks and run sequentially** or **Run workspace command**. For tasks, choose a workspace task or write a one-off TODO. Choose whether to copy dates. Review the title, priority, body, criteria, child IDs and repositories. Agent prompts include only approved references for that project. The tool may send information to its provider.
4. For commands select `workspace/<id>` or `builtin/push-git`. Review each plan, destination and possible commit. A shared physical destination is blocked. Saving a batch does not run it. Re-enter the exact commit message when requested; only its hash is stored in the batch.
5. Confirm publication. Each selected project receives one independent `todo` in task modes. Subsequent parent edits leave children alone. Reopening an existing batch preserves edits. Creating another batch can create additional children. Inspect missing children manually.

## Run and recover

Open X → Batches. Enter inspects a target, T opens its task, R opens its run. N acts on the **first unfinished project** in frozen order. One invocation can include local work, commits and pushes. Detected risks trigger a single warning. Review the agent outcome explicitly, including nonzero exits. Acknowledgement records review; inspect the run for actual exit status. No push or agent exit records a release or completes a task.

Between projects, Esc leaves the queue paused. S skips with a reason; C cancels the remainder. During execution Esc offers cancellation of current work. Completed effects remain. A crash can leave `running` as the last recorded intent. Restarting opens no child. Verify that writers have stopped and follow [stale lease instructions](commands.md) before clearing a stale lock. Use N to reconcile against the recorded run. A command retry uses its child journal. For an uncertain agent, inspect local changes and the launch evidence, then skip with a reason or cancel. There is no automatic relaunch. If inputs drift, review a new batch for the remaining projects.

`batches/<id>/batch.md` contains frozen IDs, source snapshot, order and fingerprints. `events/<sequence>.md` records linked attempts and outcomes. Protect these files and backups: task prose, infrastructure and skip reasons can be private. Keep secrets out of all fields. Read-only inspection:

```sh
phub batch list --json
phub batch show BATCH_ID --json
```

Schema 1 counts partition targets. Compare each item's `state` with `task_status` separately. Use History and Resume for project links, ! for items requiring review.

## Env

Use `g5`, N. Definitions under `projects/<id>/environments/<id>.md` include private host and user metadata. Optional repo, component and target links describe the endpoint. Archive preserves the record. Never enter private keys or credentials into notes. Identity paths and observations live in the local user cache under `projecthub/ssh`. Changes to the endpoint or machine invalidate previous success.

Choose **Check SSH**, enter an absolute local identity path or leave it blank for the local agent, review the exact destination and confirm. The bounded public-key handshake verifies `~/.ssh/known_hosts`. For unknown or changed keys verify the fingerprint independently with the administrator first. ProjectHub never enrolls keys, opens a remote session or requests a command. Authenticated means that this identity worked for that user. It establishes no deployment or sudo permissions. Rejection does not establish that a specific key is absent.

## Пример на русском

В каталоге нажмите **Shift+W → N**, создайте задачу и добавьте критерии. Найдите проекты, нажмите **V**, отметьте их пробелом и проверьте список через **Enter**. Подтвердите выбор **Ctrl+S** и выберите «Только создать задачи». Для проверки результата откройте **X → Пакетные операции**. Проверка SSH выполняется отдельно: **g5 → Enter → Проверить SSH**. Перед подтверждением сверьте пользователя, адрес и источник ключа.
