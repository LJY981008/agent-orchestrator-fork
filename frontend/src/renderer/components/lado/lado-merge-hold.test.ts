import { describe, expect, it } from "vitest";
import { createFullAppI18n } from "../../i18n/all-messages";
import { APP_LOCALES } from "../../../shared/ui-locale";
import { ladoMergeHold } from "./lado-merge-hold";

describe("ladoMergeHold", () => {
	const ko = createFullAppI18n("ko").t;

	it("names a held run's state and reason, and nothing for a run that can merge", () => {
		expect(ladoMergeHold({ ready: false, state: "validating", reason: "base_overlap" }, ko)).toEqual({ label: "검증 중", detail: "base 이동", text: "검증 중 · base 이동" });
		expect(ladoMergeHold({ ready: true, state: "integration_pending" }, ko)).toBeUndefined();
		expect(ladoMergeHold(undefined, ko)).toBeUndefined();
	});

	it("has words for the verdict's own reasons in every language", () => {
		for (const locale of APP_LOCALES) {
			const t = createFullAppI18n(locale).t;
			for (const reason of ["db_change_pending", "merge_state_unreadable"]) {
				const detail = ladoMergeHold({ ready: false, state: "integrating", reason }, t)!.detail;
				expect(detail).not.toBe(reason);
				expect(detail).not.toContain("lado.reason");
			}
		}
	});
});
