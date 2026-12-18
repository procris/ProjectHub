# ProjectHub v0.8 · Owner acceptance

**Pending.** Record revision, OS, terminal version, OpenCode version and UI language. Use the existing Fedora entry for read-only inspection. Use two disposable projects, a local fixture commit, fake OpenCode and a harmless test profile for all write and launch checks. Do not approve a push or deploy anything.

## Fedora 44

- [ ] Compare the existing release ID, version, SHA and event count in History with the stream and campaign. Record whether a manual event actually exists.
- [ ] Compare the repository ID, branch ref, escaped path and mapping in Overview and Releases. Use **2 → D**, review the first failing component and compare with the same user and mount namespace. Follow [troubleshooting](release-troubleshooting.md).
- [ ] Review any proposed correction before saving. Refresh and verify that the same release is compared with no new event. If still blocked, capture **C** redacted diagnostics and whether the error preceded confirmation. Identify whether the failing path belongs to the repository or ProjectHub home.
- [ ] On a disposable repository, use **2 → R**. Enter a test version. Use **Ctrl+G** only for the actual tracked tip. **Ctrl+S** must show the exact SHA and target. Confirm, restart and verify one matching record.
- [ ] Move a temporary mapped repository and retry. Repair the mapping from the draft. Check that the timestamp, comment, SHA and target survive and that drift requires a new review.

## Keyboard commands

- [ ] Check A and highlight B. Type **Ctrl+E**, **c**, **Tab**, **t**, **Right**, **Enter**. Verify `reate`, `project`, `ask` appear as hints. Only B gets a draft. Esc restores the catalog.
- [ ] Compare `create project` with N in an empty catalog. Open `?` during partial input. Test filtering, cancellation and insertion without execution.
- [ ] Check quoted Cyrillic, both sizes, `NO_COLOR`, both packs, the editor's Ctrl+E and the existing palette shortcuts.
- [ ] Use both [command examples](commands.md#interactive-commands). Insert project title from the browser. Confirm on B and verify a single editable task, including its body, only on B.
- [ ] Test a separate terminal with fake OpenCode in a directory with spaces. Verify multiline argv, cwd, continued input in ProjectHub, writer exclusion and actual exit history. Try an unsupported mode, a missing terminal and a failed launch.
- [ ] Assign `^GP` to push git and `^GA` to another command. Restart. Type a search hiding both. Ctrl+G should show both. Compare arrows and Enter with holding Ctrl through G then P. Stop at preview.
- [ ] Check invalid suffix, duplicate assignment, clearing, previous search and row restoration, Esc twice, blur and Ctrl+G in Releases.
- [ ] Repeat in Russian. Check ordinary task handoff, v0.7 batches, mouse drag, Env and command editing.

| Environment | Step | Expected | Observed | Retest |
|---|---|---|---|---|
| Fedora 44 | Original entry | Same event, comparison restored | Pending | Pending |
| Linux desktop | Separate window | One fake session | Pending | Pending |
| macOS Terminal | Separate window | One fake session | Pending | Pending |
| Windows console | Separate console | One fake session | Pending | Pending |
