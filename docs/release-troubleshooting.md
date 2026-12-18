# Checking a release when the repository is unavailable

Start with **2 → H**. Match the repository, component, target, version, SHA and release time. A configured stream or an open campaign alone does not establish that a release was recorded. Check the original event ID and whether it was voided. **Do not record another release to repair a comparison.**

1. Press **Ctrl+R**. Select the affected stream in Releases and press **D**. From repository details use **Ctrl+D**; **D** there retains its existing unlink confirmation.
2. Compare the repository ID, branch ref, escaped configured path, machine root, candidate, failed component and last scanned working tree. A quoted diagnostic displays escape sequences. For instance, `service\\ API` in a quoted diagnostic represents one literal backslash before a space. Markdown stores a path, not a shell command. A backslash can be a valid filename character. Verify the actual name, trailing whitespace, case and Unicode before changing anything.
3. Check the same path under the user and mount namespace running ProjectHub. A terminal outside a sandbox or container may see different directories. A removable volume can be unmounted. For `root://dev/service`, check **M** for the local `dev` mapping. Use **E** to edit the repository if the recorded path itself changed. Review before saving. A missing child, dangling link, denied traversal and link outside the root require different repairs. Never create an empty replacement repository or bypass containment.
4. Press **R** in diagnostics to recheck. Verify the original event ID, event count and branch comparison. The configured local branch belongs to the repository editor. It is never a directory suffix. Missing branches and unavailable commits require a Git check, even when the path resolves.
5. **C** copies a redacted diagnostic. Review before sharing. Local details may include private paths. Do not send raw workspace files, prompts or credentials.

Go's `filepath.EvalSymlinks` can return an OS path error with operation `lstat`. Typing `lstat` at a Bash prompt tests shell command lookup. ProjectHub uses filesystem APIs for this check. Manual recording does not invoke a release script or deploy anything.

## If the manual form is still open

Use **Ctrl+D** for diagnosis or **Ctrl+R** to refresh and reselect the stream. **Ctrl+G** inserts the tracked tip only when that is the commit you intend to record. After repair verify the target, version, SHA, comment and time. **Ctrl+S** prepares a fresh preview. A changed project, mapping or branch tip can invalidate confirmation. The draft keeps the original SHA. Confirm again only after comparing the full values.

For a write error, inspect the ProjectHub workspace, its permissions and available storage. The managed destination is `projects/<project>/releases/<event>.md`. If acknowledgement was interrupted, first check History. A retry of the same fact reuses its existing ID. A new timestamp may describe a different fact. If history conflicts, resolve the evidence before recording anything else.
