import { afterEach, describe, expect, it, vi } from "vitest";
import { createFullAppI18n } from "../i18n/all-messages";
import { APP_LOCALES } from "../../shared/ui-locale";
import { apiClient } from "./api-client";
import { LadoApiError } from "./lado";
import {
	approveLadoRuleProposal,
	fetchLadoRuleProposals,
	ladoRuleCritiqueLensKeys,
	ladoRuleFilingKeys,
	ladoRuleIssueApproval,
	ladoRuleMeansKeys,
	ladoRuleProposalApproval,
	ladoRuleProposalImpact,
	ladoRuleProposalKindKeys,
	ladoRuleProposalPRLabel,
	ladoRuleProposalPRs,
	ladoRuleProposalRunReasonKey,
	ladoRuleProposalRunStateKeys,
	ladoRuleProposalSettingKeys,
	ladoRuleProposalSettingsOf,
	ladoRuleProposalSettingsOutOfRange,
	ladoRuleProposalStateKeys,
	ladoRuleProposalTriggerKeys,
	ladoRuleRefutedReasonKey,
	rejectLadoRuleProposal,
	requestLadoRuleProposalRun,
	sameLadoRuleProposalSettings,
	type LadoRuleProposal,
	type LadoRuleProposalSettingsState,
} from "./lado-rule-proposals";

const range = (min: number, max: number) => ({ min, max });
const settingsState: LadoRuleProposalSettingsState = {
	enabled: false,
	intervalHours: 168,
	windowDays: 60,
	maxCandidates: 3,
	maxInputKiB: 48,
	maxRunsPerDay: 5,
	retireAfterDays: 120,
	ranges: {
		intervalHours: range(24, 720),
		windowDays: range(7, 180),
		maxCandidates: range(1, 10),
		maxInputKiB: range(8, 128),
		maxRunsPerDay: range(1, 50),
		retireAfterDays: range(30, 365),
	},
};

const projectImpact = { projects: [{ id: "demo", name: "Demo" }], tasks: [] };
const globalImpact = {
	projects: [{ id: "demo", name: "Demo" }, { id: "other", name: "Other" }],
	tasks: [{ id: "lado-task-9", projectId: "other", title: "Other work", issueRef: "github:acme/other#9" }],
};

function proposal(fields: Partial<LadoRuleProposal> = {}): LadoRuleProposal {
	return {
		id: "rp-1",
		projectId: "demo",
		kind: "add",
		state: "pending",
		key: "no-console-log",
		scope: "project",
		scopeId: "demo",
		name: "No console.log",
		category: "code",
		instruction: "Remove console.log calls before you push.",
		enforcement: "prompt",
		role: "",
		ruledOut: [],
		needsRejudge: false,
		evidence: [
			{ kind: "review_comment", signalKey: "review:a#1", taskId: "t1", prUrl: "https://github.com/acme/demo/pull/3", excerpt: "drop the log" },
			{ kind: "review_comment", signalKey: "review:a#2", taskId: "t1", prUrl: "https://github.com/acme/demo/pull/3", excerpt: "and this one" },
			{ kind: "review_comment", signalKey: "review:b#1", taskId: "t2", prUrl: "https://github.com/acme/demo/pull/7", excerpt: "log again" },
		],
		critiques: [],
		relatedRules: [],
		createdAt: "2026-12-01T00:00:00Z",
		impactProject: projectImpact,
		impactGlobal: globalImpact,
		...fields,
	};
}

describe("LADO rule proposal helpers (issue #125)", () => {
	afterEach(() => vi.restoreAllMocks());

	it("reads the seven settings out of the daemon's answer and compares them", () => {
		const settings = ladoRuleProposalSettingsOf(settingsState);
		expect(settings).toEqual({
			enabled: false,
			intervalHours: 168,
			windowDays: 60,
			maxCandidates: 3,
			maxInputKiB: 48,
			maxRunsPerDay: 5,
			retireAfterDays: 120,
		});
		expect(sameLadoRuleProposalSettings(settings, { ...settings })).toBe(true);
		expect(sameLadoRuleProposalSettings(settings, { ...settings, enabled: true })).toBe(false);
		expect(sameLadoRuleProposalSettings(settings, { ...settings, windowDays: 61 })).toBe(false);
	});

	it("names the numeric settings outside their range, and whole numbers only", () => {
		const settings = ladoRuleProposalSettingsOf(settingsState);
		expect(ladoRuleProposalSettingsOutOfRange(settings, settingsState.ranges)).toEqual([]);
		expect(
			ladoRuleProposalSettingsOutOfRange(
				{ ...settings, intervalHours: 23, maxCandidates: 11, maxInputKiB: 8.5, windowDays: Number.NaN },
				settingsState.ranges,
			),
		).toEqual(["intervalHours", "windowDays", "maxCandidates", "maxInputKiB"]);
		expect(ladoRuleProposalSettingsOutOfRange({ ...settings, retireAfterDays: 365, maxRunsPerDay: 1 }, settingsState.ranges)).toEqual([]);
	});

	it("picks the impact of the chosen scope; a retire proposal has the global one", () => {
		expect(ladoRuleProposalImpact(proposal(), "project")).toBe(projectImpact);
		expect(ladoRuleProposalImpact(proposal(), "global")).toBe(globalImpact);
		expect(ladoRuleProposalImpact(proposal({ kind: "retire", impactProject: undefined }), "project")).toBe(globalImpact);
	});

	it("sends the scope and only the text fields the developer changed", () => {
		const base = proposal();
		expect(ladoRuleProposalApproval(base, { name: base.name, category: base.category, instruction: base.instruction, scope: "project" })).toEqual({
			scope: "project",
		});
		expect(
			ladoRuleProposalApproval(base, { name: "No debug logs", category: base.category, instruction: "Remove debug logs.", scope: "global" }),
		).toEqual({ scope: "global", name: "No debug logs", instruction: "Remove debug logs." });
		const retire = proposal({ kind: "retire" });
		expect(ladoRuleProposalApproval(retire, { name: "x", category: "y", instruction: "z", scope: "global" })).toEqual({ scope: "global" });
	});

	it("files an issue with the shown text, names only another project, and retries an interrupted filing", () => {
		const draft = { title: "Add a push gate", body: "Block git push.", links: [] };
		const issue = proposal({ kind: "issue", issueDraft: draft });
		const edit = { title: "Gate pushes", body: "Block git push.", projectId: "demo", repository: "" };
		expect(ladoRuleIssueApproval(issue, edit)).toEqual({ issue: { title: "Gate pushes", body: "Block git push." } });
		expect(ladoRuleIssueApproval(issue, { ...edit, projectId: "other", repository: "github:acme/web" })).toEqual({
			issue: { title: "Gate pushes", body: "Block git push.", projectId: "other", repository: "github:acme/web" },
		});
		const interrupted = proposal({ kind: "issue", state: "approved", filing: { state: "interrupted" } });
		expect(ladoRuleIssueApproval(interrupted, edit)).toEqual({ retry: true });
	});

	it("labels GitHub and GitLab pull requests and lists each cited one once", () => {
		expect(ladoRuleProposalPRLabel("https://github.com/acme/demo/pull/3")).toBe("acme/demo#3");
		expect(ladoRuleProposalPRLabel("https://gitlab.example.com/group/sub/project/-/merge_requests/12")).toBe("group/sub/project!12");
		expect(ladoRuleProposalPRLabel("not a url")).toBe("not a url");
		expect(ladoRuleProposalPRs(proposal())).toEqual(["https://github.com/acme/demo/pull/3", "https://github.com/acme/demo/pull/7"]);
	});

	it("words the run reasons and the refusals it knows, and leaves a critique's own reason", () => {
		expect(ladoRuleProposalRunReasonKey("too_few_prs")).toBe("lado.ruleProposals.run.reason.tooFewPrs");
		expect(ladoRuleProposalRunReasonKey("no_new_signals")).toBe("lado.ruleProposals.run.reason.noNewSignals");
		expect(ladoRuleProposalRunReasonKey("something_new")).toBeUndefined();
		expect(ladoRuleProposalRunReasonKey(undefined)).toBeUndefined();
		expect(ladoRuleRefutedReasonKey({ key: "k", name: "n", reason: "duplicate_key" })).toBe("lado.ruleProposals.refused.duplicateKey");
		expect(ladoRuleRefutedReasonKey({ key: "k", name: "n", lens: "checkable", reason: "duplicate_key" })).toBeUndefined();
	});

	it("has every label in every language", () => {
		const keys = [
			...Object.values(ladoRuleProposalStateKeys),
			...Object.values(ladoRuleCritiqueLensKeys),
			...Object.values(ladoRuleProposalKindKeys),
			...Object.values(ladoRuleMeansKeys),
			...Object.values(ladoRuleFilingKeys),
			...Object.values(ladoRuleProposalRunStateKeys),
			...Object.values(ladoRuleProposalTriggerKeys),
			...Object.values(ladoRuleProposalSettingKeys).flatMap((entry) => [entry.label, entry.hint]),
			...["too_few_prs", "no_new_signals", "agent_unsupported", "interrupted"].map((reason) => ladoRuleProposalRunReasonKey(reason)!),
			...["duplicate_key", "no_signals", "unknown_signal", "too_few_tasks", "invalid_text", "over_limit", "invalid_case", "means_unjustified", "instruction_failed", "quotes_correction"].map(
				(reason) => ladoRuleRefutedReasonKey({ key: "k", name: "n", reason })!,
			),
		];
		for (const locale of APP_LOCALES) {
			const t = createFullAppI18n(locale).t;
			for (const key of keys) {
				const text = t(key);
				expect(text, `${locale} ${key}`).not.toBe(key);
				expect(text, `${locale} ${key}`).not.toBe("");
			}
		}
	});
});

describe("LADO rule proposal calls (issue #125)", () => {
	afterEach(() => vi.restoreAllMocks());

	it("sends the list filter only when set", async () => {
		const get = vi.spyOn(apiClient, "GET").mockResolvedValue({ data: { proposals: [proposal()] }, error: undefined, response: new Response() } as never);
		await expect(fetchLadoRuleProposals()).resolves.toEqual([proposal()]);
		expect(get).toHaveBeenLastCalledWith("/api/v1/lado/rule-proposals", { params: { query: {} }, signal: undefined });
		await fetchLadoRuleProposals({ state: "pending", projectId: "demo" });
		expect(get).toHaveBeenLastCalledWith("/api/v1/lado/rule-proposals", { params: { query: { state: "pending", projectId: "demo" } }, signal: undefined });
	});

	it("approves, rejects and requests a run with the bodies the daemon reads", async () => {
		const post = vi.spyOn(apiClient, "POST").mockResolvedValue({ data: proposal(), error: undefined, response: new Response() } as never);
		await approveLadoRuleProposal("rp-1", { scope: "global", name: "Renamed" });
		expect(post).toHaveBeenLastCalledWith("/api/v1/lado/rule-proposals/{proposalId}/approve", {
			params: { path: { proposalId: "rp-1" } },
			body: { scope: "global", name: "Renamed" },
		});
		await rejectLadoRuleProposal("rp-1", "the linter checks it");
		expect(post).toHaveBeenLastCalledWith("/api/v1/lado/rule-proposals/{proposalId}/reject", {
			params: { path: { proposalId: "rp-1" } },
			body: { reason: "the linter checks it" },
		});
		await requestLadoRuleProposalRun("demo");
		expect(post).toHaveBeenLastCalledWith("/api/v1/lado/rule-proposals/runs", { body: { projectId: "demo" } });
	});

	it("keeps the daemon's code on a refusal", async () => {
		vi.spyOn(apiClient, "POST").mockResolvedValue({
			data: undefined,
			error: { code: "LADO_RULE_PROPOSAL_STALE", message: "The target rule changed since the proposal was made" },
			response: new Response(null, { status: 409 }),
		} as never);
		const error = await approveLadoRuleProposal("rp-1", { scope: "global" }).catch((reason: unknown) => reason);
		expect(error).toBeInstanceOf(LadoApiError);
		expect((error as LadoApiError).code).toBe("LADO_RULE_PROPOSAL_STALE");
	});
});
