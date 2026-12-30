// @vitest-environment node
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

// LADO fork (#130): the daemon's exact-origin guard refuses Electron net.fetch,
// which sends browser metadata (Sec-Fetch-Site) without an Origin. The presence
// confirmations (plan and integration approval, rule and setup changes) read
// and sign through the daemon, so main must hand them Node's fetch.
describe("LADO presence wiring in main", () => {
	it("calls the daemon with Node fetch, not Electron net.fetch", () => {
		const main = readFileSync(path.join(__dirname, "..", "main.ts"), "utf8");
		const start = main.indexOf("registerLadoPresenceIpc({");
		expect(start).toBeGreaterThan(-1);
		const block = main.slice(start, main.indexOf("});", start));
		expect(block).toMatch(/fetch: \(url, init\) => fetch\(url, init\)/);
		expect(block).not.toContain("net.fetch(");
	});

	// LADO fork (#196): the renderer reaches the automatic approval settings'
	// confirmation through preload, which passes only the project, whether it
	// is off and the extra commands, and the renderer's bridge fallbacks name
	// the same method so it exists outside the desktop app too.
	it("wires the automatic approval settings channel through preload and the bridge fallbacks", () => {
		const preload = readFileSync(path.join(__dirname, "..", "preload.ts"), "utf8");
		const start = preload.indexOf("changeRoutineSettings: (settings: LadoPresenceRoutineSettingsRequest) =>");
		expect(start).toBeGreaterThan(-1);
		const block = preload.slice(start, preload.indexOf("satisfies LadoPresenceRoutineSettingsRequest", start));
		expect(block).toContain("ipcRenderer.invoke(LADO_PRESENCE_CHANGE_ROUTINE_SETTINGS_CHANNEL, {");
		expect(block.match(/^\s+(\w+):/gm)?.map((field) => field.trim())).toEqual(["projectId:", "disabled:", "extraCommands:"]);
		for (const file of ["renderer/lib/bridge.ts", "renderer/test/setup.ts"]) {
			const source = readFileSync(path.join(__dirname, "..", file), "utf8");
			expect(source, file).toContain("changeRoutineSettings: async () => null,");
		}
	});

	// LADO fork (#253): the connector access change and the Slack draft
	// approval reach main through preload with only their request fields, and
	// the bridge fallbacks name both methods.
	it("wires the connector access and Slack draft channels through preload and the bridge fallbacks", () => {
		const preload = readFileSync(path.join(__dirname, "..", "preload.ts"), "utf8");
		const access = preload.indexOf("changeConnectorAccess: (request: LadoPresenceConnectorAccessRequest) =>");
		expect(access).toBeGreaterThan(-1);
		const accessBlock = preload.slice(access, preload.indexOf("satisfies LadoPresenceConnectorAccessRequest", access));
		expect(accessBlock).toContain("ipcRenderer.invoke(LADO_PRESENCE_CHANGE_CONNECTOR_ACCESS_CHANNEL, {");
		expect(accessBlock.match(/^\t{5}(\w+):/gm)?.map((field) => field.trim())).toEqual(["connectorId:", "receivers:", "channels:"]);
		const draft = preload.indexOf("approveSlackDraft: (request: LadoPresenceSlackDraftRequest) =>");
		expect(draft).toBeGreaterThan(-1);
		const draftBlock = preload.slice(draft, preload.indexOf("satisfies LadoPresenceSlackDraftRequest", draft));
		expect(draftBlock).toContain("ipcRenderer.invoke(LADO_PRESENCE_APPROVE_SLACK_DRAFT_CHANNEL, {");
		expect(draftBlock.match(/^\s+(\w+):/gm)?.map((field) => field.trim())).toEqual(["draftId:", "sha256:"]);
		for (const file of ["renderer/lib/bridge.ts", "renderer/test/setup.ts", "../e2e/support/fake-bridge.ts"]) {
			const source = readFileSync(path.join(__dirname, "..", file), "utf8");
			expect(source, file).toContain("changeConnectorAccess: async () => null,");
			expect(source, file).toContain("approveSlackDraft: async () => null,");
		}
	});

	// LADO fork (#282): allowing a send reaches main through preload with only
	// the permit and its sha256, and every bridge fallback names the method.
	it("wires the send permit channel through preload and the bridge fallbacks", () => {
		const preload = readFileSync(path.join(__dirname, "..", "preload.ts"), "utf8");
		const permit = preload.indexOf("approveSendPermit: (request: LadoPresenceSendPermitRequest) =>");
		expect(permit).toBeGreaterThan(-1);
		const block = preload.slice(permit, preload.indexOf("satisfies LadoPresenceSendPermitRequest", permit));
		expect(block).toContain("ipcRenderer.invoke(LADO_PRESENCE_APPROVE_SEND_PERMIT_CHANNEL, {");
		expect(block.match(/^\s+(\w+):/gm)?.map((field) => field.trim())).toEqual(["permitId:", "sha256:"]);
		for (const file of ["renderer/lib/bridge.ts", "renderer/test/setup.ts", "../e2e/support/fake-bridge.ts"]) {
			const source = readFileSync(path.join(__dirname, "..", file), "utf8");
			expect(source, file).toContain("approveSendPermit: async () => null,");
		}
	});
});
