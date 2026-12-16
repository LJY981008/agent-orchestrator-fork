import { createHmac } from "node:crypto";
import { describe, expect, it, vi } from "vitest";
import {
	installLadoDesktopOrigin,
	LADO_DESKTOP_HEADER,
	LADO_DESKTOP_URL_FILTER,
	type LadoDesktopOriginDeps,
	type LadoDesktopRequest,
	ladoDesktopKey,
	ladoDesktopRequestHeaders,
	signLadoDesktop,
} from "./lado-desktop-origin";

// The fixed vector backend/internal/service/ladopresence/desktop_test.go
// checks too: both sides must compute the same header.
const TOKEN = "desktop-token-from-the-app";
const VECTOR_PATH = "/api/v1/sessions/ao-7/conversation/messages";
const VECTOR_EXPIRES = 1792486860;
const VECTOR_HEADER = "v1.AAAAAAAAAAAAAAAAAAAAAA.1792486860.F1fniuTwe1h1v9D6Fg6XCJEGuMYnA2VfcrnAeQjhkNI";
const NOW_MS = Date.UTC(2026, 9, 20, 9, 0, 0);
const PORT = 3001;
const MAIN_FRAME = { processId: 4, routingId: 1 };

function deps(over: Partial<LadoDesktopOriginDeps> = {}): LadoDesktopOriginDeps {
	return {
		webContents: { id: 7, mainFrame: MAIN_FRAME },
		token: () => TOKEN,
		daemonPort: () => PORT,
		now: () => NOW_MS,
		// 16 zero bytes: the nonce AAAAAAAAAAAAAAAAAAAAAA.
		randomBytes: (size) => new Uint8Array(size),
		...over,
	};
}

function request(over: Partial<LadoDesktopRequest> = {}): LadoDesktopRequest {
	return {
		url: `http://127.0.0.1:${PORT}${VECTOR_PATH}`,
		method: "POST",
		webContentsId: 7,
		frame: { ...MAIN_FRAME },
		requestHeaders: { "Content-Type": "application/json" },
		...over,
	};
}

describe("LADO desktop origin", () => {
	it("derives its key from the token under its own label", () => {
		expect(ladoDesktopKey(TOKEN).equals(createHmac("sha256", TOKEN).update("lado-desktop-v1").digest())).toBe(true);
		expect(ladoDesktopKey(TOKEN).equals(createHmac("sha256", TOKEN).update("lado-presence-v1").digest())).toBe(false);
	});

	it("computes the fixed vector the daemon checks", () => {
		expect(signLadoDesktop(ladoDesktopKey(TOKEN), "POST", VECTOR_PATH, "AAAAAAAAAAAAAAAAAAAAAA", VECTOR_EXPIRES)).toBe(VECTOR_HEADER);
		expect(Math.floor(NOW_MS / 1000) + 60).toBe(VECTOR_EXPIRES);
		expect(ladoDesktopRequestHeaders(request(), deps())).toEqual({ "Content-Type": "application/json", [LADO_DESKTOP_HEADER]: VECTOR_HEADER });
	});

	it("signs the main frame's state-changing requests to the daemon", () => {
		for (const method of ["POST", "PUT", "PATCH", "DELETE", "post"]) {
			const headers = ladoDesktopRequestHeaders(request({ method }), deps());
			expect(headers?.[LADO_DESKTOP_HEADER], method).toMatch(new RegExp(`^v1\\.AAAAAAAAAAAAAAAAAAAAAA\\.${VECTOR_EXPIRES}\\.`));
		}
		for (const host of ["localhost", "[::1]"]) {
			expect(ladoDesktopRequestHeaders(request({ url: `http://${host}:${PORT}${VECTOR_PATH}` }), deps())).not.toBeNull();
		}
		// The path is signed without its query.
		const withQuery = ladoDesktopRequestHeaders(request({ url: `http://127.0.0.1:${PORT}${VECTOR_PATH}?x=1` }), deps());
		expect(withQuery?.[LADO_DESKTOP_HEADER]).toBe(VECTOR_HEADER);
	});

	it("signs nothing else", () => {
		const cases: [string, Partial<LadoDesktopRequest>, Partial<LadoDesktopOriginDeps>][] = [
			["GET", { method: "GET" }, {}],
			["OPTIONS", { method: "OPTIONS" }, {}],
			["HEAD", { method: "HEAD" }, {}],
			["sub frame (agent page)", { frame: { processId: 9, routingId: 3 } }, {}],
			["same process, other frame", { frame: { processId: 4, routingId: 2 } }, {}],
			["no frame", { frame: null }, {}],
			["other webContents", { webContentsId: 8 }, {}],
			["no webContents", { webContentsId: undefined }, {}],
			["other port", { url: `http://127.0.0.1:4000${VECTOR_PATH}` }, {}],
			["no port", { url: `http://127.0.0.1${VECTOR_PATH}` }, {}],
			["other host", { url: `http://192.168.0.2:${PORT}${VECTOR_PATH}` }, {}],
			["https", { url: `https://127.0.0.1:${PORT}${VECTOR_PATH}` }, {}],
			["no token", {}, { token: () => "" }],
			["daemon not ready", {}, { daemonPort: () => null }],
		];
		for (const [name, req, over] of cases) {
			expect(ladoDesktopRequestHeaders(request(req), deps(over)), name).toBeNull();
		}
	});

	it("replaces a header of the same name the renderer set", () => {
		const headers = ladoDesktopRequestHeaders(request({ requestHeaders: { "x-lado-desktop": "v1.forged", "X-LADO-DESKTOP": "v1.forged", Accept: "*/*" } }), deps());
		expect(headers).toEqual({ Accept: "*/*", [LADO_DESKTOP_HEADER]: VECTOR_HEADER });
	});

	it("installs on the daemon's loopback addresses and always calls back", () => {
		let listener: ((details: LadoDesktopRequest, callback: (r: { requestHeaders: Record<string, string> }) => void) => void) | undefined;
		let filter: { urls: string[] } | undefined;
		const onBeforeSendHeaders = vi.fn((f: { urls: string[] }, l: typeof listener) => {
			filter = f;
			listener = l;
		});
		const token = vi.fn(() => TOKEN);
		const base = deps({ token });
		installLadoDesktopOrigin({ ...base, webContents: { ...base.webContents, session: { webRequest: { onBeforeSendHeaders } } } });
		expect(filter).toEqual(LADO_DESKTOP_URL_FILTER);
		if (!listener) throw new Error("no listener installed");

		const signed = vi.fn();
		listener(request(), signed);
		expect(signed).toHaveBeenCalledTimes(1);
		expect(signed.mock.calls[0][0].requestHeaders[LADO_DESKTOP_HEADER]).toBe(VECTOR_HEADER);

		const unsigned = vi.fn();
		const get = request({ method: "GET" });
		listener(get, unsigned);
		expect(unsigned).toHaveBeenCalledTimes(1);
		expect(unsigned.mock.calls[0][0]).toEqual({ requestHeaders: get.requestHeaders });

		// A signer that throws still sends the request with its own headers.
		token.mockImplementation(() => {
			throw new Error("token gone");
		});
		const failed = vi.fn();
		const post = request();
		listener(post, failed);
		expect(failed).toHaveBeenCalledTimes(1);
		expect(failed.mock.calls[0][0]).toEqual({ requestHeaders: post.requestHeaders });

		const badUrl = vi.fn();
		listener(request({ url: "not a url" }), badUrl);
		expect(badUrl).toHaveBeenCalledTimes(1);
	});
});
