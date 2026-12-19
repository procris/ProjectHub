# Release plans and recovery

## Upgrade and streams

Back up the workspace before editing configuration. Existing repositories with `release.enabled: true` keep the implicit whole-repository `default` component. Missing component IDs in old facts still refer to that stream. The new module path requires no changes to user files. Plans live in `projects/PROJECT/campaigns/PLAN/plan.md`, with numbered-by-sequence observations in `events/ID.md` beside the plan. Authoritative facts stay in `projects/PROJECT/releases/`. Command journals stay in `runs/`; jobs have `jobs/JOB/job.md`. Treat these as local records, not signed attestations.

To split a repository, add `components` alongside its existing `release` field in `project.md`:

```yaml
release: {enabled: true, target: production, criterion: deploy}
components:
  - id: api
    title: API
    include: ["services/api/**", "shared/**"]
    exclude: ["**/*.test.go"]
    targets:
      - {id: production, criterion: deploy}
      - {id: staging, criterion: deploy}
  - id: web
    include: ["apps/web/**", "shared/**"]
    targets: [{id: production, criterion: deploy}]
```

Use new IDs for the children. Explicit components replace the implicit comparison. Keep `default` only for a continuing whole-repository stream. Record a component's own starting evidence explicitly. `release history --project PROJECT --component default` still shows legacy facts. Omit `include` to include everything. Paths are relative to the repository; `*` matches one segment, `**` spans directories. Either side of a rename can affect a component. File counts are filtered; commit counts span the full range. An unknown baseline is different from `initial: never`.

## Reproduce an interrupted production release

Use disposable repositories. Substitute real IDs, full SHA values and UTC timestamps throughout. In the following example `backend` and `frontend` use implicit components. Record the initial production commits A1 and W1 with `release record`, then commit A2 and W2 on the tracked local branches.

```sh
phub release status --project demo --target production --json
phub release plan --project demo --target production --item backend/default --item frontend/default --json
phub release plan --project demo --target production --item backend/default --item frontend/default --save --fingerprint PLAN_HASH
phub release start --campaign PLAN_ID --item BACKEND_ITEM_ID --json
phub release report --campaign PLAN_ID --item BACKEND_ITEM_ID --attempt ATTEMPT_ID --source ci --event-id build42 --result success --sha A2_FULL_SHA --version 42 --occurred-at 2026-01-02T10:01:00Z --released-at 2026-01-02T10:00:00Z --evidence https://ci.example.org/runs/42 --json
phub release confirm --campaign PLAN_ID --report REPORT_ID
phub release show --campaign PLAN_ID --json
phub release resume --campaign PLAN_ID
```

Use the preview `fingerprint`, saved `id`, each `items[].item_id`, the start `attempt_id` and the report `id`. Approvals require a terminal and `yes`. Preview is read-only. Add `--exclude 'repo/component=reason'` for each pending omission, and repeat the same flags when saving. Optional inputs include `--task ID`, `--artifact ID`, `--method manual|opencode|workspace/COMMAND` and `--previous PLAN_ID`. Save freezes revisions; manual start allocates a handoff without running a program.

The report alone leaves progress at 0/2. Confirm only after checking independent evidence. If actual deployment time was omitted, pass `--released-at RFC3339` when confirming. Reopen ProjectHub: production shows **1/2**. A staging fact cannot complete it. Commit W3. Repeat start, report and confirm for the frontend item with a new event ID and **W2**. The historical plan shows **2/2** while Status and Attention still show W2 → W3. `go test -count=1 -v ./internal/cli -run '^TestReleaseCampaignLifecycle$'` exercises this sequence with a fake backend verifier.

Reports accept `started`, `failed`, `cancelled` and `success`. Use stable lowercase IDs (letters, digits, hyphens and underscores). Identical retries reuse the observation ID. Changed payloads under the same project/source/event ID conflict. A successful report needs full SHA, version, HTTP(S) evidence and the planned artifact if specified. Credentials in URLs are rejected and queries and fragments discarded. Never place secrets in fields, paths, command arguments or prompts.

```sh
phub release decide --campaign PLAN_ID --item ITEM_ID --action linked --release FACT_ID --reason "Reviewed manual production fact"
phub release decide --campaign PLAN_ID --item ITEM_ID --action supersede --release NEWER_FACT_ID --reason "Reviewed descendant"
phub release decide --campaign PLAN_ID --item ITEM_ID --action skip --reason "Deferred"
phub release cancel --campaign PLAN_ID --reason "Replaced"
phub release rollback --project demo --release FACT_ID --sha OLDER_FULL_SHA --version 41 --released-at 2026-01-03T10:00:00Z --reason "Restore prior build"
```

Rollback records an actual completed rollback. Void a mistaken fact with `release void`. Resume repairs missing links and lists next actions. Inspect unknown outcomes externally before doing anything else. For a known failed attempt, review the external failure, then use `release decide --campaign PLAN_ID --item ITEM_ID --action reconciled --reason TEXT` before another start. A skipped or superseded item stays in the denominator. A cancelled plan retains its evidence.

## Independent verifier

Configure a reviewed [process command](commands.md) with `cwd: repo`. Run `phub release verify --campaign PLAN_ID --report REPORT_ID --verifier workspace/verify`. The default command name is `workspace/verify`. No program is trusted by default. Review the resolved executable, script, arguments, source, destination and fingerprint for each invocation. The verifier must read an independent authoritative source by the supplied key. ProjectHub cannot establish that an arbitrary executable is honest or read-only. Never have the verifier follow links from reports.

Standard input contains a JSON object with `project_id`, `repo_id`, `component_id`, `target`, `criterion`, `source` and `event_id`. Return these fields plus `schema: 1`, `outcome: "success"`, full `sha`, `version`, `artifact`, `released_at` and `evidence` in one JSON object on stdout. Both output streams are limited to 64 KiB each. Stderr is diagnostic only. Failure leaves manual review available. The confirmation observation records the verifier plan fingerprint.

## Jobs and recovery

Use `release start --campaign PLAN_ID --item ITEM_ID --background` for a Linux background job. Omit `--background` for foreground execution. On the task handoff screen **B** prepares a worktree and starts a separate background OpenCode job. Review the prompt with **P** first. The existing interactive, foreground and copy actions remain available. On unsupported platforms use the foreground or manual path. Worktrees share Git metadata. They are **not a security sandbox**. A same-user agent can access local files and CLI flags do not authenticate a caller. Use manual delivery if the agent cannot enforce the requested scope.

Review the isolated path and the concrete program or prompt before launching. Release checkouts detach at the pinned SHA; task edits use `phub/JOB_ID`. The command receives release placeholders only inside an approved release context: `${release.campaign_id}`, `${release.item_id}`, `${release.attempt_id}`, `${release.component_id}`, `${release.target}`, `${release.criterion}`, `${release.expected_sha}`. Use separate argv entries. A successful process or push never proves delivery.

```sh
phub job list --project demo --json
phub job show --job JOB_ID --json
phub job cancel --job JOB_ID
phub job cleanup --job JOB_ID
```

Managed paths use the OS user cache under `projecthub/worktrees/`. Keep that cache outside workspaces and checkouts. On reconnect inspect the job, command journal, report and external deployment system. Cancellation stops local work only. Never signal a PID from a copied file. If ownership is uncertain, check the original machine, worker and children before investigating stale lease files under `projecthub/leases/`. Do not automatically delete them. Use `git worktree list --porcelain`, `git -C PATH status --ignored`, `git -C PATH diff` and `git -C PATH log` to review retained work. Preserve detached commits under a reviewed ref before any manual removal. Cleanup refuses changed, dirty or uncertain trees. There is no automatic integration or force removal.

## Notifications and exit codes

In **S → Notifications**, select desktop delivery, optional comma-separated target IDs, a snooze timestamp, local quiet start/end hours and a repeat interval. Equal hours disable quiet time. Zero repeat hours suppress unchanged alerts indefinitely. The TUI, worker and `phub check --notify` share the user-cache history. Desktop delivery uses `/usr/bin/notify-send` on Linux. Unsupported hosts retain Attention. Nothing installs a scheduler.

Reads return 0 even for pending work. New operations use 1 for a blocked action, 2 for invalid input or unreadable records and 130 for interruption. `check` keeps 0 clean, 1 attention and 2 incomplete scan. Place `--home DIR` before the command.
