import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ExternalLink, Loader2, LogOut, MoreHorizontal, Plus, Trash2 } from "@/components/app-icons";
import { cn } from "@/lib/utils";
import { agentMcpApi, agentMcpServersQueryKey, useAgentMcpServers, type AgentMcpServer } from "../../../hooks/useAgentMcpServers";
import { useLadoSetupInventory } from "../../../hooks/useLadoSetup";
import { agentLabel, type AgentId } from "../../../lib/agent-options";
import { aoBridge } from "../../../lib/bridge";
import { useUiStore } from "../../../stores/ui-store";
import { ConfirmDialog } from "../../ConfirmDialog";
import { EmptyState } from "../../EmptyState";
import { Button } from "../../ui/button";
import { Dialog, DialogContent, DialogTitle, settingsDialogBodyClass, settingsDialogContentClass, settingsDialogFooterClass, settingsDialogHeaderClass } from "../../ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "../../ui/dropdown-menu";
import { Input } from "../../ui/input";
import { Label } from "../../ui/label";
import { Switch } from "../../ui/switch";
import { ConnectorSignInDialog } from "../ConnectorSignInDialog";
import { HarnessDetailGroup, HarnessDetailRow, HarnessStateText, type HarnessTone } from "./harness-ui";

const CLAUDE_CONNECTORS_URL = "https://claude.ai/settings/connectors";

const SOURCES = [
	{ source: "user", title: "settings.harness.mcp.yours" },
	{ source: "plugin", title: "settings.harness.mcp.plugins" },
	{ source: "claude.ai", title: "settings.harness.mcp.claudeAi" },
] as const;

const STATES: Record<string, { key: "settings.connectors.status.connected" | "settings.connectors.status.needsSignIn" | "chat.connectors.failed" | "settings.connectors.status.unchecked" | "settings.connectors.status.off"; tone: HarnessTone }> = {
	connected: { key: "settings.connectors.status.connected", tone: "ok" },
	"needs-auth": { key: "settings.connectors.status.needsSignIn", tone: "off" },
	failed: { key: "chat.connectors.failed", tone: "error" },
	unchecked: { key: "settings.connectors.status.unchecked", tone: "off" },
	off: { key: "settings.connectors.status.off", tone: "off" },
};

export function serverLabel(server: Pick<AgentMcpServer, "name" | "source">): string {
	if (server.source === "plugin") return server.name.split(":").slice(2).join(":") || server.name;
	if (server.source === "claude.ai") return server.name.replace(/^claude\.ai /, "");
	return server.name;
}

type Action = { kind: "remove" | "signOut" } | { kind: "enabled"; enabled: boolean };

export function HarnessConnectorsPanel({ agentId, hostId }: { agentId: AgentId; hostId?: string }) {
	const { t } = useTranslation();
	const agent = agentLabel(agentId);
	const queryClient = useQueryClient();
	const servers = useAgentMcpServers(agentId, hostId);
	const [signingIn, setSigningIn] = useState<AgentMcpServer | null>(null);
	const [removing, setRemoving] = useState<AgentMcpServer | null>(null);
	const [adding, setAdding] = useState(false);
	const refresh = () => queryClient.invalidateQueries({ queryKey: agentMcpServersQueryKey(agentId, hostId) });
	const act = useMutation({
		mutationFn: ({ server, action }: { server: AgentMcpServer; action: Action }) =>
			action.kind === "remove" ? agentMcpApi.remove(agentId, server.name, hostId)
				: action.kind === "signOut" ? agentMcpApi.signOut(agentId, server.name, hostId)
					: agentMcpApi.setEnabled(agentId, server.name, "enabled" in action && action.enabled, hostId),
		onSuccess: (_, { action }) => {
			if (action.kind === "remove") setRemoving(null);
			return refresh();
		},
	});
	const busyName = act.isPending ? act.variables?.server.name : undefined;

	if (!servers.data) {
		return (
			<div className="flex min-w-0 flex-col gap-5 pb-4">
				<LadoAdoptedServers agentId={agentId} hostId={hostId} />
				<HarnessDetailGroup title={t("settings.harness.mcp.yours")}>
					<HarnessDetailRow label={servers.error ? <span role="alert" className="text-error">{servers.error.message}</span> : (
						<span className="flex items-center gap-2 text-settings-muted" role="status">
							<Loader2 className="size-icon-md animate-spin" aria-hidden="true" />
							{t("settings.harness.mcp.checking", { agent })}
						</span>
					)}>
						{servers.error ? <Button type="button" variant="secondary" size="sm" onClick={() => void servers.refetch()}>{t("settings.harness.mcp.retry")}</Button> : null}
					</HarnessDetailRow>
				</HarnessDetailGroup>
			</div>
		);
	}

	const row = (server: AgentMcpServer) => {
		const state = server.canToggle && server.status !== "needs-auth" ? undefined : STATES[server.status];
		const busy = busyName === server.name;
		const menu = server.canSignOut || server.canRemove;
		return (
			<HarnessDetailRow
				key={server.name}
				label={serverLabel(server)}
				description={server.target}
			>
				{state ? (
					<span title={server.detail}><HarnessStateText tone={state.tone}>{t(state.key)}</HarnessStateText></span>
				) : null}
				{server.source === "claude.ai" && server.status === "needs-auth" ? (
					<Button type="button" variant="secondary" size="sm" onClick={() => void aoBridge.app.openExternal(CLAUDE_CONNECTORS_URL)}>
						{t("settings.harness.mcp.connectOnClaude")}
						<ExternalLink aria-hidden="true" />
					</Button>
				) : null}
				{server.canSignIn ? (
					<Button type="button" variant="secondary" size="sm" onClick={() => setSigningIn(server)}>{t("settings.connectors.signIn")}</Button>
				) : null}
				{server.canToggle ? (
					<Switch
						aria-label={t("settings.harness.mcp.enabled", { name: serverLabel(server) })}
						checked={server.enabled !== false}
						disabled={busy}
						onCheckedChange={(enabled) => act.mutate({ server, action: { kind: "enabled", enabled } })}
					/>
				) : null}
				{menu ? (
					<DropdownMenu>
						<DropdownMenuTrigger asChild>
							<Button type="button" variant="quiet" size="icon" className="shrink-0" aria-label={t("settings.connectors.actions", { name: serverLabel(server) })}>
								{busy ? <Loader2 className="size-icon-md animate-spin" aria-hidden="true" /> : <MoreHorizontal className="size-icon-md" aria-hidden="true" />}
							</Button>
						</DropdownMenuTrigger>
						<DropdownMenuContent align="end" className="min-w-40">
							{server.canSignOut ? (
								<DropdownMenuItem onSelect={() => act.mutate({ server, action: { kind: "signOut" } })}>
									<LogOut aria-hidden="true" />
									{t("settings.connectors.signOut")}
								</DropdownMenuItem>
							) : null}
							{server.canSignOut && server.canRemove ? <DropdownMenuSeparator /> : null}
							{server.canRemove ? (
								<DropdownMenuItem
									className="text-destructive focus:text-destructive [&_svg]:text-destructive focus:[&_svg]:text-destructive"
									onSelect={() => setRemoving(server)}
								>
									<Trash2 aria-hidden="true" />
									{t("settings.connectors.remove")}
								</DropdownMenuItem>
							) : null}
						</DropdownMenuContent>
					</DropdownMenu>
				) : null}
			</HarnessDetailRow>
		);
	};

	return (
		<div className="flex min-w-0 flex-col gap-5 pb-4">
			<LadoAdoptedServers agentId={agentId} hostId={hostId} />
			{SOURCES.map(({ source, title }) => {
				const group = servers.data.filter((server) => server.source === source);
				if (source !== "user" && group.length === 0) return null;
				return (
					<HarnessDetailGroup
						key={source}
						title={t(title)}
						action={source === "user" ? (
							<Button type="button" variant="quiet" size="sm" onClick={() => setAdding(true)}>
								<Plus aria-hidden="true" />
								{t("settings.harness.mcp.add")}
							</Button>
						) : undefined}
					>
						{group.length > 0 ? group.map(row) : <EmptyState className="px-6 py-8" scene="agentServers" size="panel" title={t("settings.harness.mcp.none")} />}
					</HarnessDetailGroup>
				);
			})}
			{act.error && !removing ? <p role="alert" className="text-caption leading-4 text-error">{act.error.message}</p> : null}
			{signingIn ? (
				<ConnectorSignInDialog
					connector={{ id: signingIn.name, name: serverLabel(signingIn), signedIn: false }}
					hostId={hostId}
					agentId={agentId}
					onClose={() => {
						setSigningIn(null);
						void refresh();
					}}
				/>
			) : null}
			<ConfirmDialog
				open={removing !== null}
				title={t("settings.connectors.removeTitle", { name: removing ? serverLabel(removing) : "" })}
				description={t("settings.harness.mcp.removeBody", { agent })}
				confirmLabel={t("settings.connectors.remove")}
				destructive
				busy={act.isPending}
				error={removing ? act.error?.message ?? null : null}
				onConfirm={() => { if (removing) act.mutate({ server: removing, action: { kind: "remove" } }); }}
				onOpenChange={(open) => { if (!open && !act.isPending) { setRemoving(null); act.reset(); } }}
			/>
			{adding ? <AddServerDialog agentId={agentId} hostId={hostId} onClose={(added) => { setAdding(false); if (added) void refresh(); }} /> : null}
		</div>
	);
}

function AddServerDialog({ agentId, hostId, onClose }: { agentId: AgentId; hostId?: string; onClose: (added: boolean) => void }) {
	const { t } = useTranslation();
	const [name, setName] = useState("");
	const [target, setTarget] = useState("");
	const add = useMutation({
		mutationFn: () => agentMcpApi.add(agentId, name.trim(), target.trim(), hostId),
		onSuccess: () => onClose(true),
	});
	return (
		<Dialog open onOpenChange={(open) => { if (!open && !add.isPending) onClose(false); }}>
			<DialogContent showCloseButton={false} className={cn(settingsDialogContentClass, "w-[min(480px,calc(100vw-24px))]")} aria-describedby={undefined}>
				<div className={cn(settingsDialogHeaderClass, "border-b-0 pb-0")}>
					<DialogTitle className="settings-dialog-title text-base">{t("settings.harness.mcp.addTitle", { agent: agentLabel(agentId) })}</DialogTitle>
				</div>
				<form
					onSubmit={(event) => {
						event.preventDefault();
						if (name.trim() && target.trim()) add.mutate();
					}}
				>
					<div className={cn(settingsDialogBodyClass, "gap-3")}>
						<div className="flex flex-col gap-1.5">
							<Label htmlFor="agent-mcp-name" className="text-control font-medium text-settings-label">{t("settings.harness.mcp.name")}</Label>
							<Input id="agent-mcp-name" autoFocus value={name} onChange={(event) => setName(event.target.value)} />
						</div>
						<div className="flex flex-col gap-1.5">
							<Label htmlFor="agent-mcp-target" className="text-control font-medium text-settings-label">{t("settings.harness.mcp.target")}</Label>
							<Input id="agent-mcp-target" className="font-mono text-xs" value={target} onChange={(event) => setTarget(event.target.value)} />
						</div>
						{add.error ? <p role="alert" className="text-caption leading-4 text-error">{add.error.message}</p> : null}
					</div>
					<div className={settingsDialogFooterClass}>
						<Button type="button" variant="secondary" disabled={add.isPending} onClick={() => onClose(false)}>{t("confirm.cancel")}</Button>
						<Button type="submit" variant="primary" disabled={!name.trim() || !target.trim() || add.isPending}>
							{add.isPending ? <Loader2 className="animate-spin" aria-hidden="true" /> : null}
							{t("settings.harness.mcp.addConfirm")}
						</Button>
					</div>
				</form>
			</DialogContent>
		</Dialog>
	);
}

// LADO fork (#162): what LADO sessions get from this list. Adopting moves a
// server out of the tool's own config, so it leaves the list above; this shows
// the adopted ones read-only and sends adopting to Local setup, which owns
// presence and audit. Only this computer's Claude Code and Codex: a remote host
// or another agent has no LADO setup, so nothing is asked or shown.
// docs/LJY-PRD/upstream-overlap.md §3.1.
const LADO_TOOLS = { "claude-code": "lado.setup.connectors.noticeClaude", codex: "lado.setup.connectors.noticeCodex" } as const;

function LadoAdoptedServers({ agentId, hostId }: { agentId: AgentId; hostId?: string }) {
	const tool = !hostId && (agentId === "claude-code" || agentId === "codex") ? agentId : undefined;
	if (!tool) return null;
	return <LadoAdoptedServersFor tool={tool} />;
}

function LadoAdoptedServersFor({ tool }: { tool: keyof typeof LADO_TOOLS }) {
	const { t } = useTranslation();
	const openGlobalSettings = useUiStore((state) => state.openGlobalSettings);
	const inventory = useLadoSetupInventory();
	// A failed or pending inventory hides only the group; the notice stays.
	const adopted = (inventory.data?.items ?? []).filter((item) => item.kind === "mcp_server" && item.tool === tool);
	return (
		<>
			<div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-1.5">
				<p className="min-w-0 flex-1 text-pretty text-xs leading-4 text-settings-muted">{t(LADO_TOOLS[tool])}</p>
				<Button type="button" variant="secondary" size="sm" onClick={() => openGlobalSettings("localSetup")}>{t("lado.setup.connectors.open")}</Button>
			</div>
			{adopted.length > 0 ? (
				<div className="flex min-w-0 max-w-full flex-col gap-1.5">
					<HarnessDetailGroup title={t("lado.setup.connectors.adopted")}>
						{adopted.map((item) => (
							<HarnessDetailRow key={item.itemId} label={item.name} description={t("lado.setup.connectors.version", { number: item.version })}>
								<HarnessStateText tone={item.global === "on" ? "ok" : "off"}>{t(item.global === "on" ? "lado.setup.connectors.globalOn" : "lado.setup.connectors.globalOff")}</HarnessStateText>
							</HarnessDetailRow>
						))}
					</HarnessDetailGroup>
					<p className="text-pretty text-xs leading-4 text-settings-muted">{t("lado.setup.connectors.note")}</p>
				</div>
			) : null}
		</>
	);
}
