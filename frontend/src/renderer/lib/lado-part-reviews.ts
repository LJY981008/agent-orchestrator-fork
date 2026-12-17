// LADO fork: part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4). In a run in
// parts whose plan requires a review, a read-only reviewer reads each part's
// changes as soon as its worker reports done, before LADO merges the part;
// the AO review of the integration's pull request then reads only the
// boundaries between the parts. The parts view shows each part's newest
// review, and the review item of the integration's verification lists every
// part's result and whether a part went in without the reviewer's approval.
//
// The types below follow the contract of #106's plan and widen the generated
// ones until the API's schema names them; the integration step of #106
// regenerates the schema and goes back to it.
import type { TFunction } from "i18next";
import type { MessageKey } from "../i18n/messages";
import type { LadoTaskPart, LadoVerifyItem, LadoVerifyItemDetails } from "./lado";

/**
 * A part review's state: starting while LADO starts the reviewer, running
 * while it reads, approved, changes_requested once its findings went to the
 * part's worker, handed_off once the integration worker fixes them, failed
 * once the reviewer used up its attempts, cancelled when the run ended or the
 * next attempt replaced it.
 */
export type LadoPartReviewState = "starting" | "running" | "approved" | "changes_requested" | "handed_off" | "failed" | "cancelled";

/** The newest review of a part, as GET /api/v1/lado/tasks/{taskId}/parts sends it. */
export type LadoPartReviewView = {
	state: LadoPartReviewState;
	round: number;
	attempt: number;
	harness: string;
	model: string;
	effort: string;
	partDoneAt?: string;
	startedAt?: string;
	submittedAt?: string;
	/** From the part's done report to the reviewer's verdict. */
	waitMs?: number;
	/** From the reviewer's start to its verdict. */
	reviewMs?: number;
	inputTokens: number;
	outputTokens: number;
	costNanos?: number;
	findings?: string;
	reviewerSessionId?: string;
};

/** A part with its review, once the daemon sends one. */
export type LadoTaskPartWithReview = LadoTaskPart & { review?: LadoPartReviewView; reviewRounds?: number };

/** One part's result in a review item's details. */
export type LadoPartReviewSummary = { part: string; round: number; state: string; model?: string; effort?: string };

/** The review item's details with the parts' results and the boundary mark. */
export type LadoReviewItemDetails = LadoVerifyItemDetails & { parts?: LadoPartReviewSummary[]; boundary?: boolean };

/** The confirm code of a run with a part merged without its reviewer's approval. */
export const LADO_PART_REVIEW_UNAPPROVED = "part_review_unapproved";

/** The part's newest review, if the daemon sent one. */
export function ladoPartReview(part: LadoTaskPart): LadoPartReviewView | undefined {
	return (part as LadoTaskPartWithReview).review;
}

/** Each part's result in a review item's details; empty for a run without parts. */
export function ladoReviewParts(details: LadoVerifyItemDetails): LadoPartReviewSummary[] {
	const parts = (details as LadoReviewItemDetails).parts;
	if (!Array.isArray(parts)) return [];
	return parts.filter((part) => part && typeof part.part === "string" && typeof part.state === "string");
}

/** Whether the review item is the boundary review of a run in parts. */
export function ladoReviewBoundary(details: LadoVerifyItemDetails): boolean {
	return (details as LadoReviewItemDetails).boundary === true;
}

/** Whether an item asks the developer to confirm parts merged without their reviewer's approval. */
export function ladoPartReviewUnapproved(item: Pick<LadoVerifyItem, "code">): boolean {
	return (item.code as string | undefined) === LADO_PART_REVIEW_UNAPPROVED;
}

/** The parts a review item names that went in without their reviewer's approval. */
export function ladoUnapprovedParts(details: LadoVerifyItemDetails): LadoPartReviewSummary[] {
	return ladoReviewParts(details).filter((part) => part.state === "handed_off" || part.state === "failed");
}

const stateKeys = {
	starting: "lado.partReview.state.starting",
	running: "lado.partReview.state.running",
	approved: "lado.partReview.state.approved",
	changes_requested: "lado.partReview.state.changesRequested",
	handed_off: "lado.partReview.state.handedOff",
	failed: "lado.partReview.state.failed",
	cancelled: "lado.partReview.state.cancelled",
} as const satisfies Record<LadoPartReviewState, MessageKey>;

/** A part review's state in words; a state from a newer daemon shows as sent. */
export function ladoPartReviewStateText(t: TFunction, state: string): string {
	return Object.hasOwn(stateKeys, state) ? t(stateKeys[state as LadoPartReviewState]) : state;
}
