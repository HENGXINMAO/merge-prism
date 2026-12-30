# Merge Prism

**Can two clean merge orders ship different files?** Give Merge Prism two to four committed branches from parallel coding agents. It rehearses every order with Git, groups the clean outcomes by final tree ID, and shows what changes between groups.

The CLI emits JSON for a coordinator or CI job. A standalone HTML report lets a reviewer filter by starting branch, inspect a conflict, compare file trees and export a particular order. No checkout, account or model required.

![Three branches, six orders, two conflicts and a clean result with a different tools.list](preview.png)

## Try a real three-branch history

Use Go 1.22+ and a recent Git with `--attr-source`, `merge-tree --write-tree` and `commit-tree` on PATH. Tested with Git 2.56.0 on Windows. No third-party Go modules.

```sh
git clone https://github.com/HENGXINMAO/merge-prism.git
cd merge-prism
go build .
./merge-prism -demo -html review.html > routes.json
```

Use `.\merge-prism.exe` in PowerShell. Open `review.html` in a browser. Pick **Order 01** to see a collision in `policy.txt`, then **Order 04** to see a different clean result.

The demo builds a disposable repository with real commits. Router changes the policy from local to fast. Metrics builds on Router, switches to balanced and appends a tool name. Search independently chooses balanced and appends a different tool name. The committed attributes select Git's built-in union merge driver for `tools.list`.

| Order | Result |
| --- | --- |
| Router → Search → Metrics | Conflict at Search |
| Router → Metrics → Search | A · metrics before search |
| Search → Router → Metrics | Conflict at Router |
| Search → Metrics → Router | B · search before metrics |
| Metrics → Router → Search | A · metrics before search |
| Metrics → Search → Router | A · metrics before search |

Four orders merge cleanly. They yield **two** distinct file trees. If the first tool in a list wins a tie, the difference could affect runtime behavior.

## Check your branches

```sh
./merge-prism -repo ../project -base main -html run.html agent/router agent/search agent/metrics > run.json
```

Put flags before refs and choose a new HTML filename. Use simple local names such as `origin/main`, full refs or commit IDs. The default base is HEAD in the selected repository. Tips and base must be distinct commits. The program does not fetch. Commit the work you want compared first.

- `-patch` adds up to 16 KiB of diff text per alternative tree. Off by default for your own refs. The synthetic demo always includes it.
- `-check` enables the status codes below. Without it, a completed analysis exits 0 even if every order conflicts.
- **Export order** saves the pinned base, pinned input commits and the selected steps as JSON. It does not apply a merge. Check those IDs against the latest refs before acting on an old report.

| Status | Meaning with `-check` |
| --- | --- |
| 0 | Every order merges to the same tree |
| 1 | Some orders conflict, all clean orders agree |
| 2 | Bad input, Git error, timeout or output error |
| 3 | Every order conflicts |
| 4 | At least two distinct clean results, possibly also conflicts |

### Reading the result

`routes[].steps` records `merged`, `included` (the branch is already an ancestor), `conflict` or `skipped` after a conflict. A Git-reported conflict can have no path list. An unexpected Git error aborts the analysis. Only clean orders have a final `tree`.

The first clean result in input permutation order is tree A, a comparison baseline with no priority. Each `comparisons` entry lists up to 100 differing paths against A, the full count and any requested patch preview. The IDs describe Git trees, including modes and submodule pointers. Temporary objects disappear after the run, so their IDs may not resolve in your repository.

## How the rehearsal works

1. Resolve input refs once. Create a new bare repository with the same object format and point its alternate object directory at the source. All new objects go to the temporary repository.
2. For each next tip, check ancestry. Run [Git merge-tree](https://git-scm.com/docs/git-merge-tree) against the current synthetic head, taking attributes from that head. Stop this path on a conflict.
3. Use [Git commit-tree](https://git-scm.com/docs/git-commit-tree) with both parents for intermediate successes, modeling a chain of non-fast-forward merge commits. Later steps can see stacked work through ancestry. Only identical **ordered prefixes** share computation. Equal file trees can still have different ancestors.
4. Compare clean final trees with `diff-tree`. The four-tip limit bounds the search to 24 orders and at most 64 attempted prefixes. Analysis times out after five minutes.

## Verification and scope

```sh
go test -count=1 ./...
go vet ./...
```

The tests compare all six simulated orders step by step with actual `git merge --no-ff` in throwaway worktrees. They check a dirty source repository byte for byte, including the index and object database. An independent synthetic test exercises all 32,768 ways the 15 three-tip prefixes can be marked as conflicts.

- Use trusted full local repositories with available objects and related histories. Shallow repositories, revision expressions and non-UTF-8 paths in the report are unsupported. Ref arguments use a restricted ASCII alphabet. Prefer full commit IDs when branches are moving.
- The simulation uses Git defaults, committed attributes and an isolated configuration. Custom merge drivers, local attribute overrides, squash, rebase, working-tree changes, hooks and hosted merge queues can yield different results.
- A clean tree says nothing about type safety, integration tests or the intended behavior of the combined code. No project code or CI suite runs during simulation.
- Reports contain branch names, paths and object IDs. Patches can include private source. Keep reports outside the source tree and review them before sharing.

Inspired by public requests for [parallel agent integration](https://github.com/anthropics/claude-code/issues/115474) and [team review tooling](https://github.com/eshanized/M31A/issues/338).

[MIT license](LICENSE)
