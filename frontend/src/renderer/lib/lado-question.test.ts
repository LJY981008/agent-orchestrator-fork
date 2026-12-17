import { describe, expect, it } from "vitest";
import { splitLadoAskText, splitLadoQuestion } from "./lado-question";

describe("splitLadoQuestion", () => {
	it("takes the first line as the title and the lines up to Background as the body", () => {
		const note = "Which base should the part use?\nOptions:\n- main: rebase\n- dev: keep\nRecommendation: main\nBackground: the part forked from dev.\nMore detail.";
		expect(splitLadoQuestion(note)).toEqual({
			title: "Which base should the part use?",
			risky: false,
			body: "Options:\n- main: rebase\n- dev: keep\nRecommendation: main",
			background: "Background: the part forked from dev.\nMore detail.",
		});
	});

	it("reads the risk mark in either language and any case, and leaves it out of the title", () => {
		expect(splitLadoQuestion("[RISK] Apply the SQL to production?")).toMatchObject({ title: "Apply the SQL to production?", risky: true });
		expect(splitLadoQuestion("[위험] 운영 DB 에 SQL 을 적용할까요?")).toMatchObject({ title: "운영 DB 에 SQL 을 적용할까요?", risky: true });
		expect(splitLadoQuestion("Is [risk] here a mark?")).toMatchObject({ title: "Is [risk] here a mark?", risky: false });
	});

	it("trims the title, drops a trailing carriage return and keeps every other character", () => {
		const parts = splitLadoQuestion("  Keep the route?  \r\n선택지: A\r\n배경： 이유");
		expect(parts.title).toBe("Keep the route?");
		expect(parts.body).toBe("선택지: A\r");
		expect(parts.background).toBe("배경： 이유");
	});

	it("folds everything after the first line when there is no Background line", () => {
		expect(splitLadoQuestion("Retry the job?\nOptions: yes / no")).toEqual({ title: "Retry the job?", risky: false, body: "", background: "Options: yes / no" });
		expect(splitLadoQuestion("Retry the job?")).toEqual({ title: "Retry the job?", risky: false, body: "", background: "" });
	});
});

describe("splitLadoAskText", () => {
	it("folds the original command after a headline's blank line", () => {
		expect(splitLadoAskText("Check what changed\n\ngit status *.md | grep _x\n# done")).toEqual({
			title: "Check what changed",
			original: "git status *.md | grep _x\n# done",
		});
	});

	it("folds the whole of any other text of more than one line, its first line included", () => {
		expect(splitLadoAskText("echo a\necho b")).toEqual({ title: "echo a", original: "echo a\necho b" });
	});

	it("folds nothing for one line", () => {
		expect(splitLadoAskText("npm test")).toEqual({ title: "npm test", original: "" });
	});
});
