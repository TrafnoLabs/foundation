# Fragment files

Several threads build at once, and every one of them used to append to the same shared files, so nearly every pull request conflicted with the one merged before it. Since 2026-11-27 (the user's decision) those files are **generated** from directories of small **fragment** files, and nobody edits them by hand.

| Generated file | Fragments |
|---|---|
| `CLAUDE.md` | `documentation/claude-md/` |
| `documentation/BuildHistory.md` | `documentation/build-history/` |
| `documentation/Index.md` | `documentation/index/` |
| `documentation/plans/Index.md` | `documentation/plans/index/` |
| `documentation/plans/Backlog.md` | `documentation/plans/backlog/` |
| `documentation/ServiceRules.md` | `documentation/rules/services/` |
| `documentation/PlatformRules.md` | `documentation/rules/platform/` |
| `documentation/AccessRules.md` | `documentation/rules/access/` |
| `documentation/TenantRules.md` | `documentation/rules/tenants/` |
| `documentation/AIRules.md` | `documentation/rules/ai/` |
| `documentation/LiveRules.md` | `documentation/rules/live/` |
| `documentation/UIRules.md` | `documentation/rules/ui/` |
| `documentation/AppRules.md` | `documentation/rules/apps/` |
| `documentation/RecordRules.md` | `documentation/rules/records/` |
| `documentation/ConnectorRules.md` | `documentation/rules/connectors/` |
| `documentation/OperationsRules.md` | `documentation/rules/operations/` |
| `documentation/FrontendRules.md` | `documentation/rules/frontend/` |
| `documentation/MessagingRules.md` | `documentation/rules/messaging/` |
| `documentation/ContentRules.md` | `documentation/rules/content/` |
| `documentation/BusinessRules.md` | `documentation/rules/business/` |
| `documentation/GameRules.md` | `documentation/rules/games/` |

`scripts/docs-index.conf` lists them; `scripts/docs-index.sh` builds them. A generated file is its directory's `*.md` files, sorted by name, joined by a blank line (a single newline between two table rows or two list items), after a comment saying it is generated.

## Rules

- **Never edit a generated file** in a feature pull request, and never commit one you regenerated. The *docs-index* GitHub Action regenerates them on `main` and on each release branch after every merge, and fails a pull request that changes one (unless it changes `scripts/docs-index.*` too). In a merge between release branches, keep the target branch's generated files (forge's `documentation/ReleaseBranches.md`).
- **Add your own fragment** for what you built: a build-history entry, a plan's row, a backlog item, a rule (*Where a rule goes*, below), a row of the documentation index.
- **Name it `NNNN-<slug>.md`**. Existing fragments are numbered in steps of 10. To add at the end, take a number above the last one in the directory (after `2030-…`, use `2040-<your-slice>.md`); to add between two fragments, take a number between theirs (`0475-…`). Two branches that pick the same number with different slugs do not conflict; they sort by slug. Keep a trailing fragment such as `9990-…` last.
- **Change your own fragment in place**: a plan's status is its own row's fragment, so update that row rather than adding a row that supersedes it. Change another thread's fragment only to correct it.
- Each paragraph, heading, table row and top-level list item is its own fragment. In `rules/`, add to a long paragraph (*Extension points*, *Access and tenancy*, …) by a new fragment numbered just after it (`0185-<feature>.md`) rather than by appending to the paragraph's own file.
- To read a whole file as it will be after your change, run `scripts/docs-index.sh` and read it, then `git checkout` the generated files before committing (or just read the fragments).
- To turn another shared file into fragments: `scripts/docs-split.py sections|blocks <file> <dir>`, add the line to `scripts/docs-index.conf`, run `scripts/docs-index.sh`, and commit all three in one pull request.

## Where a rule goes

`CLAUDE.md` is loaded by every session that has this repository, whatever it works on, so it is kept short (about 10 KB since 2026-12-29; it had grown to 280 KB). The rules of each part are in a file of their own, which a session reads when its work touches that part; the table at the top of `CLAUDE.md` says which.

- **A rule about one feature or one part of the code** goes in that part's directory, `documentation/rules/<topic>/`, as one paragraph that starts with the feature's name in bold and names its document. This is nearly every rule. Links in it are relative to `documentation/`, where the generated file is.
- **`documentation/claude-md/`** takes only what nearly every session needs, or what does harm if a session working on something else misses it, in a line or two; the detail goes in the topic's directory.
- **How a feature works** goes in its own document, not in a rule: a rule says what to do or never to do, and points there.
- **A new topic** gets a directory, a line in `scripts/docs-index.conf`, a row in the table (`documentation/claude-md/0026-…`) and one in `documentation/index/`. Never pull a rules file into `CLAUDE.md` with an `@` import, which would load it every time.

## Code: registration from a feature's own file

The same rule holds for code. A new backend feature wires itself from its own file in `backend/features/wiring/` (see `CLAUDE.md` › *Wiring a feature from its own file*) instead of appending to the lists in `serve.go`, `connectorImpls`, apps/tools' `everything()` or forge's devtools catalog. Where a shared list cannot be avoided, add one line in sorted order, never at the end.
