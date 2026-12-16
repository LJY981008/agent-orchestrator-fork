# LADO 22. Repository harness split: the way of working moves to the project's LADO places, the repository loses it through a cleanup pull request

Date: 2026-12-16
Status: Accepted. Decided in issue #119, plan revision 2. Semantics in HARNESS §9 ("Project items") and §9.9; integration points in TDD §1.1, §1.2 and §9 ("As built for the repository harness split").

## Context

Step 7 ([ADR 0005](0005-local-harness-adoption.md)) adopts the computer's own setup into LADO and leaves what a repository tracks read-only (HARNESS §9.1, §9.5). A project registered with a harness of its own (workflow rules in a root `CLAUDE.md`, general reviewer and planner agents, hooks, chain runners, `model` and `effortLevel`) then had to be cleaned by hand, repository by repository, because that harness overlaps or contradicts LADO's rules and gates. Part of a repository's harness is still a fact of the project that colleagues and CI use (build commands, formatter hooks, domain skills) and must stay in git.

Since the first upstream sync (#130), upstream already has two project-scoped places: project instructions (#9912, `agentRules` and `orchestratorRules`, in every harness's worker and orchestrator prompts and in LADO's rules snapshot) and project connectors (`service/connectors`, `ProjectID`, in the project's Chat and terminal sessions). LADO's managed items were Global only: a binding could turn an item off for a project, but not make an item belong to one, nor solve two items of the same name.

## Decision

- **Three places to move to.** (plan decision 1) A settings key of `.claude/settings.json` and a `.claude/{skills,agents,commands}` entry become a LADO **project item**; a root `CLAUDE.md` or `AGENTS.md` becomes a block of the project's **instructions**; an `.mcp.json` server becomes a **project connector**. Each place already reaches only the project's sessions, so LADO adds one delivery path, the project item's.
- **Project item = `lado_setup_items.project_id`.** (plan decision 2) Empty is Global, as before; the live name is unique per `(tool, kind, name, project_id)`. Only Claude Code settings keys, skills, agents and commands can be project items. A project item's managed copy lives under `<state>/lado/harness/projects/<project id>/claude/`, with its keys in that folder's own `settings.json`, so the Global managed files never hold a project's value.
- **One rule for a name held twice.** (plan decision 3) In its project a project item replaces the Global item of the same tool, kind and name, as Claude Code puts project scope before user scope. The merged settings keys `hooks`, `permissions`, `env`, `enabledPlugins` and `extraKnownMarketplaces` keep both: both enter the effective setup, the snapshot and the conflicts, and the session's `settings.json` merges the default file's value, then the Global item, then the project item (arrays joined without repeats, objects key by key with the project winning, hooks event by event, then the login variables of `env`).
- **Instruction blocks.** (plan decision 4) Each moved file is one block `<!-- lado:repo-split <split id> <path> begin -->` … `end -->`, appended after the text already there, which stays byte for byte, to `agentRules`, `orchestratorRules` or both (both by default: the repository's file was read by every session in it). A revert removes only the blocks. AO's reviewer, which does not get `agentRules` upstream, gets the blocks in LADO's reviewer section.
- **Connectors are checked with AO's own rules before approval.** (plan decision 6) `service/connectors/lado_validate.go` (a LADO file in the upstream package) runs the package's `normalize` and key check across every project without writing. A server they refuse cannot move (`connector_unsupported`, `connector_key_taken`); a server with `${VAR}` values stays for the Connectors screen's import (`needs_connector_values`). When activation finds a check failing that passed at approval, only that connector is skipped with its reason and the rest activates, because the repository no longer holds the entries; the split's card names what was skipped and its original definition.
- **Nothing is created before the cleanup pull request merges.** (plan decision 7) The approval stores the moved content as blobs in the split record; a loop activates the split after the cleanup task completed: connectors (their ids recorded at once, a connector of the same key and project reused), then instruction blocks (skipped when the marker is there), then one transaction creating the items at version 1 and the audit event. The first two steps repeat safely, so a failure retries at the next round. The approval's proof covers activation; the confirmation says the entries turn on after the merge.
- **Issues carry no content.** (plan decision 15) The cleanup and revert issues name paths, keys, sha256s, versions and the base commit only. A revert puts an unchanged entry back from `git show <base commit>:<path>` and a changed one from a local file (`<state>/lado/repo-splits/<split id>/revert/<n>`, 0600) the issue names by path and sha256. Changed content enters the repository through the revert's commit, so it passes the same secret check as the classification, or the revert is refused with `LADO_SETUP_SPLIT_REVERT_SECRET`.
- **The task source column stays.** (plan decision 16) `lado_tasks.source` would need a table rebuild to take a new value, so the split record holds `task_id` and `revert_task_id`. The issue language comes as an input of `CreateFromSetupSplit`, read by the daemon's adapter from the response language (#116).
- **Migration Down.** (plan decision 18) It ends live project items (`deleted_at`) before it drops `project_id`, so they never become Global and reach every project; then it drops the split tables and restores the old unique index. Blocks and connectors live outside the database and stay.

The other decisions of the plan (the classification table, reading the remote default branch, the plan hash, the precondition order, the OS, the split states, the entry point) are in HARNESS §9.9.

## Boundaries with other issues

- **#138** refuses an agent's change of a LADO mode project's instructions on the HTTP routes (`LADO_INSTRUCTIONS_REQUIRE_USER`). A split writes its blocks by calling `project.Service.SetInstructions` from inside the daemon, which those routes do not guard. A future guard on the service method itself must let LADO's internal call through.
- **#140** settled how adoption, Connectors, agent MCP (#9816) and skill sharing (#9043) relate, and leaves connectors outside the rules snapshot. The project connectors a split creates are outside it too: changing one does not send approved tasks to Review required.
- **#139** moved LADO code to `internal/errors`; the new files use it.

## Alternatives

- **Project instructions and MCP servers as LADO project items** (plan revision 1). Rejected after #130: upstream already delivers both per project to every harness, and the rules snapshot already pins the instructions; a second path would deliver them twice and need its own Codex handling.
- **A binding that turns a Global item on only in one project.** It cannot hold two items of one name, so a project could not differ from the Global value of `model` or a reviewer agent.
- **Create the items at approval, turned off until the merge.** Every resolution, delivery and snapshot path would have to know an "approved but off" item; creating nothing until the merge keeps them unchanged.
- **Agent MCP (#9816) for servers.** It edits the user's global CLI configuration and has no project scope.
- **Block the whole activation when one connector fails.** The repository no longer holds the entries once the cleanup merged; holding back every item and block for one server is worse than skipping it with a visible reason.

## Consequences

- A project's sessions get what moved only after the cleanup pull request merged and the next round ran (at most a minute). A run that started from the new base in that gap gets neither copy; a queued approved task goes to Review required because the activation changes the snapshot's setup and AO rules hashes.
- Moved instructions reach every harness's sessions of the project, not only the tool that read the file; the dialog says so.
- `SetInstructions` has no compare-and-set: a form saved from before an activation can drop a block. The split's view reports `instructionsMissing`; putting the block back is left open.
- Moved skills and agents leave the project's repository listing of #29 and load from the session's Claude Code home as user scope.
