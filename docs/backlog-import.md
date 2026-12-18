# Import a local Backlog.md collection

Use three disjoint locations: the current initialized ProjectHub home, the source directory containing `tasks/`, and a separate empty or new destination. Keep a backup. Avoid symlinks, parent/child overlaps, network shares and `..` path components. The same destination can be reused for a verified prior import from the same source path. Moving the source changes its namespace. There is no automatic rebind; keep the original location or review a fresh import into another empty home.

```sh
phub --home /absolute/current import backlog --source /absolute/backlog --destination /absolute/new-home --json
```

This command previews only. Omit `--json` for the local report. Exit 0 means the plan can be reviewed, 1 means outstanding findings and 2 means invalid input or a fatal error. Field warnings are counted separately from record outcomes. JSON includes relative filenames, native IDs, hashes, field dispositions and counts. Keep reports private.

In the current home choose **X → Import tasks from Backlog.md…**. Review the explanation and select Continue. Enter the two paths. Use **Ctrl+S** to preview. Scroll through mappings, hashes and warnings. **Esc** returns to the form. Use Ctrl+M for a mapping or add decisions one per line as needed:

```text
Ready=review
status:Someday=exclude
file:tasks/broken.md=exclude
task:TASK-8=skip
timezone=UTC
```

Use the exact source status and source task ID. Exclude an individual duplicate by relative file path. Skip leaves the destination task alone. Review the revised preview. On a complete plan press **Enter**, then select **Confirm** with Tab and Enter. ProjectHub stays in the original home. Use the displayed `phub --home` command to open the imported workspace separately.

## Supported subset

| Input | Result |
|---|---|
| Optional `config.yml` | Initial project name, status proposals. No runtime configuration or hooks installed. |
| Markdown with YAML front matter in `tasks/`, `completed/`, `archive/tasks/`, including subdirectories | One project with native tasks. Completed becomes `done`, archived becomes `archived`; provenance retains the source location. |
| `id`, `title` | Required. Stable task identity derives from the source namespace and ID. IDs never become source-controlled output paths. Duplicate IDs block publication. |
| `status` | To Do → `todo`, In Progress → `doing`, Review → `review`, Done → `done`. Missing defaults to `todo` with a warning. Map custom statuses explicitly or exclude them. |
| `priority` | High, medium and low become `high`, `normal` and `low`. Missing or unrecognized values default to normal with a finding. |
| Task body | Original Markdown, numbered checkboxes, code fences and Definition of Done retained. A recognized `<!-- AC:BEGIN -->` receives a native Acceptance Criteria heading when needed. Review untrusted prose before sharing with an agent. |
| `created_date`, `updated_date` | RFC3339 timestamps are converted. Naive `YYYY-MM-DD HH:MM`, `YYYY-MM-DD HH:MM:SS` or `YYYY-MM-DDTHH:MM:SS` require explicit `timezone=UTC` for conversion. Otherwise preserve raw values and use import timestamps where necessary. No due date or reminder inferred. |
| Labels, assignees, parent, dependencies, references | Safe fields retained as inert metadata. Internal references resolve to native IDs in the manifest. Missing and circular references are reported. No dependency scheduling or external fetch. |
| Other fields and layouts | Safe fields retained with disposition. Sensitive fields, executable hooks and unsafe references omitted. Drafts, milestones, documents, decisions and unknown files are inventoried as unsupported. No Git history or Backlog CLI required. |

Bounds: 10,000 directory entries, depth 32, 64 MiB total per tree, 2 MiB per source file, 16 MiB per destination file, 128 KiB per YAML header, 4,096 YAML nodes, nesting depth 16. Duplicate keys, aliases, anchors and explicit tags are rejected. The adapter targets this subset, not every Backlog.md release.

## Repeat and recover

- `backlog-manifest.md` records mapping version, source namespace, relative paths, original IDs, lifecycle, native IDs, hashes, metadata, diagnostics and exclusions. `Task.Origin` remains available to Inbox. `backlog-report.md` and `backlog-counts.json` describe the last publication. A no-change preview shows current counts without rewriting those files.
- Unchanged input and target produce zero writes. Renaming a file with the same ID preserves identity. Changed input can update an unchanged generated task after review. Local-only edits stay intact. With changes on both sides, reconcile outside the importer or explicitly skip. Missing records are never automatically recreated or deleted.
- Apply rechecks the inventory and mappings under destination ownership. If either side drifted, preview again. A `.backlog-pending` journal identifies an interrupted operation. Repeat the preview from the original active home with identical paths, source bytes and decisions, then confirm recovery. Files already at their expected hashes are retained. The manifest is installed last.
- When recovery reports drift, preserve both trees and the journal. Restore the exact interrupted inputs from backup or use a fresh destination. Never delete an active writer's lock. Supported Unix systems use a kernel directory lock to distinguish stale import markers. Elsewhere, after a hard process kill, verify no writer is running and back up the destination before manual lock recovery.
