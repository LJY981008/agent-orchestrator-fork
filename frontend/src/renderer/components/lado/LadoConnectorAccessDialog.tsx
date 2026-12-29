// LADO fork (#253): who gets a connector and, for Slack, the channels each
// project may read and send in. Saving goes through the desktop app, which
// shows the change and asks the developer; the daemon refuses any change
// without that signature. The blocked tools are the names the Slack server
// itself announced, shown as plain text so the developer can hand them on.
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Copy, Plus, Trash2, TriangleAlert } from "@/components/app-icons";
import { cn } from "@/lib/utils";
import type { Connector } from "../../hooks/useConnectors";
import {
	blockedToolsText,
	connectorReceivers,
	ladoConnectorErrorText,
	slackChannelName,
	slackChannelProblem,
	slackChannelText,
	slackIdentityText,
	useChangeLadoConnectorAccess,
	useLadoConnectorAccess,
	type LadoBlockedTool,
	type LadoConnectorReceivers,
	type LadoSlackChannel,
	type LadoSlackIdentity,
} from "../../hooks/useLadoConnectors";
import { useWorkspaceQuery } from "../../hooks/useWorkspaceQuery";
import { STANDALONE_WORKSPACE_ID } from "../../types/workspace";
import { SettingsOptionMenu } from "../settings/SettingsOptionMenu";
import { Button } from "../ui/button";
import {
	Dialog,
	DialogContent,
	DialogTitle,
	settingsDialogBodyClass,
	settingsDialogContentClass,
	settingsDialogFooterClass,
	settingsDialogHeaderClass,
} from "../ui/dialog";
import { Input } from "../ui/input";
import { LadoRedirectMismatch } from "./LadoSlackAppFields";

/** How many blocked tools the dialog lists; the copy button still takes them all. */
export const LADO_BLOCKED_TOOLS_SHOWN = 20;

type Channels = Record<string, LadoSlackChannel[]>;

/** Only projects that have channels, each in the order the developer added them. */
function compactChannels(channels: Channels): Channels {
	return Object.fromEntries(Object.entries(channels).filter(([, list]) => list.length > 0));
}

function sameChannels(a: Channels, b: Channels): boolean {
	return JSON.stringify(Object.entries(compactChannels(a)).sort(([x], [y]) => x.localeCompare(y)))
		=== JSON.stringify(Object.entries(compactChannels(b)).sort(([x], [y]) => x.localeCompare(y)));
}

/** The projects a connector is given to, by id: its own list, or every local one but the excluded. */
function connectorProjectIds(connector: Connector, local: readonly string[]): string[] {
	if (connector.projectIds) return connector.projectIds;
	if (connector.projectId) return [connector.projectId];
	const excluded = new Set(connector.excludedProjectIds ?? []);
	return local.filter((id) => !excluded.has(id));
}

function IdentityText({ identity }: { identity?: LadoSlackIdentity }) {
	const { t } = useTranslation();
	if (!identity) return <>{t("settings.connectors.lado.noIdentity")}</>;
	const { team, user } = slackIdentityText(identity);
	return <>{t("settings.connectors.lado.identity", { team, user })}</>;
}

/** The connector row's LADO part: who gets it, the Slack account, a moved redirect URL. */
export function LadoConnectorRowDetail({ connector }: { connector: Connector }) {
	const { t } = useTranslation();
	const receivers = connectorReceivers(connector);
	return (
		<>
			<span data-testid="lado-connector-receivers">
				{` · ${receivers === "orchestrator" ? t("settings.connectors.lado.receivers.orchestrator") : t("settings.connectors.lado.receivers.all")}`}
			</span>
			{connector.lado?.slack ? (
				<span data-testid="lado-connector-identity">{" · "}<IdentityText identity={connector.lado.identity} /></span>
			) : null}
			{connector.lado?.app ? <span className="mt-1 block"><LadoRedirectMismatch connector={connector} /></span> : null}
		</>
	);
}

function BlockedTools({ blocked }: { blocked: readonly LadoBlockedTool[] }) {
	const { t } = useTranslation();
	const [copied, setCopied] = useState(false);
	const shown = blocked.slice(0, LADO_BLOCKED_TOOLS_SHOWN);
	return (
		<section className="flex flex-col gap-1.5" data-testid="lado-blocked-tools">
			<div className="flex items-center justify-between gap-3">
				<h3 className="text-control font-medium text-settings-label">{t("settings.connectors.lado.access.blocked")}</h3>
				{blocked.length ? (
					<Button
						type="button"
						variant="ghost"
						size="xs"
						onClick={async () => {
							try {
								await navigator.clipboard.writeText(blockedToolsText(blocked));
								setCopied(true);
								window.setTimeout(() => setCopied(false), 1500);
							} catch {
								setCopied(false);
							}
						}}
					>
						{copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
						{copied ? t("settings.connectors.lado.access.copiedBlocked") : t("settings.connectors.lado.access.copyBlocked")}
					</Button>
				) : null}
			</div>
			<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.blockedHint")}</p>
			{blocked.length === 0 ? (
				<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.noBlocked")}</p>
			) : (
				<ul className="settings-grouped-rows flex flex-col divide-y divide-border">
					{shown.map((tool, index) => (
						<li key={`${tool.name}-${index}`} className="flex flex-col gap-0.5 px-3 py-2" data-blocked-tool={tool.name}>
							<span className="break-all font-mono text-xs text-foreground">
								{tool.name}({tool.args.join(", ")})
							</span>
							<span className="text-caption leading-4 text-settings-muted">
								{tool.reason === "missing_args" ? t("settings.connectors.lado.access.reasonMissingArgs") : t("settings.connectors.lado.access.reasonNotInTable")}
							</span>
						</li>
					))}
				</ul>
			)}
			{blocked.length > shown.length ? (
				<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.moreBlocked", { more: blocked.length - shown.length })}</p>
			) : null}
		</section>
	);
}

function ProjectChannels({ projectId, projectName, channels, onChange }: {
	projectId: string;
	projectName: string;
	channels: LadoSlackChannel[];
	onChange: (next: LadoSlackChannel[]) => void;
}) {
	const { t } = useTranslation();
	const ids = useId();
	const [id, setId] = useState("");
	const [name, setName] = useState("");
	const typed = id.trim().toUpperCase();
	const problem = typed ? slackChannelProblem(typed, channels) : undefined;
	const add = () => {
		if (!typed || problem) return;
		const channelName = slackChannelName(name);
		onChange([...channels, channelName ? { id: typed, name: channelName } : { id: typed }]);
		setId("");
		setName("");
	};
	return (
		<div className="flex flex-col gap-2 px-3 py-2.5" data-project-channels={projectId}>
			<span className="text-sm leading-5 text-settings-label">{projectName}</span>
			{channels.length === 0 ? (
				<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.noChannels")}</p>
			) : (
				<ul className="flex flex-col gap-1">
					{channels.map((channel) => (
						<li key={channel.id} className="flex items-center justify-between gap-2" data-channel={channel.id}>
							<span className="min-w-0 break-all font-mono text-xs text-foreground">{slackChannelText(channel)}</span>
							<Button
								type="button"
								variant="ghost"
								size="icon-xs"
								aria-label={t("settings.connectors.lado.access.removeChannel", { channel: slackChannelText(channel) })}
								onClick={() => onChange(channels.filter((one) => one.id !== channel.id))}
							>
								<Trash2 className="size-icon-xs" aria-hidden="true" />
							</Button>
						</li>
					))}
				</ul>
			)}
			{/* oxlint-disable-next-line shadcn/no-arbitrary-values -- two fields sharing the row beside the add button; no grid token */}
			<div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-2">
				<Input
					id={`${ids}-id`}
					aria-label={t("settings.connectors.lado.access.channelId", { project: projectName })}
					placeholder={t("settings.connectors.lado.access.channelIdPlaceholder")}
					autoComplete="off"
					spellCheck={false}
					maxLength={32}
					value={id}
					aria-invalid={problem ? true : undefined}
					onChange={(event) => setId(event.target.value)}
					onKeyDown={(event) => {
						if (event.key === "Enter") {
							event.preventDefault();
							add();
						}
					}}
				/>
				<Input
					aria-label={t("settings.connectors.lado.access.channelName", { project: projectName })}
					placeholder={t("settings.connectors.lado.access.channelNamePlaceholder")}
					autoComplete="off"
					maxLength={81}
					value={name}
					onChange={(event) => setName(event.target.value)}
				/>
				<Button type="button" variant="secondary" size="sm" disabled={!typed || Boolean(problem)} onClick={add}>
					<Plus aria-hidden="true" />
					{t("settings.connectors.lado.access.addChannel")}
				</Button>
			</div>
			{problem ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{problem === "invalid"
						? t("settings.connectors.lado.access.invalidChannel")
						: problem === "duplicate"
							? t("settings.connectors.lado.access.duplicateChannel")
							: t("settings.connectors.lado.access.tooManyChannels")}
				</p>
			) : null}
		</div>
	);
}

export function LadoConnectorAccessDialog({ connector, onClose }: { connector: Connector; onClose: () => void }) {
	const { t } = useTranslation();
	const access = useLadoConnectorAccess(connector.id);
	const change = useChangeLadoConnectorAccess(connector.id, t);
	const workspaceQuery = useWorkspaceQuery({ includeCloud: false });
	const local = (workspaceQuery.data ?? []).filter((workspace) => !workspace.hostId && workspace.id !== STANDALONE_WORKSPACE_ID);
	const [receiversDraft, setReceivers] = useState<LadoConnectorReceivers | null>(null);
	const [channelsDraft, setChannels] = useState<Channels | null>(null);
	const [notice, setNotice] = useState<{ tone: "error" | "muted"; text: string } | null>(null);

	const data = access.data;
	const savedChannels: Channels = data?.channels ?? {};
	const receivers = receiversDraft ?? data?.receivers ?? connectorReceivers(connector);
	const channels = channelsDraft ?? savedChannels;
	const slack = Boolean(data?.slack ?? connector.lado?.slack);
	const names = new Map(local.map(({ id, name }) => [id, name]));
	const projectIds = [...new Set([...connectorProjectIds(connector, local.map(({ id }) => id)), ...Object.keys(savedChannels), ...Object.keys(channels)])];
	const changed = data !== undefined && (receivers !== data.receivers || (slack && !sameChannels(channels, savedChannels)));

	const save = async () => {
		setNotice(null);
		const outcome = await change.mutateAsync({ receivers, channels: slack ? compactChannels(channels) : {} });
		if (outcome.status === "done") onClose();
		else if (outcome.status === "cancelled") setNotice({ tone: "muted", text: t("settings.connectors.lado.access.cancelled") });
		else setNotice({ tone: "error", text: outcome.message });
	};

	return (
		<Dialog open onOpenChange={(open) => { if (!open && !change.isPending) onClose(); }}>
			{/* oxlint-disable-next-line shadcn/no-arbitrary-values, shadcn/require-static-classes -- the connector dialogs' width, as in ConnectorDialog */}
			<DialogContent showCloseButton={false} className={cn(settingsDialogContentClass, "w-[min(560px,calc(100vw-24px))]")} data-lado-connector-access aria-describedby={undefined}>
				<div className={cn(settingsDialogHeaderClass, "border-b-0 pb-0")}>
					{/* oxlint-disable-next-line shadcn/no-restyle -- the connector dialogs' title, as in ConnectorSignInDialog */}
					<DialogTitle className="settings-dialog-title text-base">{t("settings.connectors.lado.access.title", { name: connector.name })}</DialogTitle>
				</div>
				{/* oxlint-disable-next-line shadcn/no-arbitrary-values -- the body scrolls inside the dialog's height */}
				<div className={cn(settingsDialogBodyClass, "max-h-[min(640px,calc(100vh-160px))] gap-4 overflow-y-auto")}>
					{access.isLoading ? (
						<p className="text-caption text-settings-muted" role="status">{t("settings.connectors.loading")}</p>
					) : access.error ? (
						<p className="text-caption text-error" role="alert">{ladoConnectorErrorText(t, access.error)}</p>
					) : (
						<>
							<section className="flex flex-col gap-1.5">
								<div className="flex items-center justify-between gap-3">
									<span className="text-control font-medium text-settings-label">{t("settings.connectors.lado.access.receivers")}</span>
									<SettingsOptionMenu<LadoConnectorReceivers>
										aria-label={t("settings.connectors.lado.access.receivers")}
										value={receivers}
										onChange={setReceivers}
										options={[
											{ value: "orchestrator", label: t("settings.connectors.lado.receivers.orchestrator") },
											{ value: "all", label: t("settings.connectors.lado.receivers.all") },
										]}
									/>
								</div>
								<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.receiversHint")}</p>
							</section>
							{slack ? (
								<>
									<section className="flex flex-col gap-1">
										<h3 className="text-control font-medium text-settings-label">{t("settings.connectors.lado.access.account")}</h3>
										<p className="text-control leading-5 text-foreground" data-testid="lado-access-identity"><IdentityText identity={data?.identity} /></p>
										{data?.identity ? null : (
											<p className="flex items-start gap-1.5 text-caption leading-4 text-warning">
												<TriangleAlert className="mt-px size-icon-xs shrink-0" aria-hidden="true" />
												<span>{t("settings.connectors.lado.access.noIdentityHint")}</span>
											</p>
										)}
										<LadoRedirectMismatch connector={connector} />
									</section>
									<section className="flex flex-col gap-1.5">
										<h3 className="text-control font-medium text-settings-label">{t("settings.connectors.lado.access.channels")}</h3>
										<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.channelsHint")}</p>
										{projectIds.length === 0 ? (
											<p className="text-caption leading-4 text-settings-muted">{t("settings.connectors.lado.access.noProjects")}</p>
										) : (
											<div className="settings-grouped-rows flex flex-col divide-y divide-border">
												{projectIds.map((projectId) => (
													<ProjectChannels
														key={projectId}
														projectId={projectId}
														projectName={names.get(projectId) ?? projectId}
														channels={channels[projectId] ?? []}
														onChange={(next) => setChannels({ ...channels, [projectId]: next })}
													/>
												))}
											</div>
										)}
									</section>
									<BlockedTools blocked={data?.blocked ?? []} />
								</>
							) : null}
						</>
					)}
					{notice ? (
						<p role={notice.tone === "error" ? "alert" : "status"} className={cn("text-caption leading-4", notice.tone === "error" ? "text-error" : "text-settings-muted")}>
							{notice.text}
						</p>
					) : null}
				</div>
				<div className={cn(settingsDialogFooterClass, "border-t-0 pt-0")}>
					<Button type="button" variant="secondary" disabled={change.isPending} onClick={onClose}>{t("confirm.cancel")}</Button>
					<Button type="button" variant="primary" disabled={!changed || change.isPending} onClick={() => void save()}>
						{t("settings.connectors.lado.access.save")}
					</Button>
				</div>
			</DialogContent>
		</Dialog>
	);
}
