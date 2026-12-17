// LADO fork (#192): the renderer's approval headline against the daemon's.
// backend/internal/domain/lado_approval_headline_test.go reads the same
// fixture, so a case both sides pass gives the same headline in the chat's
// approval card (here) and in the Ask list's question (the daemon).
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { createFullAppI18n } from "../i18n/all-messages";
import { type LadoApprovalHeadline, ladoApprovalHeadlineOf, ladoApprovalHeadlineText } from "./lado-approval-headline";

interface FixtureCase {
	name: string;
	summary: string;
	detail: Record<string, unknown> | null;
	want: LadoApprovalHeadline;
	original: string;
}

const fixturePath = resolve(process.cwd(), "../backend/internal/domain/testdata/lado_approval_headline_cases.json");
const cases = JSON.parse(readFileSync(fixturePath, "utf8")) as FixtureCase[];

// The kind labels of LadoApprovalHeadlineText in the Go domain package.
const goLabels: Record<string, { ko: string; en: string }> = {
	command: { ko: "명령 실행", en: "Run" },
	edit: { ko: "파일 변경", en: "Edit" },
	read: { ko: "파일 읽기", en: "Read" },
	fetch: { ko: "웹 가져오기", en: "Fetch" },
	mcp: { ko: "MCP 도구", en: "MCP" },
};

describe("ladoApprovalHeadlineOf against the Go fixture", () => {
	it("reads the whole fixture", () => {
		expect(cases.length).toBeGreaterThanOrEqual(13);
	});

	it.each(cases.map((c) => [c.name, c] as const))("%s", (_name, c) => {
		expect(ladoApprovalHeadlineOf(c.summary, c.detail ?? undefined)).toEqual(c.want);
	});

	it("words each headline the way the daemon does", () => {
		const ko = createFullAppI18n("ko").t;
		const en = createFullAppI18n("en").t;
		for (const c of cases) {
			const headline = ladoApprovalHeadlineOf(c.summary, c.detail ?? undefined);
			let wantKo = "";
			let wantEn = "";
			if (headline.source === "reason" || headline.source === "purpose") {
				wantKo = wantEn = headline.purpose;
			} else if (headline.source === "derived") {
				const label = goLabels[headline.kind];
				if (label) {
					wantKo = `${label.ko}: ${headline.target}`;
					wantEn = `${label.en}: ${headline.target}`;
				}
			}
			expect(ladoApprovalHeadlineText(ko, headline), c.name).toBe(wantKo);
			expect(ladoApprovalHeadlineText(en, headline), c.name).toBe(wantEn);
		}
	});
});
