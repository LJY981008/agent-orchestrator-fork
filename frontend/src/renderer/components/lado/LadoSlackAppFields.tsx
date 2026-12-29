// LADO fork (#253): the Slack app a connector signs in with. Slack's MCP
// server registers no clients, so the developer makes a Slack app, gives it
// the redirect URL shown here and pastes its client ID. The secret is
// optional and write-only: the daemon answers only whether one is saved.
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Copy, TriangleAlert } from "@/components/app-icons";
import type { components } from "../../../api/schema";
import type { Connector } from "../../hooks/useConnectors";
import { LADO_SLACK_SCOPES, redirectMismatch, useLadoConnectorRedirects, type LadoRedirectMode } from "../../hooks/useLadoConnectors";
import { SettingsOptionMenu } from "../settings/SettingsOptionMenu";
import { Button } from "../ui/button";
import { Checkbox } from "../ui/checkbox";
import { Input } from "../ui/input";
import { Label } from "../ui/label";

export type LadoSlackAppValue = { clientId: string; clientSecret: string; clearSecret: boolean; redirect: LadoRedirectMode };
type AppRequest = components["schemas"]["LadoConnectorAppRequest"];

/** Where the Slack apps are made; shown as an address, never opened for the developer. */
export const LADO_SLACK_APPS_URL = "https://api.slack.com/apps";
// How the app manifest shows the MCP switch (Agents, "Slack Model Context Protocol (MCP) Server").
export const LADO_SLACK_MCP_MANIFEST = "is_mcp_enabled: true";

/** The fields as a saved connector has them; the secret field always starts empty. */
export function ladoSlackAppInitial(connector?: Pick<Connector, "lado">): LadoSlackAppValue {
	const app = connector?.lado?.app;
	return { clientId: app?.clientId ?? "", clientSecret: "", clearSecret: false, redirect: app?.redirect ?? "http" };
}

/** The app part of a connector request: an empty client ID removes the app. */
export function ladoSlackAppRequest(value: LadoSlackAppValue): AppRequest {
	const clientId = value.clientId.trim();
	if (!clientId) return { clientId: "" };
	const out: AppRequest = { clientId, redirect: value.redirect };
	if (value.clientSecret.trim()) out.clientSecret = value.clientSecret.trim();
	else if (value.clearSecret) out.clearSecret = true;
	return out;
}

function CopyButton({ text, label }: { text: string; label: string }) {
	const { t } = useTranslation();
	const [copied, setCopied] = useState(false);
	return (
		<Button
			type="button"
			variant="ghost"
			size="icon-xs"
			aria-label={label}
			title={copied ? t("settings.connectors.lado.app.copied") : label}
			onClick={async () => {
				try {
					await navigator.clipboard.writeText(text);
					setCopied(true);
					window.setTimeout(() => setCopied(false), 1500);
				} catch {
					setCopied(false);
				}
			}}
		>
			{copied ? <Check className="size-icon-xs" aria-hidden="true" /> : <Copy className="size-icon-xs" aria-hidden="true" />}
		</Button>
	);
}

function Warning({ children, testId }: { children: React.ReactNode; testId?: string }) {
	return (
		<p className="flex items-start gap-1.5 text-caption leading-4 text-warning" data-testid={testId}>
			<TriangleAlert className="mt-px size-icon-xs shrink-0" aria-hidden="true" />
			<span className="min-w-0">{children}</span>
		</p>
	);
}

/** The redirect URL a connector has now and, when the port moved, the one the Slack app has. */
export function LadoRedirectMismatch({ connector }: { connector: Pick<Connector, "lado"> }) {
	const { t } = useTranslation();
	const mismatch = redirectMismatch(connector);
	if (!mismatch) return null;
	return (
		<Warning testId="lado-redirect-mismatch">
			{t("settings.connectors.lado.app.mismatch")}{" "}
			<span className="break-all">{t("settings.connectors.lado.app.registered")} <code className="font-mono">{mismatch.registered}</code></span>{" · "}
			<span className="break-all">{t("settings.connectors.lado.app.current")} <code className="font-mono">{mismatch.current}</code></span>
		</Warning>
	);
}

export function LadoSlackAppFields({ value, onChange, connector }: {
	value: LadoSlackAppValue;
	onChange: (next: LadoSlackAppValue) => void;
	/** The connector being edited, for what is saved; undefined when adding. */
	connector?: Pick<Connector, "lado">;
}) {
	const { t } = useTranslation();
	const ids = useId();
	const redirects = useLadoConnectorRedirects();
	const saved = connector?.lado?.app;
	const secretKept = Boolean(saved?.secretSaved) && saved?.clientId === value.clientId.trim();
	const current = redirects.data?.[value.redirect] ?? (saved?.redirect === value.redirect ? saved.redirectUrl : undefined);
	const set = (patch: Partial<LadoSlackAppValue>) => onChange({ ...value, ...patch });

	return (
		<section className="flex flex-col gap-3" data-testid="lado-slack-app" aria-labelledby={`${ids}-title`}>
			<div className="flex flex-col gap-1">
				<h3 id={`${ids}-title`} className="text-control font-medium text-settings-label">{t("settings.connectors.lado.app.title")}</h3>
				<ol className="list-decimal space-y-0.5 pl-4 text-caption leading-4 text-settings-muted" data-testid="lado-slack-guide">
					<li>{t("settings.connectors.lado.app.guide1")} <code className="font-mono">{LADO_SLACK_APPS_URL}</code></li>
					{/* The switch name was read off Slack's app settings by the developer (2026-12-28); see ADR 0031. */}
					<li>{t("settings.connectors.lado.app.guideMcp")} <code className="font-mono">{LADO_SLACK_MCP_MANIFEST}</code></li>
					<li>
						{t("settings.connectors.lado.app.guide2")}{" "}
						{LADO_SLACK_SCOPES.map((scope, index) => (
							<span key={scope}>{index ? ", " : null}<code className="font-mono">{scope}</code></span>
						))}
					</li>
					<li>{t("settings.connectors.lado.app.guide3")}</li>
					<li>{t("settings.connectors.lado.app.guide4")}</li>
				</ol>
			</div>
			<div className="flex flex-col gap-1.5">
				{/* oxlint-disable-next-line shadcn/no-restyle -- the field titles read like this section's other titles (its heading, the redirect URL) */}
				<Label htmlFor={`${ids}-client`} className="text-control font-medium text-settings-label">{t("settings.connectors.lado.app.clientId")}</Label>
				<Input id={`${ids}-client`} autoComplete="off" spellCheck={false} value={value.clientId} maxLength={256} onChange={(event) => set({ clientId: event.target.value })} />
				<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.app.clientIdHint")}</p>
			</div>
			<div className="flex flex-col gap-1.5">
				{/* oxlint-disable-next-line shadcn/no-restyle -- the field titles read like this section's other titles (its heading, the redirect URL) */}
				<Label htmlFor={`${ids}-secret`} className="text-control font-medium text-settings-label">{t("settings.connectors.lado.app.clientSecret")}</Label>
				<Input
					id={`${ids}-secret`}
					type="password"
					autoComplete="off"
					value={value.clientSecret}
					maxLength={256}
					disabled={value.clearSecret}
					placeholder={secretKept ? t("settings.connectors.lado.app.secretSaved") : t("settings.connectors.lado.app.secretOptional")}
					onChange={(event) => set({ clientSecret: event.target.value })}
				/>
				{secretKept ? (
					<label className="flex items-center gap-2 text-caption leading-4 text-settings-muted">
						<Checkbox checked={value.clearSecret} onCheckedChange={(next) => set({ clearSecret: next === true, clientSecret: "" })} />
						{t("settings.connectors.lado.app.clearSecret")}
					</label>
				) : null}
			</div>
			<div className="flex flex-col gap-1.5">
				<div className="flex items-center justify-between gap-3">
					<span className="text-control font-medium text-settings-label">{t("settings.connectors.lado.app.redirect")}</span>
					<SettingsOptionMenu<LadoRedirectMode>
						aria-label={t("settings.connectors.lado.app.redirect")}
						value={value.redirect}
						onChange={(redirect) => set({ redirect })}
						options={[
							{ value: "http", label: t("settings.connectors.lado.app.redirectHttp") },
							{ value: "https", label: t("settings.connectors.lado.app.redirectHttps") },
						]}
					/>
				</div>
				{value.redirect === "http" ? (
					<Warning testId="lado-pkce-warning">{t("settings.connectors.lado.app.pkceWarning")}</Warning>
				) : (
					<p className="text-caption leading-4 text-settings-muted" data-testid="lado-https-hint">{t("settings.connectors.lado.app.httpsHint")}</p>
				)}
				<div className="flex items-center gap-1.5">
					<code className="min-w-0 flex-1 break-all rounded-sm bg-input/50 px-2 py-1 font-mono text-xs text-foreground" data-testid="lado-redirect-url">
						{current ?? t("settings.connectors.lado.app.redirectUnknown")}
					</code>
					{current ? <CopyButton text={current} label={t("settings.connectors.lado.app.copyRedirect")} /> : null}
				</div>
				{connector ? <LadoRedirectMismatch connector={connector} /> : null}
			</div>
		</section>
	);
}
