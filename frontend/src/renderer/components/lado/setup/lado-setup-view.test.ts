import { describe, expect, it } from "vitest";
import { APP_LOCALES } from "../../../../shared/ui-locale";
import { createFullAppI18n } from "../../../i18n/all-messages";
import { CLAUDE_DIR, CLAUDE_JSON, CODEX_HOME, setupEntry } from "../../../test/lado-setup-fixtures";
import { ladoSetupEntryKey, ladoSetupStatusText } from "./lado-setup-view";

const none = { managed: new Set<string>(), globalOff: new Set<string>() };

// Issue #187: a LADO worker gets a lean home, so an entry in the tool's own
// folder reaches it only once adopted, and auto memory never does.
describe("ladoSetupStatusText", () => {
	const skill = setupEntry({ tool: "claude-code", kind: "skill", name: "notes", status: "adoptable", path: `${CLAUDE_DIR}/skills/notes` });
	const memory = setupEntry({
		tool: "claude-code",
		kind: "app_state",
		name: "projects/-work-app/memory/MEMORY.md",
		status: "never",
		reason: "auto_memory",
		path: `${CLAUDE_DIR}/projects/-work-app/memory/MEMORY.md`,
	});

	it("says an adoptable entry stays out of LADO workers until adopted", () => {
		expect(ladoSetupStatusText(createFullAppI18n("en").t, skill, none)).toBe(
			"Adoptable · Unless adopted, it does not reach LADO workers.",
		);
		expect(ladoSetupStatusText(createFullAppI18n("ko").t, skill, none)).toBe("채택 가능 · 채택하지 않으면 LADO 워커에게 가지 않습니다.");
	});

	it("says the same for a connector in ~/.claude.json", () => {
		const connector = setupEntry({
			tool: "claude-code",
			kind: "mcp_server",
			name: "docs",
			status: "adoptable",
			location: "claude_json",
			path: `${CLAUDE_JSON}#mcpServers.docs`,
		});
		expect(ladoSetupStatusText(createFullAppI18n("en").t, connector, none)).toBe(
			"Adoptable · Unless adopted, it does not reach LADO workers.",
		);
	});

	// Codex has no lean home and a project's files reach workers through the
	// workspace, so their adoptable entries keep the bare state.
	it("leaves Codex and project entries without the lean-home note", () => {
		const en = createFullAppI18n("en").t;
		const codex = setupEntry({ tool: "codex", kind: "skill", name: "notes", status: "adoptable", path: `${CODEX_HOME}/skills/notes` });
		const project = setupEntry({
			tool: "claude-code",
			kind: "skill",
			name: "notes",
			status: "adoptable",
			location: "project",
			path: "/work/app/.claude/skills/notes",
		});
		expect(ladoSetupStatusText(en, codex, none)).toBe("Adoptable");
		expect(ladoSetupStatusText(en, project, none)).toBe("Adoptable");
	});

	it("keeps the already-managed reason for an adoptable entry LADO holds", () => {
		const managed = { managed: new Set([ladoSetupEntryKey(skill)]), globalOff: new Set<string>() };
		const en = createFullAppI18n("en").t;
		const text = ladoSetupStatusText(en, skill, managed);
		expect(text.startsWith(`${en("lado.setup.status.notAdoptable")} · `)).toBe(true);
		expect(text).not.toContain(en("lado.setup.reason.notAdoptedStaysOut"));
	});

	it("tells why auto memory never reaches LADO workers", () => {
		expect(ladoSetupStatusText(createFullAppI18n("en").t, memory, none)).toBe(
			"Never adopted · LADO workers do not read auto memory. Move project facts to the project knowledge notes.",
		);
	});

	it("has both lines in every locale", () => {
		for (const locale of APP_LOCALES) {
			const t = createFullAppI18n(locale).t;
			for (const entry of [skill, memory]) {
				const text = ladoSetupStatusText(t, entry, none);
				expect(text, `${locale} ${entry.name}`).toContain(" · ");
				expect(text, `${locale} ${entry.name}`).not.toMatch(/lado\./);
			}
		}
	});
});
