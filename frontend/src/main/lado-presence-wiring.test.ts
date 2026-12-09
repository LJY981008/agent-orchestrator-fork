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
});
