// LADO fork: part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4). In a run in
// parts whose plan requires a review, a read-only reviewer reads each part's
// changes as soon as its worker reports done, before LADO merges the part;
// the AO review of the integration's pull request then reads only the
// boundaries between the parts. The parts view shows each part's newest
// review, and the review item of the integration's verification lists every
// part's result and whether a part went in without the reviewer's approval.
//
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import type { LadoTaskPart, LadoVerifyCode, LadoVerifyItem, LadoVerifyItemDetails } from "./lado";

/** The newest review of a part, as GET /api/v1/lado/tasks/{taskId}/parts sends it. */
export type LadoPartReviewView = components["schemas"]["LadoPartReviewResponse"];

/**
 * A part review's state: starting while LADO starts the reviewer, running
 * while it reads, approved, changes_requested once its findings went to the
 * part's worker, handed_off once the integration worker fixes them, failed
 * once the reviewer used up its attempts, cancelled when the run ended or the
 * next attempt replaced it.
 */
export type LadoPartReviewState = LadoPartReviewView["state"];

/** One part's result in a review item's details. */
export type LadoPartReviewSummary = components["schemas"]["LadoVerifyPartReviewResponse"];

/** The confirm code of a run with a part merged without its reviewer's approval. */
export const LADO_PART_REVIEW_UNAPPROVED = "part_review_unapproved" satisfies LadoVerifyCode;

/** The part's newest review, if the daemon sent one. */
export function ladoPartReview(part: LadoTaskPart): LadoPartReviewView | undefined {
	return part.review;
}

/** Each part's result in a review item's details; empty for a run without parts. */
export function ladoReviewParts(details: LadoVerifyItemDetails): LadoPartReviewSummary[] {
	return details.parts ?? [];
}

/** Whether the review item is the boundary review of a run in parts. */
export function ladoReviewBoundary(details: LadoVerifyItemDetails): boolean {
	return details.boundary === true;
}

/** Whether an item asks the developer to confirm parts merged without their reviewer's approval. */
export function ladoPartReviewUnapproved(item: Pick<LadoVerifyItem, "code">): boolean {
	return item.code === LADO_PART_REVIEW_UNAPPROVED;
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
