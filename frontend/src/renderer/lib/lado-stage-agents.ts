// LADO fork: the model and effort of each LADO stage's workers (issue #103).
// Eight stages: the plan worker and its review run before an approval; the
// execution worker, its part reviewer (#106), the integration worker, the
// boundary review of the integration's pull request (#106) and the resolve
// worker run what the approval fixed; and the completion judge (issue #122)
// checks a run's done report against its plan; it runs the plan harness and
// inherits the review's value. A global value per stage is the default, a
// project's value overrides it; a stage with neither follows what it
// inherits (the plan stage's or the execution stage's final value, else the
// project orchestrator's or worker's model), and the boundary review with
// neither leaves AO's reviewer its own default. A value names its harness; a
// stage that runs another skips it. A PUT replaces the whole scope: a stage
// left out follows the default.
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";

export type LadoStageAgent = components["schemas"]["LadoStageAgentResponse"];

// The part_review and boundary_review stages and the reviewer source (#106)
// widen the generated types here until the API's schema names them; the
// integration step of #106 regenerates the schema and goes back to it.
type SchemaStageResolved = components["schemas"]["LadoStageResolvedResponse"];
type SchemaProjectStageAgent = components["schemas"]["LadoProjectStageAgentResponse"];
/** A stage the daemon resolves a model and effort for. */
export type LadoStage = SchemaProjectStageAgent["stage"] | "part_review" | "boundary_review";
/** Where a stage's value comes from; reviewer is AO's reviewer default of the boundary review. */
export type LadoStageSource = SchemaStageResolved["source"] | "reviewer";
export type LadoStageResolved = Omit<SchemaStageResolved, "source"> & { source: LadoStageSource };
export type LadoStageAgentsByStage = components["schemas"]["LadoStageAgentsByStage"] & {
	/** The part reviewer that reads a part's changes once its worker reports done. */
	part_review?: LadoStageAgent;
	/** AO's reviewer of the integration's pull request, which reads the boundaries between parts. */
	boundary_review?: LadoStageAgent;
};
export type LadoStageAgents = Omit<components["schemas"]["LadoStageAgentsResponse"], "stages"> & { stages: LadoStageAgentsByStage };
export type LadoProjectStageAgent = Omit<SchemaProjectStageAgent, "stage" | "effective"> & {
	stage: LadoStage;
	effective: LadoStageResolved;
};
export type LadoProjectStageAgents = Omit<components["schemas"]["LadoProjectStageAgentsResponse"], "stages"> & {
	stages: LadoProjectStageAgent[];
};
export type LadoStageHarness = LadoStageAgent["harness"];

/** The stages in the order the daemon lists them. */
export const LADO_STAGES: readonly LadoStage[] = ["plan", "critic", "execution", "part_review", "integration", "boundary_review", "resolve", "completion"];
/** The stages that run before an approval; changing them never touches one. */
export const LADO_PLAN_STAGES: readonly LadoStage[] = ["plan", "critic"];
/** The stages an approval fixes; changing them sends approved, waiting tasks back for review. */
export const LADO_EXECUTION_STAGES: readonly LadoStage[] = ["execution", "part_review", "integration", "boundary_review", "resolve"];
/** The completion judge (issue #122): no approval fixes it, so a change applies from the next judge. */
export const LADO_JUDGE_STAGES: readonly LadoStage[] = ["completion"];
/** The harnesses a stage value may name. */
export const LADO_STAGE_HARNESSES: readonly LadoStageHarness[] = ["claude-code", "codex"];
/** The message key of each stage's name, for the settings card and a refused value's error. */
export const ladoStageLabelKeys = {
	plan: "lado.stageAgents.stage.plan",
	critic: "lado.stageAgents.stage.critic",
	execution: "lado.stageAgents.stage.execution",
	part_review: "lado.stageAgents.stage.partReview",
	integration: "lado.stageAgents.stage.integration",
	boundary_review: "lado.stageAgents.stage.boundaryReview",
	resolve: "lado.stageAgents.stage.resolve",
	completion: "lado.stageAgents.stage.completion",
} as const satisfies Record<LadoStage, MessageKey>;

/** Every stage-agent view, the global one and each project's, under one root. */
export const ladoStageAgentsQueryRoot = ["lado", "stage-agents"] as const;
/** The global values without a project. */
export const ladoStageAgentsQueryKey = (projectId?: string) => ["lado", "stage-agents", projectId ?? ""] as const;

/** The global value of each stage; a missing stage follows the default. */
export async function fetchLadoStageAgents(): Promise<LadoStageAgents> {
	const { data, error } = await apiClient.GET("/api/v1/lado/stage-agents");
	if (error) throw ladoError(error, "Could not load the stage models");
	return data;
}

/** Each stage of a project: its value, the global one, which applies and what runs. */
export async function fetchLadoProjectStageAgents(projectId: string): Promise<LadoProjectStageAgents> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/stage-agents", {
		params: { path: { projectId } },
	});
	if (error) throw ladoError(error, "Could not load the project's stage models");
	return data;
}

/** Replaces the global values. */
export async function updateLadoStageAgents(stages: LadoStageAgentsByStage): Promise<LadoStageAgents> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/stage-agents", { body: { stages } });
	if (error) throw ladoError(error, "Could not save the stage models");
	return data;
}

/** Replaces the project's values. */
export async function updateLadoProjectStageAgents(projectId: string, stages: LadoStageAgentsByStage): Promise<LadoProjectStageAgents> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/projects/{projectId}/stage-agents", {
		params: { path: { projectId } },
		body: { stages },
	});
	if (error) throw ladoError(error, "Could not save the project's stage models");
	return data;
}

/** The project's own values of a view, as a PUT sends them back. */
export function ladoProjectStageValues(view: LadoProjectStageAgents): LadoStageAgentsByStage {
	const stages: LadoStageAgentsByStage = {};
	for (const row of view.stages) {
		if (row.project) stages[row.stage] = row.project;
	}
	return stages;
}

/** The values with one stage set, or cleared to follow the default. */
export function ladoWithStageValue(
	stages: LadoStageAgentsByStage,
	stage: LadoStage,
	value: LadoStageAgent | undefined,
): LadoStageAgentsByStage {
	const next: LadoStageAgentsByStage = {};
	for (const name of LADO_STAGES) {
		const current = name === stage ? value : stages[name];
		if (current) next[name] = { harness: current.harness, model: current.model, effort: current.effort };
	}
	return next;
}

/** Whether two scopes hold the same values. */
export function ladoSameStageValues(a: LadoStageAgentsByStage, b: LadoStageAgentsByStage): boolean {
	return LADO_STAGES.every((stage) => {
		const left = a[stage];
		const right = b[stage];
		if (!left || !right) return !left && !right;
		return left.harness === right.harness && left.model === right.model && left.effort === right.effort;
	});
}
