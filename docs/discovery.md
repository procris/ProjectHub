# Discovery, search and return to work

Use the existing catalog. **/** edits a live query, **Enter** accepts it, **Esc** cancels the edit and **W** opens evidence. From a result, Enter opens the project. **F** retains stage and Attention filters. Choose **Stack and text filters** for guided fields, comma-separated tags and **Ctrl+V** version presets. Apply with **Ctrl+S**. Clear a conflicting stage first. Invalid edits show a position and retain the last valid result until corrected or cancelled.

## Query rules

Plain text searches the joined project ID, title, next step and tags as one case-insensitive substring. In a mixed query, free words form one phrase in order. Quote a literal containing a colon. URLs and drive paths can remain literal. Inside quotes use `\"` and `\\`. Terms combine with AND. Repeat only `tag:`. Archived projects appear with explicit archived selection.

| Example | Interpretation |
|---|---|
| `lang:py tag:api tag:internal` | Python evidence and both project tags |
| `lang:java framework:springboot version:3.2.x` | Java and Boot in one module, stable 3.2 series |
| `dep:org.springframework.boot/spring-boot-starter-web version:3.2.5` | Exact dependency coordinate and version |
| `dep:@scope/ui repo:web` | Direct npm package in the repository with that ID or unambiguous exact title |
| `framework:spring-boot version:unknown` | Present but unresolved, constrained or conflicting |
| `text:"token rotation" stage:active` | Approved text in an active project |

Language aliases: `py`, `js`, `ts`, `golang`. Framework aliases include `springboot`, `"spring boot"`, `nextjs` and `next.js`. Stage codes: `idea`, `research`, `active`, `maintenance`, `paused`, `archived`. Choose one framework or dependency before specifying a version. Use stable numeric triplets, `3.x`, `3.2.x` or `unknown`. A prerelease or snapshot is visible on a presence search. An unrelated dependency at 3.2.5 cannot satisfy a Boot version predicate. A project may appear once in results and also have unresolved sibling modules. Starter hints are separate user assertions.

## What is inspected

Evidence comes from local working files, including untracked files. A manifest defines a module boundary. Sources include Python, Java, Kotlin, JS, TS and Go. ProjectHub runs no build scripts, package managers or Git processes for stack extraction.

- Python: `pyproject.toml` project dependencies, simple Poetry tables and `requirements*.txt`. Exact pins and Django, Flask and FastAPI identities are supported. Includes, remote dependencies and arbitrary Python code are never followed.
- Maven: POMs, local property references and up to 16 local parent levels. An applicable Boot parent or a direct starter counts. Imported Boot BOMs supply management evidence. Profiles, cycles and inaccessible parents can prevent resolution. No remote inheritance.
- Gradle: literal Groovy/Kotlin plugin and dependency forms, simple `gradle.properties` references and plugin aliases from `gradle/libs.versions.toml`. Unapplied plugins are management only. Computed expressions and custom DSLs can be unknown or undetected.
- npm: direct dependencies and dev dependencies, React, Vue, Next.js and Angular core. A matching module-local package-lock v2/v3 direct record can resolve compatible exact, wildcard, caret and tilde declarations. Peer and indirect entries do not establish direct use. Unsupported lock formats produce diagnostics.

**R** rechecks membership and hashes, including edits that preserve modification time. The in-memory index reuses parsed observations by module inputs and supporting files. **X → Rebuild index** discards the cache. Neither search nor opening a result records a visit. No persistent index is required. Expect a cold scan per CLI invocation.

Default limits: four workers, depth 32, 50,000 entries per tree, 4 MiB per manifest, 16 MiB per lock, 8 MiB per document, 100 PDF pages and a 64 MiB input budget per tree. Set positive integer `PHUB_WORKERS`, `PHUB_DEPTH`, `PHUB_ENTRIES`, `PHUB_MANIFEST_BYTES`, `PHUB_LOCK_BYTES`, `PHUB_DOCUMENT_BYTES`, `PHUB_PDF_PAGES` and `PHUB_SCAN_BYTES` up to twice their defaults. Reduce scope or split large trees when limits are reported. Hidden, vendor, generated, virtual environment, credential-like and nonportable paths are excluded. Local `.gitignore` supports slash patterns, ordinary wildcards, `**`, directory rules and negation within traversed directories. Unsupported rules can stop that subtree. There is no global Git ignore configuration lookup. Conservative Unicode restrictions inherited from transfer still apply.

## Local document privacy

Add a local file, directory or Obsidian note resource. Under **S → Document permissions**, highlight the resource and review the resolved location and limits. **Enter** immediately toggles search access. Grant only the directory you intend to search. A vault note grants that note alone. Links and URL resources grant nothing. Permission is bound to the machine, project, resource and resolved location. Revoke using the same menu. After moving a resource, revoke the outdated grant and approve the new location. Refresh after external edits.

Search covers UTF-8 `.md`, `.markdown`, `.txt` and simple text PDFs. Whitespace is folded within paragraphs or a page. **W → Enter** shows the local excerpt and locator. **O** opens the resource normally; use the displayed line or page to navigate. No snippets are saved or sent to agents. Avoid putting private text in shell history.

The bounded PDF reader handles explicit page objects and plain or Flate-compressed text streams with literal or hexadecimal text operands. It does not interpret actions, run OCR, decrypt documents or implement a full font engine. Object streams, custom encodings, complex layouts and unsupported filters may prevent extraction. Verify important hits in the original document.

## Discovery and recovery

Configure `work=/absolute/path` in **S → Machine roots**. Choose **X → Discover projects**, enter root IDs, depth and optional comma-separated exclusions, then **Ctrl+S**. **Inspect scan** shows all candidates and diagnostics. No candidate starts selected. Enter configures a candidate. Use the same new project ID or **Ctrl+G** to group or attach; **Ctrl+D** excludes it. Review stage, tags, title and repository IDs. **Ctrl+S** marks the selection with ✓. **End → Enter** opens **Add projects**, listing only the selected paths grouped by project. Confirm explicitly.

Every selected path appears in **Repositories**. Git repositories retain their detected local branch. Standalone manifest folders use `unversioned: true` with an empty branch. ProjectHub indexes their stack and skips Git inspection and release tracking. After initializing Git yourself, edit the repository and enter its local branch to enable Git inspection. Nested repositories are separate; detached worktrees cannot be registered. Discovery never initializes Git or configures remotes.

For a folder imported as a directory resource by an earlier version, open **g 2 → Enter → R** and save with **Ctrl+S**. The original resource stays in place to preserve existing links.

On conflict, check the operation ID and completed/pending groups. Retry unchanged choices for the same operation or rescan after restart. Previously registered roots appear with their owners. Resolve conflicting catalog edits before confirming again. Existing project metadata is retained on attachment.

## Return to work

Use **U** in the catalog or Overview. The suggestion threshold defaults to 14 days. Change it in **X → Resume threshold**; zero disables suggestions. A paused project can show a hint immediately. Activity comes from recorded events and commits. The dated recent window is 14 days; it makes no assumption about the last visit. Missing activity remains unknown.

The summary keeps a written next step and urgent work visible together. Otherwise it suggests an action, prioritizing uncertain effects, incomplete releases, overdue work, in-progress tasks and upstream reviews. Select an entry to open its actual record, or **Show all** for a longer section. Esc returns through the summary. Commands, releases and adoption keep their existing approvals.

## CLI

See the [examples](../README.md). Repeat `--root` or `--exclude` for discovery. Use `--depth N` to narrow the scan. Omit `--json` for readable output. Schema 1 distinguishes results, unresolved candidates and unavailable coverage. For the new commands only, exit 0 means complete (including no matches), 1 means partial coverage or outstanding import findings, and 2 means invalid request or fatal error. Pending recovery blocks previews. Open the normal application to reconcile it before retrying.
