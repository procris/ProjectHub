# ProjectHub v0.7 · Owner acceptance

Status pending. Record HEAD, OS, terminal, screen size, locale and any reproducible issue. Use a disposable home, local repos, fake OpenCode and a loopback SSH test account. Use only disposable local bare remotes for push tests. Never use a production endpoint.

## Recheck the eleven findings

- [ ] **1. Persistent hints.** Add a first resource. The header still offers N. Add another without leaving Overview. Repeat for repositories and tasks.
- [ ] **2. Focus.** Try Alt+1 through Alt+5 and g then a digit, Tab, Shift+Tab and clicking titles. Verify the fifth block at 80×24 and 120×36. Plain 4 still opens Agent.
- [ ] **3. Git.** Open a clean repo with commits. Verify release tracking off and clean worktree independently. Stage a file, edit it again and add a new untracked file. Expect three nonzero counters. Turn on release tracking and inspect the baseline prompt.
- [ ] **4. Agent.** From tab 4 open a task and cancel. Then start a task-free test session in the second repo. Confirm its working directory and return to the same selection.
- [ ] **5. Copy.** Drag across Russian text, a commit, a multiline command output and a dialog. Paste into a scratch editor. Verify no row opened and normal click still works.
- [ ] **6. Choices.** Set stage, priority, release tracking, criterion and executor with arrows. Press Esc after a tentative change. Previous input remains.
- [ ] **7. Markdown.** Paste several screens of content. Navigate to the bottom and resize. The cursor stays visible. Cancel, reopen, apply and save separately.
- [ ] **8. Commands.** Choose Bash script. Confirm process, repo, bash and a relative script path. Run a harmless script that prints cwd and arguments. Repeat with a custom subdirectory. Manually change arguments, then edit title and verify no loss.
- [ ] **9. Backlog.md.** Open X → Import. Confirm the explanation covers the source folder and separate destination. Cancel without creating files.
- [ ] **10. Env.** Add two endpoints. Check a test identity deliberately. Test a denied key and a changed host key. Confirm no remote command executes, no release is recorded and old success expires on user change.
- [ ] **11. Commits.** Open L and repo details. Commit subjects remain readable. Copy the full SHA and compare it with the original commit.

## Planned features

- [ ] Create “Update library X to version Y” with no project. Add criteria, reminder and priority. Restart and reopen it.
- [ ] Search `framework:spring-boot version:3.x`. Select three projects. Hide one with a filter. Confirm the hidden count, review the targets, switch grid/list and reorder.
- [ ] Create tasks only. Check one child per project, no process and no automatic parent completion. Retry without duplicates.
- [ ] Run a new batch with a fake agent. Interrupt the second project. Reopen, reconcile the uncertain attempt and verify the first is never repeated and the third waits.
- [ ] Repeat with push git and local bare remotes. Inspect local and remote approvals, commit IDs, bumps and outstanding release state.
- [ ] Repeat critical flows with the Russian pack, NO_COLOR, keyboard-only navigation, mouse and terminal resize.

## Issue log

| HEAD and environment | Scenario | Steps | Expected | Observed | Retest |
|---|---|---|---|---|---|
| Pending | | | | | |

Distinguish native platform checks from cross-builds. Keep untested scenarios open. Prioritize data loss, wrong targets, duplicate effects and unintended process launches.
