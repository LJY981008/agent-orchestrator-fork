// LADO fork (#143): the desktop origin proof. Main signs every state-changing
// request the app's own window (the shell's main frame) sends to the daemon,
// with no confirmation, so the daemon can tell a person at the app from any
// other local process: LADO's gate lets a person's message to a LADO worker,
// or a person's answer to its approval or input request, through only with
// this proof (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md,
// amended for #143).
//
// The header is added at the network layer, in onBeforeSendHeaders, so the
// renderer never holds the key and every way it calls the daemon is covered.
// Agent pages framed in the chat are sub frames and are never signed, nor
// are other webContents, such as the Browser panel's.
//
// The key is HMAC-SHA256(desktop token, "lado-desktop-v1"), apart from the
// presence key, derived in memory and never leaving main. The body is not
// signed: onBeforeSendHeaders does not see it. The proof binds the method,
// the path, a one-time nonce and an expiry 60 s ahead, and the daemon accepts
// each nonce once. backend/internal/service/ladopresence/desktop.go verifies
// it, and both sides test the same fixed vector.
//
// Electron keeps one onBeforeSendHeaders listener per session: this is the
// shell session's (browser-identity.ts sets the Browser panel partitions'
// own). Another listener on the shell session would replace this one, and
// the app's input to LADO workers would then be refused.
import { createHmac, randomBytes as cryptoRandomBytes } from "node:crypto";

export const LADO_DESKTOP_HEADER = "X-LADO-Desktop";

// Separates the desktop origin key from the desktop token and from the
// presence key, and starts every signed message.
const KEY_LABEL = "lado-desktop-v1";
// The daemon accepts a proof that expires at most 120 s ahead.
const PROOF_LIFETIME_SECONDS = 60;
const SIGNED_METHODS = new Set(["POST", "PUT", "PATCH", "DELETE"]);
const LOOPBACK_HOSTS = new Set(["127.0.0.1", "localhost", "[::1]"]);
// The daemon's loopback addresses, whatever the port: the listener narrows
// them to the daemon's current port.
export const LADO_DESKTOP_URL_FILTER = { urls: ["http://127.0.0.1/*", "http://localhost/*", "http://[::1]/*"] };

export function ladoDesktopKey(token: string): Buffer {
	return createHmac("sha256", token).update(KEY_LABEL).digest();
}

// The header value for a request, as the daemon computes it.
export function signLadoDesktop(key: Buffer, method: string, path: string, nonce: string, expiresUnix: number): string {
	const mac = createHmac("sha256", key)
		.update(`${KEY_LABEL}\n${method}\n${path}\n${nonce}\n${expiresUnix}`)
		.digest("base64url");
	return `v1.${nonce}.${expiresUnix}.${mac}`;
}

// The slice of a frame this module reads.
type FrameIdentity = { processId: number; routingId: number };

// The slice of onBeforeSendHeaders' details this module reads.
export type LadoDesktopRequest = {
	url: string;
	method: string;
	webContentsId?: number;
	frame?: FrameIdentity | null;
	requestHeaders: Record<string, string>;
};

export type LadoDesktopOriginDeps = {
	// The app's own window: requests from its main frame are signed.
	webContents: { id: number; mainFrame: FrameIdentity };
	// The per-launch desktop token the daemon got from the app, if any.
	token: () => string | null | undefined;
	// The daemon's port while it is ready.
	daemonPort: () => number | null | undefined;
	now?: () => number;
	randomBytes?: (size: number) => Uint8Array;
};

// The request's headers with the proof, or null to send them as they are: a
// request the app's main frame sends to the daemon with a method that
// changes state is signed; anything else is not. A header of the same name
// the renderer set, in any case, is dropped first.
export function ladoDesktopRequestHeaders(details: LadoDesktopRequest, deps: LadoDesktopOriginDeps): Record<string, string> | null {
	const method = details.method.toUpperCase();
	if (!SIGNED_METHODS.has(method)) return null;
	if (details.webContentsId !== deps.webContents.id) return null;
	const frame = details.frame;
	const main = deps.webContents.mainFrame;
	if (!frame || frame.processId !== main.processId || frame.routingId !== main.routingId) return null;
	const port = deps.daemonPort();
	if (!port) return null;
	const url = new URL(details.url);
	if (url.protocol !== "http:" || !LOOPBACK_HOSTS.has(url.hostname) || url.port !== String(port)) return null;
	const token = deps.token();
	if (!token) return null;
	const nonce = Buffer.from((deps.randomBytes ?? cryptoRandomBytes)(16)).toString("base64url");
	const expires = Math.floor((deps.now ?? Date.now)() / 1000) + PROOF_LIFETIME_SECONDS;
	const requestHeaders: Record<string, string> = {};
	for (const [name, value] of Object.entries(details.requestHeaders)) {
		if (name.toLowerCase() !== LADO_DESKTOP_HEADER.toLowerCase()) requestHeaders[name] = value;
	}
	requestHeaders[LADO_DESKTOP_HEADER] = signLadoDesktop(ladoDesktopKey(token), method, url.pathname, nonce, expires);
	return requestHeaders;
}

type BeforeSendHeadersListener = (
	details: LadoDesktopRequest,
	callback: (response: { requestHeaders: Record<string, string> }) => void,
) => void;

// The slice of the shell's webContents install reads.
export type LadoDesktopWebContents = LadoDesktopOriginDeps["webContents"] & {
	session: { webRequest: { onBeforeSendHeaders(filter: { urls: string[] }, listener: BeforeSendHeadersListener): void } };
};

// Installs the signer on the shell's session. A request the signer cannot
// judge, for any error, goes on unsigned with its own headers: the daemon
// then refuses only what needs the proof.
export function installLadoDesktopOrigin(deps: Omit<LadoDesktopOriginDeps, "webContents"> & { webContents: LadoDesktopWebContents }): void {
	deps.webContents.session.webRequest.onBeforeSendHeaders(LADO_DESKTOP_URL_FILTER, (details, callback) => {
		let signed: Record<string, string> | null = null;
		try {
			signed = ladoDesktopRequestHeaders(details, deps);
		} catch {
			signed = null;
		}
		callback({ requestHeaders: signed ?? details.requestHeaders });
	});
}
