package workbench

import "time"

// DefaultStarterPrompts returns Mobius's built-in reusable engineering prompt
// library, seeded once on first launch so users can invoke, customize, or
// delete them directly from Customizations -> Prompts.
func DefaultStarterPrompts() []SavedPrompt {
	seedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return []SavedPrompt{
		{
			ID:     "prm_builtin_plan",
			Title:  "Architecture & Implementation Plan",
			RoleID: "architect",
			Content: `Before editing any files, produce a concise implementation blueprint for this request:
1. Restate the goal, explicit constraints, and acceptance criteria in 3–5 bullet points.
2. Inspect the relevant packages/modules in the repo and list exact files to create or modify.
3. Break the work into small, ordered phases with clear module boundaries and verification steps.
4. Call out edge cases, breaking changes, concurrency/security risks, and complexity (Low/Medium/High).
5. Stop and wait for my confirmation before writing any code.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_feature",
			Title:  "Guided Feature Build",
			RoleID: "software_engineer",
			Content: `Build this feature following a structured, codebase-first workflow:
1. Explore existing conventions, data flow, and tests around the target area before proposing changes.
2. Surface any ambiguous requirements or edge cases briefly, then outline the minimal design.
3. Implement in cohesive, minimal edits matching local style — avoid unrelated refactors.
4. Add targeted unit tests for core behavior and failure paths.
5. Run the workspace build, linter, and test suite to verify everything passes cleanly, then summarize changed files and results.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_local_review",
			Title:  "Local Diff & Pre-Commit Review",
			RoleID: "code_review",
			Content: `Review all current uncommitted changes in this workspace:
1. Inspect git status and the full diff (reading surrounding context in modified files, not just diff hunks).
2. Focus on high-confidence issues: logic bugs, race conditions, security flaws, broken error handling, regressions, and missing tests.
3. Group findings by severity (Blocker, High, Medium, Nit) with exact file:line citations, failure scenarios, and concise fixes.
4. Skip subjective style nitpicks unless they create real maintenance risk, and end with a clear ship/hold verdict.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_pr_review",
			Title:  "Pull Request Deep Review",
			RoleID: "code_review",
			Content: `Perform a thorough end-to-end review of the target pull request or branch diff:
1. Summarize what the change does and verify whether the diff matches its stated scope.
2. Audit correctness, backwards compatibility, concurrency/race safety, resource cleanup, and API contracts.
3. Check test quality — flag missing edge-case coverage, brittle timing assertions, or weakened checks.
4. Report verified findings grouped by Blocker / High / Medium / Nit with concrete reproduction or fix snippets.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_security",
			Title:  "Security & Trust-Boundary Audit",
			RoleID: "security_auditor",
			Content: `Audit this repository (or the specified path) across its primary security surfaces:
1. Secrets & credentials: check for hardcoded keys, unredacted logs/errors, or unsafe storage permissions.
2. Filesystem & subprocess boundaries: check path traversal, symlink following, shell/command injection, and unbounded reads/writes.
3. Input & prompt boundaries: check untrusted external data handling, XSS/SQLi/escaping, and privilege scoping.
4. Report only concrete, verifiable findings ranked Critical / High / Medium with exact file:line paths, exploit mechanics, and minimal patches.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_silent_failures",
			Title:  "Silent Failure & Error Path Hunt",
			RoleID: "code_review",
			Content: `Scan the target code for silent failures and hidden error paths:
1. Swallowed errors: ignored return values, empty catch/recover blocks, or discarded cleanup errors.
2. Masking fallbacks: defaults (empty slices, nil, zero values) that hide upstream failures and make debugging harder.
3. Lost context: errors returned without wrapping context, missing async/goroutine error propagation, or silent timeouts.
4. List each finding with file:line, why the failure would go unnoticed in production, and the cleanest fix.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_build_fix",
			Title:  "Incremental Build & Type Fix",
			RoleID: "software_engineer",
			Content: `Detect this project's build and typecheck commands and fix all compile/type errors incrementally:
1. Run the build/typecheck command and group errors by file, prioritizing foundational types/imports first.
2. Fix one root cause at a time using the smallest safe edit — do not rewrite unrelated logic.
3. Re-run the build after each fix to confirm the error count strictly decreases.
4. Pause and ask me before proceeding if a fix introduces new errors, fails after 3 attempts, or requires an architectural change.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_coverage",
			Title:  "Test Coverage Gap Filler",
			RoleID: "test_engineer",
			Content: `Measure test coverage in this workspace and close the highest-value gaps:
1. Detect and run the project's native coverage command, then rank core source files with the weakest coverage.
2. Identify untested critical branches: error paths, boundary inputs, nil/empty states, and concurrency behavior.
3. Add clean, isolated unit tests matching the repo's existing test conventions (no flaky sleeps or external network calls).
4. Re-run tests (with race detection if supported) and report before/after coverage.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_refactor_clean",
			Title:  "Safe Dead-Code Cleanup",
			RoleID: "refactor_engineer",
			Content: `Find and safely remove unused code without risking regressions:
1. Establish a green test baseline first.
2. Locate unused functions, exports, types, or dead files (using project tools or cross-repo search) and classify each as Safe, Caution (possible reflection/dynamic use), or Keep.
3. Remove only Safe items in small steps, re-running build and tests after each batch.
4. Immediately revert any removal that breaks a check, and summarize everything removed vs intentionally kept.`,
			UpdatedAt: seedTime,
		},
		{
			ID:     "prm_builtin_docs_sync",
			Title:  "Docs & README Sync",
			RoleID: "docs_engineer",
			Content: `Synchronize project documentation directly from source-of-truth files:
1. Inspect build scripts (Makefile / package.json / pyproject.toml), CLI flags, .env.example, and public entrypoints.
2. Identify stale commands, missing options, outdated directory layouts, or undocumented environment variables in README and docs/.
3. Update the docs concisely to match the real code — never invent flags, endpoints, or behavior that do not exist.
4. Summarize every doc correction made and the source file that backed it.`,
			UpdatedAt: seedTime,
		},
	}
}
