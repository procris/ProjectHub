# Relationships, starters and recovery

Back up the catalog before hand-editing Markdown. Existing workspaces need no migration. Each consumer owns `projects/CONSUMER/links/LINK.md`. Incoming rows come from the outgoing definitions. Project IDs survive title changes; configure the corresponding `root://` mappings on every machine. A scan follows one edge at a time. Cycles between projects are valid.

## Track a source

Open the consumer, press **5 → N**, then **Ctrl+G** to select a source. The form accepts stable IDs and machine values. Use one of `design_system`, `stack`, `authentication`, `library`, `template`, `api_contract`, or `custom` with a key and both labels. **Ctrl+T** reuses custom labels. The following is an illustrative schema-1 file for `projects/site/links/ui.md`. Replace IDs and SHA with existing local objects. Prefer the form so the verified initial definition and audit event are saved together.

```yaml
---
schema: 1
kind: relationship
id: ui
consumer_project_id: site
consumer_repo_id: web
source_project_id: core
source_repo_id: frontend
type: design_system
mode: track
generation: 1
watch: {kind: branch, ref: refs/heads/main}
include: ["ui/**", "tokens/**"]
exclude: ["ui/examples/**"]
destination: vendor/core
initial_revision: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
initial_state: reviewed
active: true
created_at: 2026-01-02T10:00:00Z
updated_at: 2026-01-02T10:00:00Z
---
```

- `reference` provides navigation without monitoring. `snapshot` pins an object or digest. Use **A → current** to inspect the live selector and **repin** to choose a new generation. `track` compares the latest local evidence with the reviewed point.
- `branch` uses a full `refs/heads/...` ref. No fetch runs. Local edits and untracked paths appear separately when that branch is checked out. Globs use `/`; `**` matches zero or more segments. Exclusions win. Comma-separated form patterns are relative to the repository. Moves across the boundary count as an addition or removal.
- `watch: {kind: release, component_id: default, target: production, criterion: deploy}` follows effective confirmed facts. Component and relationship filters must both match the same path. Reports and staging facts cannot move production. Check [release recovery](releases.md) for missing, conflicting or voided facts.
- For a local file or Obsidian note, clear the source repository and set `source_resource_id` and `watch: {kind: resource}`. Only the current file is read. A digest change establishes that bytes differ; old bytes cannot be reconstructed from SHA-256. URLs and directories can be references.

**Ctrl+S** previews the baseline. `pending` starts with the entire selected inventory, `reviewed` starts watching, and `applied` records prior use with a rationale. An earlier branch baseline must be a verifiable ancestor. **E** edits the link. Scope, endpoint, mode or mapping changes start a generation. **D** archives or restores. Facts under `link-events/LINK/` preserve earlier definitions and decisions in sequence. Do not edit the event chain.

## Review

Use **!** to open the affected consumer. **Tab** switches direction; **F** filters by source ID, type or state (including `deferred`); **O** opens the other project. **Esc** returns. **Enter** shows the paths and history; **V** switches between reviewed and applied. Unknown adoption displays an inventory, without claiming anything about the destination. **A** opens actions:

1. Create a task or snooze until an RFC 3339 deadline. Repeating task creation for the same change returns the existing task. Completion leaves review open. A relevant change wakes a snoozed item.
2. Skip with a reason to advance only reviewed. For example, after skipping a token change, a later button change appears alone since review. Since applied still includes both.
3. Confirm full adoption only after checking the exact revision and scope. Provide a reason and optionally a matching transfer run or consumer commit. Partial adoption records included and outstanding paths and keeps the review open.
4. On rewind, divergence or void, inspect both endpoints. Restore missing objects or machine roots, then refresh. Rebaseline with a reason only when the old evidence cannot be used; the applied point remains in history. If another decision won a race, reload and inspect it before retrying.

```sh
phub check --project site --json
phub relationship list --project site --direction outgoing --json
phub relationship list --project core --direction incoming --json
phub relationship show --project site --link ui
phub relationship diff --project site --link ui --since applied --json
```

The default basis is `reviewed`. A readable relationship returns 0 even when it needs attention. Invalid arguments and missing objects return 2. `check` returns 0 for clean, 1 for attention and 2 for errors. Desktop delivery requires `--notify` and enabled settings. Quiet hours and throttling apply independently per relationship and scoped change.

## New from projects

Press **J** in the catalog; **N** still creates a blank project. Leave the repository empty for a metadata-only project, or select an existing repository by path. Add rows, including multiple scopes of one project. Use **U/D** to reorder and **X** to remove. Set the destination prefix for each row: `ui/button.css` under `vendor/core` becomes `vendor/core/ui/button.css`. A resource uses its file name. Enter technology, module and version hints explicitly.

**P** previews pins and provenance. **F** resolves file decisions. For two differing `package.json` files, keep the selected input and mark the other `manual` with a dependency reconciliation reason. `remap` takes a complete relative path. `omit`, `keep` and `manual` require explanations. Use `replace` for a reviewed existing file. Resolve dynamic or conflicting version hints with a manual decision. Hints do not establish compatibility. **S** saves after confirmation. A draft can retain open questions; automatic transfer requires a ready plan.

Reopen with **5 → L**. The project contains `starters/PLAN.md` and `briefs/PLAN.md`. **P** previews the English brief. **T** creates a task; with a task and repository, **P** opens Agent for explicit handoff. **F** previews transfer independently. If a pin, tracked tip, destination or root changed, inspect the new evidence before proceeding. No repository is initialized. No agent starts on save.

## Transfer safety and interruption

Use **A → Prepare transfer** on a link for the changes since adoption. Both a consumer repository and destination prefix are required. **F** sets individual file decisions. **L** starts the Commands approval sequence. Review trust, each replacement and final local approval. A completed copy leaves ordinary working-tree files. No automatic deletion, Git staging, commit, push or release occurs. Inspect the result with **A** and confirm adoption separately for each fully applied input.

Policy 1 permits up to 500 entries, 8 MiB per file and 32 MiB of selected content. Git input must be a regular non-executable blob. The policy rejects traversal, symlinks, submodules, unsafe names, known credential paths, Git administration and case aliases. Combining marks and ambiguous names can require a different mapping or manual handling. File names cannot reliably identify secrets. Review your selections, reasons and prompts before saving or sharing. The catalog contains local paths in ordinary repository configuration and command journals; keep it private. Briefs contain metadata and hashes, never source file bodies.

After an interruption, inspect **6 → H**, or `phub command show RUN_ID --json`. A journal in `runs/RUN_ID/` records per-file intent before installation and verification afterwards. Verify that the previous writer has stopped before clearing a stale lease. Use **R** on the command or `phub command resume RUN_ID`. Matching after bytes are retained. The approved before state can be retried after approval. Any other state requires investigation. Preserve edits and prepare a fresh plan when necessary. The lease coordinates ProjectHub writers; close other editors or synchronizers during replacement.

Catalog publication uses `.phub-pending`. On conflict back up the marker and affected documents, compare them with the expected versions and restore a consistent state before retrying. Never discard an unexplained marker. Invalid schema, mismatched IDs or broken event sequences need repair from trusted records.
