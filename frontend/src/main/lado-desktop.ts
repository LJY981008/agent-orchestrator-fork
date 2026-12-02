// LADO fork: the desktop Background settings (docs/LJY-PRD/TDD.md §10), Start
// at login and Keep agents running after quit, and the response language
// (#116). Both choices live in <state dir>/lado/desktop.json, which the daemon
// also reads for the response language; AO_KEEP_DAEMON, when set, still wins
// for keep-running and has no say over the response language.
import { readFileSync } from "node:fs";
import { mkdir, rename, writeFile } from "node:fs/promises";
import path from "node:path";
import type { IpcMain } from "electron";
import {
	LADO_DESKTOP_GET_CHANNEL,
	LADO_DESKTOP_SET_CHANNEL,
	type LadoDesktopSettings,
	type LadoDesktopSettingsPatch,
	type LadoResponseLanguageChoice,
} from "../shared/lado-desktop";
import { APP_LOCALES, type AppLocale } from "../shared/ui-locale";
import { keepDaemonAlive } from "./daemon-owner";
import { readStartAtLogin, startAtLoginSupported, writeStartAtLogin, type StartAtLoginDeps } from "./lado-autostart";

// Keys this build does not know are kept so an older build cannot drop a
// newer build's choice.
type LadoDesktopPrefs = { keepRunning?: boolean; responseLanguage?: AppLocale } & Record<string, unknown>;

export type LadoDesktopDeps = StartAtLoginDeps & {
	/** AO state directory (~/.ao, or its dev subdirectory); null when unknown. */
	stateDir: () => string | null;
	/** The keep-running answer until the user saves a choice. */
	fallbackKeep: boolean;
};

export type LadoDesktop = {
	keepDaemonDefault(): boolean;
	get(): Promise<LadoDesktopSettings>;
	set(patch: unknown): Promise<LadoDesktopSettings>;
};

function prefsPath(stateDir: string): string {
	return path.join(stateDir, "lado", "desktop.json");
}

// Synchronous so the daemon spawn and the exit handler can read it in place.
function readPrefs(stateDir: string | null): LadoDesktopPrefs {
	if (!stateDir) return {};
	try {
		const parsed: unknown = JSON.parse(readFileSync(prefsPath(stateDir), "utf8"));
		if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return {};
		const { keepRunning, responseLanguage, ...rest } = parsed as Record<string, unknown>;
		return {
			...rest,
			...(typeof keepRunning === "boolean" ? { keepRunning } : {}),
			...(isAppLocale(responseLanguage) ? { responseLanguage } : {}),
		};
	} catch {
		return {};
	}
}

function isAppLocale(value: unknown): value is AppLocale {
	return typeof value === "string" && (APP_LOCALES as readonly string[]).includes(value);
}

function isResponseLanguageChoice(value: unknown): value is LadoResponseLanguageChoice {
	return value === "" || isAppLocale(value);
}

async function writePrefs(stateDir: string, prefs: LadoDesktopPrefs): Promise<void> {
	const file = prefsPath(stateDir);
	await mkdir(path.dirname(file), { recursive: true, mode: 0o750 });
	const tmp = `${file}.${process.pid}-${Date.now()}.tmp`;
	await writeFile(tmp, `${JSON.stringify(prefs, null, 2)}\n`, { mode: 0o600 });
	await rename(tmp, file);
}

function sanitizePatch(patch: unknown): LadoDesktopSettingsPatch {
	if (!patch || typeof patch !== "object") return {};
	const input = patch as Record<string, unknown>;
	return {
		...(typeof input.startAtLogin === "boolean" ? { startAtLogin: input.startAtLogin } : {}),
		...(typeof input.keepRunning === "boolean" ? { keepRunning: input.keepRunning } : {}),
		...(isResponseLanguageChoice(input.responseLanguage) ? { responseLanguage: input.responseLanguage } : {}),
	};
}

export function createLadoDesktop(deps: LadoDesktopDeps): LadoDesktop {
	let prefs: LadoDesktopPrefs | null = null;
	let queue: Promise<unknown> = Promise.resolve();
	const loadedPrefs = () => (prefs ??= readPrefs(deps.stateDir()));
	const keepDaemonDefault = () => loadedPrefs().keepRunning ?? deps.fallbackKeep;
	const setByEnvironment = () => Boolean(deps.env.AO_KEEP_DAEMON?.trim());

	const get = async (): Promise<LadoDesktopSettings> => {
		const supported = startAtLoginSupported(deps);
		return {
			startAtLogin: { supported, enabled: supported ? await readStartAtLogin(deps) : false },
			keepRunning: { enabled: keepDaemonAlive(deps.env, keepDaemonDefault()), setByEnvironment: setByEnvironment() },
			responseLanguage: loadedPrefs().responseLanguage ?? "",
		};
	};

	const apply = async (patch: LadoDesktopSettingsPatch): Promise<LadoDesktopSettings> => {
		if (patch.startAtLogin !== undefined && startAtLoginSupported(deps)) {
			await writeStartAtLogin(deps, patch.startAtLogin);
		}
		const stateDir = deps.stateDir();
		const writeKeep = patch.keepRunning !== undefined && !setByEnvironment();
		// The response language is not tied to AO_KEEP_DAEMON.
		const writeLanguage = patch.responseLanguage !== undefined;
		if (stateDir && (writeKeep || writeLanguage)) {
			const next: LadoDesktopPrefs = { ...loadedPrefs() };
			if (writeKeep) next.keepRunning = patch.keepRunning;
			if (writeLanguage) {
				if (patch.responseLanguage) next.responseLanguage = patch.responseLanguage;
				else delete next.responseLanguage;
			}
			await writePrefs(stateDir, next);
			prefs = next;
		}
		return get();
	};

	// Serialize writes so two quick toggles cannot interleave.
	const set = (patch: unknown): Promise<LadoDesktopSettings> => {
		const run = queue.then(
			() => apply(sanitizePatch(patch)),
			() => apply(sanitizePatch(patch)),
		);
		queue = run.catch(() => undefined);
		return run;
	};

	return { keepDaemonDefault, get, set };
}

export function registerLadoDesktopIpc(ipcMain: Pick<IpcMain, "handle">, desktop: LadoDesktop): void {
	ipcMain.handle(LADO_DESKTOP_GET_CHANNEL, () => desktop.get());
	ipcMain.handle(LADO_DESKTOP_SET_CHANNEL, (_event, patch: unknown) => desktop.set(patch));
}
