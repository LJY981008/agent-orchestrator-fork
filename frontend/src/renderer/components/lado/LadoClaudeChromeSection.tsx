import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Info, TriangleAlert } from "@/components/app-icons";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
	fetchLadoClaudeChrome,
	fetchLadoClaudeChromeNativeHosts,
	ladoClaudeChromeHostBrowsers,
	ladoClaudeChromeNativeHostsQueryKey,
	ladoClaudeChromeQueryRoot,
	ladoClaudeChromeSettingsQueryKey,
	updateLadoClaudeChrome,
	type LadoClaudeChromeSettings,
} from "../../lib/lado-chrome";
import { ladoErrorText } from "../../lib/lado-errors";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Switch } from "../ui/switch";

type ChromeSetting = keyof LadoClaudeChromeSettings;

/**
 * LADO fork: Settings > General > Claude in Chrome (issue #40). Whether the
 * Claude Code Chat sessions a person works in, and the workers LADO starts,
 * can use the Claude extension in the developer's signed-in Chrome. Turning
 * either on goes through the desktop app's native confirmation; each switch
 * shows only the value the daemon holds, so a cancelled confirmation never
 * flips it. A change applies to the next controller start. Nothing shows
 * while the setting loads or when it cannot be read (the daemon is down or
 * predates the setting); the app reports a daemon that is down elsewhere.
 *
 * Under the note, only when there is a problem, the card says what the
 * daemon read from the browsers' Claude in Chrome native host manifests
 * (issue #185): a Claude Code manifest that points at a file that is gone, so
 * @browser does not connect until Claude Code writes it again, and a Claude
 * Desktop manifest, which the extension picks first. A diagnosis that cannot
 * be read shows nothing.
 */
export function LadoClaudeChromeSection() {
	const { t } = useTranslation();
	const queryClient = useQueryClient();
	const settings = useQuery({
		queryKey: ladoClaudeChromeSettingsQueryKey,
		queryFn: fetchLadoClaudeChrome,
		retry: false,
	});
	// The row whose change failed shows the answer under it.
	const [changed, setChanged] = useState<ChromeSetting | null>(null);
	const update = useMutation({
		mutationFn: ({ current, next }: { current: LadoClaudeChromeSettings; next: LadoClaudeChromeSettings }) =>
			updateLadoClaudeChrome(current, next),
		onSuccess: (result) => {
			// null: the developer cancelled and nothing changed.
			if (!result) return;
			queryClient.setQueryData(ladoClaudeChromeSettingsQueryKey, result);
			// Every session's state reads the setting for its next start.
			void queryClient.invalidateQueries({ queryKey: ladoClaudeChromeQueryRoot });
		},
	});
	const saved = settings.data;
	const nativeHosts = useQuery({
		queryKey: ladoClaudeChromeNativeHostsQueryKey,
		queryFn: fetchLadoClaudeChromeNativeHosts,
		retry: false,
		refetchOnWindowFocus: true,
	});
	const diagnosis = nativeHosts.data;
	const hostBrowsers = diagnosis ? ladoClaudeChromeHostBrowsers(diagnosis) : null;

	const save = (setting: ChromeSetting, on: boolean) => {
		if (!saved || update.isPending || saved[setting] === on) return;
		const current = { chatSessions: saved.chatSessions, ladoWorkers: saved.ladoWorkers };
		setChanged(setting);
		update.mutate({ current, next: { ...current, [setting]: on } });
	};

	const failure = (setting: ChromeSetting) =>
		update.isError && changed === setting ? (
			<span role="alert" className="block text-error">
				{ladoErrorText(t, update.error)}
			</span>
		) : null;

	if (!saved) return null;

	return (
		<SettingsSection
			title={t("lado.settings.claudeChrome.title")}
			sectionId="claude-chrome"
			grouped
			toolbar={
				<div className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4">
					<p className="text-settings-muted">{t("lado.settings.claudeChrome.note")}</p>
					{diagnosis?.broken && hostBrowsers?.broken.length ? (
						<p role="status" className="mt-2 flex items-start gap-1.5 text-warning" data-claude-chrome-host="broken">
							<TriangleAlert aria-hidden="true" className="mt-px size-icon-sm shrink-0" />
							<span className="min-w-0">
								{t("lado.settings.claudeChrome.hostBroken", { browsers: hostBrowsers.broken.join(", ") })}{" "}
								<span className="text-settings-muted">{t("lado.settings.claudeChrome.hostBrokenHint")}</span>
							</span>
						</p>
					) : null}
					{diagnosis?.desktopHostFound && hostBrowsers?.desktop.length ? (
						<p role="status" className="mt-2 flex items-start gap-1.5 text-settings-muted" data-claude-chrome-host="desktop">
							<Info aria-hidden="true" className="mt-px size-icon-sm shrink-0" />
							<span className="min-w-0">
								{t("lado.settings.claudeChrome.desktopHost", { browsers: hostBrowsers.desktop.join(", ") })}{" "}
								{t("lado.settings.claudeChrome.desktopHostHint")}
							</span>
						</p>
					) : null}
				</div>
			}
		>
			<SettingsRow
				label={t("lado.settings.claudeChrome.chatSessions")}
				description={
					<>
						{t("lado.settings.claudeChrome.chatSessionsHint")}
						{failure("chatSessions")}
					</>
				}
			>
				<Switch
					aria-label={t("lado.settings.claudeChrome.chatSessions")}
					checked={saved.chatSessions}
					disabled={update.isPending}
					onCheckedChange={(on) => save("chatSessions", on)}
				/>
			</SettingsRow>
			<SettingsRow
				label={t("lado.settings.claudeChrome.ladoWorkers")}
				description={
					<>
						{t("lado.settings.claudeChrome.ladoWorkersHint")}
						{failure("ladoWorkers")}
					</>
				}
			>
				<Switch
					aria-label={t("lado.settings.claudeChrome.ladoWorkers")}
					checked={saved.ladoWorkers}
					disabled={update.isPending}
					onCheckedChange={(on) => save("ladoWorkers", on)}
				/>
			</SettingsRow>
		</SettingsSection>
	);
}
