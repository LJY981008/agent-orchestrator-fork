// LADO fork: an approval's one-line headline (issue #192,
// docs/LJY-PRD/adr/0019-ask-list.md). The purpose the agent wrote for the
// call (Codex's `reason`, a Claude tool's `input.description`) comes first;
// without one, the kind of tool and what it acts on (the programs a command
// runs, the file, the host, the MCP tool) make the line. The daemon builds the
// same headline into a chat approval's Ask question
// (backend/internal/domain/lado_approval_headline.go); both follow one rule,
// checked against backend/internal/domain/testdata/lado_approval_headline_cases.json.
import type { TFunction } from "i18next";

/** Where the headline came from: the agent's reason, the tool call's description, the tool and its target, or nothing. */
export type LadoApprovalHeadlineSource = "reason" | "purpose" | "derived" | "";

export type LadoApprovalHeadlineKind = "command" | "edit" | "read" | "fetch" | "mcp" | "other";

export interface LadoApprovalHeadline {
	source: LadoApprovalHeadlineSource;
	kind: LadoApprovalHeadlineKind;
	target: string;
	purpose: string;
}

/** The longest purpose kept, in characters; a longer one ends in "…". */
export const LADO_APPROVAL_PURPOSE_MAX = 120;
/** The longest MCP argument kept after the tool's name. */
export const LADO_APPROVAL_MCP_ARG_MAX = 60;
/** How many programs a command's headline names before "+N". */
export const LADO_APPROVAL_PROGRAMS_MAX = 3;

type JsonObject = Record<string, unknown>;

function objectOf(value: unknown): JsonObject {
	return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as JsonObject) : {};
}

/** A string with something in it, or undefined. */
function textOf(value: unknown): string | undefined {
	return typeof value === "string" && value.trim() !== "" ? value : undefined;
}

/** The first of the values with something in it. */
function firstText(...values: unknown[]): string | undefined {
	for (const value of values) {
		const text = textOf(value);
		if (text !== undefined) return text;
	}
	return undefined;
}

/** The first line, trimmed, cut to `max` characters (the last one "…"). */
function firstLine(text: string, max: number): string {
	const line = (text.trim().split("\n")[0] ?? "").trim();
	const chars = Array.from(line);
	return chars.length > max ? `${chars.slice(0, max - 1).join("")}…` : line;
}

/** The host name of an http(s) URL in lower case, without a port or IPv6 brackets; undefined for anything else. */
function hostOf(url: string): string | undefined {
	try {
		const parsed = new URL(url.trim());
		if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return undefined;
		const host = parsed.hostname.replace(/^\[(.*)\]$/, "$1");
		return host || undefined;
	} catch {
		return undefined;
	}
}

/** The last element of a path the way Go's path.Base reads it: trailing slashes dropped, "/" for slashes only. */
function baseName(word: string): string {
	const trimmed = word.replace(/\/+$/, "");
	if (trimmed === "") return "/";
	return trimmed.slice(trimmed.lastIndexOf("/") + 1);
}

const ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;

/** The programs a shell command runs, in order, once each: "git, grep, curl +2 · example.com". */
function commandTarget(command: string): string {
	const names: string[] = [];
	for (const segment of command.split(/\|\||&&|[|;\n]/)) {
		const words = segment.trim().split(/\s+/).filter(Boolean);
		const word = words.find((candidate) => !ASSIGNMENT.test(candidate) && candidate !== "sudo" && candidate !== "env");
		if (!word) continue;
		const name = baseName(word);
		if (name && name !== "." && name !== "/" && !names.includes(name)) names.push(name);
	}
	let programs = names.slice(0, LADO_APPROVAL_PROGRAMS_MAX).join(", ");
	if (names.length > LADO_APPROVAL_PROGRAMS_MAX) programs += ` +${names.length - LADO_APPROVAL_PROGRAMS_MAX}`;
	const url = /https?:\/\/[^\s"'`<>]+/.exec(command)?.[0];
	const host = url ? hostOf(url) : undefined;
	if (!host) return programs;
	return programs ? `${programs} · ${host}` : host;
}

function kindOf(detail: JsonObject, toolName: string | undefined, toolKind: string | undefined): { kind: LadoApprovalHeadlineKind; byTool: boolean } {
	const method = detail.method;
	if (toolName?.startsWith("mcp__")) return { kind: "mcp", byTool: true };
	if (toolKind === "execute" || toolName === "Bash" || method === "item/commandExecution/requestApproval") return { kind: "command", byTool: true };
	if (toolName === undefined && toolKind === undefined && textOf(detail.command) !== undefined) return { kind: "command", byTool: false };
	if (
		toolKind === "edit" ||
		toolKind === "delete" ||
		toolKind === "move" ||
		toolName === "Edit" ||
		toolName === "Write" ||
		toolName === "MultiEdit" ||
		toolName === "NotebookEdit" ||
		method === "item/fileChange/requestApproval"
	) {
		return { kind: "edit", byTool: true };
	}
	if (toolKind === "read" || toolKind === "search" || toolName === "Read" || toolName === "Grep" || toolName === "Glob") return { kind: "read", byTool: true };
	if (toolKind === "fetch" || toolName === "WebFetch" || toolName === "WebSearch") return { kind: "fetch", byTool: true };
	return { kind: "other", byTool: false };
}

function mcpTarget(toolName: string, input: JsonObject): string {
	const rest = toolName.slice("mcp__".length);
	const split = rest.indexOf("__");
	const name = split < 0 ? rest : `${rest.slice(0, split)}/${rest.slice(split + 2)}`;
	const argument = firstText(input.query, input.url, input.path, input.text);
	return argument ? `${name} — ${firstLine(argument, LADO_APPROVAL_MCP_ARG_MAX)}` : name;
}

/** An approval's headline from its summary and detail (the activity's `detail`, a JSON object). */
export function ladoApprovalHeadlineOf(summary: string, detail: Record<string, unknown> | undefined): LadoApprovalHeadline {
	const fields = objectOf(detail);
	const input = objectOf(fields.input);
	// A blank value counts as missing, so a blank toolName falls back to providerToolName.
	const toolName = firstText(fields.toolName, fields.providerToolName);
	const toolKind = textOf(fields.toolKind);
	const { kind, byTool } = kindOf(fields, toolName, toolKind);

	let target = "";
	switch (kind) {
		case "command": {
			const command = firstText(input.command, fields.command, byTool ? summary : undefined);
			target = command ? commandTarget(command) : "";
			break;
		}
		case "edit":
		case "read":
			target = firstText(input.file_path, input.notebook_path, input.path, input.pattern) ?? "";
			break;
		case "fetch": {
			const url = textOf(input.url);
			target = (url ? hostOf(url) : undefined) ?? textOf(input.query) ?? "";
			break;
		}
		case "mcp":
			target = mcpTarget(toolName ?? "", input);
			break;
		case "other":
			break;
	}

	const reason = textOf(fields.reason);
	const description = reason === undefined ? textOf(input.description) : undefined;
	const purposeText = reason ?? description;
	if (purposeText !== undefined) {
		return { source: reason !== undefined ? "reason" : "purpose", kind, target, purpose: firstLine(purposeText, LADO_APPROVAL_PURPOSE_MAX) };
	}
	return { source: target ? "derived" : "", kind, target, purpose: "" };
}

/** The headline as one line in the app's language; empty when the approval has none. */
export function ladoApprovalHeadlineText(t: TFunction, headline: LadoApprovalHeadline): string {
	if (headline.source === "reason" || headline.source === "purpose") return headline.purpose;
	if (headline.source !== "derived") return "";
	switch (headline.kind) {
		case "command":
			return t("lado.approvalHeadline.command", { target: headline.target });
		case "edit":
			return t("lado.approvalHeadline.edit", { target: headline.target });
		case "read":
			return t("lado.approvalHeadline.read", { target: headline.target });
		case "fetch":
			return t("lado.approvalHeadline.fetch", { target: headline.target });
		case "mcp":
			return t("lado.approvalHeadline.mcp", { target: headline.target });
		default:
			return "";
	}
}
