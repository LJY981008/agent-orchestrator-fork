import { describe, expect, it } from "vitest";
import { createFullAppI18n } from "../i18n/all-messages";
import { type LadoApprovalHeadline, ladoApprovalHeadlineOf, ladoApprovalHeadlineText } from "./lado-approval-headline";

// The same rule as backend/internal/domain/lado_approval_headline.go; the
// integration step checks both against the shared fixture.
const cases: { name: string; summary: string; detail?: Record<string, unknown>; want: LadoApprovalHeadline }[] = [
	{
		name: "Claude Bash with the description the agent wrote",
		summary: "git status --short",
		detail: { protocol: "acp", toolKind: "execute", toolName: "Bash", input: { command: "git status --short", description: "Check what changed" } },
		want: { source: "purpose", kind: "command", target: "git", purpose: "Check what changed" },
	},
	{
		name: "Bash pipeline: env prefix, sudo, a URL and more than three programs",
		summary: "pipeline",
		detail: {
			toolKind: "execute",
			toolName: "Bash",
			input: { command: "FOO=1 sudo env BAR=2 /usr/bin/curl -s https://api.example.com:8443/x | jq .a && grep b file; sort out\nuniq -c || jq ." },
		},
		want: { source: "derived", kind: "command", target: "curl, jq, grep +2 · api.example.com", purpose: "" },
	},
	{
		name: "Bash whose input the daemon capped falls back to the summary",
		summary: "npm test -- --run",
		detail: { toolKind: "execute", toolName: "Bash", input: { truncated: true, bytes: 120000, note: "input exceeded the cap" } },
		want: { source: "derived", kind: "command", target: "npm", purpose: "" },
	},
	{
		name: "Codex command with a reason",
		summary: "Clean the build output",
		detail: { method: "item/commandExecution/requestApproval", command: "rm -rf dist", rawCommand: "bash -lc 'rm -rf dist'", cwd: "/w", itemId: "i1", reason: "Clean the build output" },
		want: { source: "reason", kind: "command", target: "rm", purpose: "Clean the build output" },
	},
	{
		name: "Codex command without a reason",
		summary: "Run npm test",
		detail: { method: "item/commandExecution/requestApproval", command: "npm test", rawCommand: "bash -lc 'npm test'", cwd: "/w", itemId: "i2" },
		want: { source: "derived", kind: "command", target: "npm", purpose: "" },
	},
	{
		name: "Codex file change without a reason has no target",
		summary: "Apply file changes",
		detail: { method: "item/fileChange/requestApproval", itemId: "i3" },
		want: { source: "", kind: "edit", target: "", purpose: "" },
	},
	{
		name: "Codex permissions approval",
		summary: "Approval required",
		detail: { method: "item/permissions/requestApproval", itemId: "i4" },
		want: { source: "", kind: "other", target: "", purpose: "" },
	},
	{
		name: "Edit names the file",
		summary: "Edit src/app.ts",
		detail: { toolKind: "edit", toolName: "Edit", input: { file_path: "/repo/src/app.ts", old_string: "a", new_string: "b" } },
		want: { source: "derived", kind: "edit", target: "/repo/src/app.ts", purpose: "" },
	},
	{
		name: "WebFetch names the host",
		summary: "Fetch",
		detail: { toolKind: "fetch", toolName: "WebFetch", input: { url: "https://docs.example.org/a/b?c=1", prompt: "read" } },
		want: { source: "derived", kind: "fetch", target: "docs.example.org", purpose: "" },
	},
	{
		name: "MCP tool with a query",
		summary: "mcp__claude-in-chrome__find",
		detail: { toolName: "mcp__claude-in-chrome__find", input: { query: "the login button\nsecond line" } },
		want: { source: "derived", kind: "mcp", target: "claude-in-chrome/find — the login button", purpose: "" },
	},
	{
		name: "no detail and a generic summary",
		summary: "Permission required",
		want: { source: "", kind: "other", target: "", purpose: "" },
	},
	{
		name: "a description longer than 120 characters ends in an ellipsis",
		summary: "ls",
		detail: { toolName: "Bash", input: { command: "ls", description: "a".repeat(130) } },
		want: { source: "purpose", kind: "command", target: "ls", purpose: `${"a".repeat(119)}…` },
	},
	{
		name: "a description of several lines keeps its first",
		summary: "ls",
		detail: { toolName: "Bash", input: { command: "ls", description: "  List the files  \nthen more" } },
		want: { source: "purpose", kind: "command", target: "ls", purpose: "List the files" },
	},
	{
		name: "a command alone, with no tool, is a command",
		summary: "Run npm test",
		detail: { command: "npm test" },
		want: { source: "derived", kind: "command", target: "npm", purpose: "" },
	},
	{
		name: "the provider's tool name stands in for the tool name",
		summary: "Read",
		detail: { providerToolName: "Read", input: { file_path: "/repo/README.md" } },
		want: { source: "derived", kind: "read", target: "/repo/README.md", purpose: "" },
	},
	{
		name: "an MCP argument longer than 60 characters is cut",
		summary: "mcp",
		detail: { toolName: "mcp__docs__search", input: { text: "b".repeat(70) } },
		want: { source: "derived", kind: "mcp", target: `docs/search — ${"b".repeat(59)}…`, purpose: "" },
	},
];

describe("ladoApprovalHeadlineOf", () => {
	it.each(cases)("$name", ({ summary, detail, want }) => {
		expect(ladoApprovalHeadlineOf(summary, detail)).toEqual(want);
	});

	it("reads a detail that is not an object, or an input that is not one, as empty", () => {
		expect(ladoApprovalHeadlineOf("Permission required", ["x"] as unknown as Record<string, unknown>)).toEqual({ source: "", kind: "other", target: "", purpose: "" });
		expect(ladoApprovalHeadlineOf("ls -la", { toolName: "Bash", input: "ls -la" })).toEqual({ source: "derived", kind: "command", target: "ls", purpose: "" });
	});
});

describe("ladoApprovalHeadlineText", () => {
	const derived = (kind: LadoApprovalHeadline["kind"], target: string): LadoApprovalHeadline => ({ source: "derived", kind, target, purpose: "" });

	it("says the tool and its target in the app's language", () => {
		const en = createFullAppI18n("en").t;
		expect(ladoApprovalHeadlineText(en, derived("command", "git"))).toBe("Run: git");
		expect(ladoApprovalHeadlineText(en, derived("edit", "a.ts"))).toBe("Edit: a.ts");
		expect(ladoApprovalHeadlineText(en, derived("read", "a.ts"))).toBe("Read: a.ts");
		expect(ladoApprovalHeadlineText(en, derived("fetch", "example.com"))).toBe("Fetch: example.com");
		expect(ladoApprovalHeadlineText(en, derived("mcp", "docs/search"))).toBe("MCP: docs/search");
		const ko = createFullAppI18n("ko").t;
		expect(ladoApprovalHeadlineText(ko, derived("command", "git"))).toBe("명령 실행: git");
		expect(ladoApprovalHeadlineText(ko, derived("edit", "a.ts"))).toBe("파일 변경: a.ts");
		expect(ladoApprovalHeadlineText(ko, derived("read", "a.ts"))).toBe("파일 읽기: a.ts");
		expect(ladoApprovalHeadlineText(ko, derived("fetch", "example.com"))).toBe("웹 가져오기: example.com");
		expect(ladoApprovalHeadlineText(ko, derived("mcp", "docs/search"))).toBe("MCP 도구: docs/search");
	});

	it("keeps the agent's purpose as written and says nothing without a headline", () => {
		const en = createFullAppI18n("en").t;
		expect(ladoApprovalHeadlineText(en, { source: "purpose", kind: "command", target: "git", purpose: "Check *what* changed" })).toBe("Check *what* changed");
		expect(ladoApprovalHeadlineText(en, { source: "reason", kind: "edit", target: "", purpose: "Fix the build" })).toBe("Fix the build");
		expect(ladoApprovalHeadlineText(en, { source: "", kind: "other", target: "", purpose: "" })).toBe("");
	});
});
