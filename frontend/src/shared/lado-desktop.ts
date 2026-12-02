// LADO desktop settings shared by Electron main, preload and the renderer:
// the "Background" switches (docs/LJY-PRD/TDD.md §10) and the response
// language (#116).

import type { AppLocale } from "./ui-locale";

/** The developer's response language; "" follows the app language. */
export type LadoResponseLanguageChoice = AppLocale | "";

export type LadoDesktopSettings = {
	/** Start AO when the user logs in. Unsupported in dev builds. */
	startAtLogin: { supported: boolean; enabled: boolean };
	/** Keep the daemon and its sessions running after the app quits. */
	keepRunning: { enabled: boolean; setByEnvironment: boolean };
	/** The language LADO sessions and notices use with the developer. */
	responseLanguage: LadoResponseLanguageChoice;
};

export type LadoDesktopSettingsPatch = {
	startAtLogin?: boolean;
	keepRunning?: boolean;
	/** "" clears the choice so the app language applies again. */
	responseLanguage?: LadoResponseLanguageChoice;
};

export const LADO_DESKTOP_GET_CHANNEL = "lado:desktop:get";
export const LADO_DESKTOP_SET_CHANNEL = "lado:desktop:set";
