import { describe, expect, it } from "vitest";
import { type ConversationActivity, isAutoContextClear, isContextClear } from "./conversation";

function reset(detail: Record<string, unknown>): ConversationActivity {
	return {
		kind: "activity",
		id: "reset-1",
		sequence: 1,
		revision: 0,
		activityKind: "system",
		status: "completed",
		summary: "Context reset",
		detail: { event: "context.reset", ...detail },
		createdAt: "2026-12-17T10:00:00Z",
	};
}

// LADO fork (#186): an automatic clear keeps reason user_clear and adds
// trigger auto, so the divider and the /clear fold treat it as a clear.
describe("isAutoContextClear", () => {
	it("is a clear whose trigger is auto", () => {
		const auto = reset({ reason: "user_clear", trigger: "auto" });
		expect(isContextClear(auto)).toBe(true);
		expect(isAutoContextClear(auto)).toBe(true);
	});

	it("is not a manual clear or another reset", () => {
		expect(isAutoContextClear(reset({ reason: "user_clear" }))).toBe(false);
		expect(isAutoContextClear(reset({ reason: "user_clear", trigger: "user" }))).toBe(false);
		expect(isAutoContextClear(reset({ trigger: "auto" }))).toBe(false);
	});
});
