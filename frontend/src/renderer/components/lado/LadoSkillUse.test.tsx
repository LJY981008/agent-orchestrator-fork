import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import * as skillUse from "../../lib/lado-skill-use";
import { LadoSkillUse } from "./LadoSkillUse";

// The daemon's answer is the contract's shape (issue #236); the block is
// tested against these mocked answers.
vi.mock("../../lib/lado-skill-use", async (original) => ({
	...await original<typeof import("../../lib/lado-skill-use")>(),
	fetchLadoSkillUse: vi.fn(),
}));

const SCANNED = "2026-10-27T09:00:00Z";

function session(fields: Partial<skillUse.LadoSkillUseSession> = {}): skillUse.LadoSkillUseSession {
	return { sessionId: "demo-7", role: "", scannedAt: SCANNED, skills: [], extra: [], ...fields };
}

function renderBlock(sessionId = "demo-7") {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoSkillUse sessionId={sessionId} />
		</QueryClientProvider>,
	);
}

function stateLine(element: HTMLElement, state: skillUse.LadoSkillUseState): HTMLElement | undefined {
	return within(element).queryAllByTestId("lado-skill-use-state").find((line) => line.dataset.state === state);
}

beforeEach(() => {
	vi.resetAllMocks();
	vi.useFakeTimers({ toFake: ["Date"] });
	vi.setSystemTime(new Date("2026-10-27T09:05:00Z"));
});

afterEach(() => {
	cleanup();
	vi.useRealTimers();
});

test("names each state's skills, when LADO last looked and what it cannot see", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockResolvedValue({
		sessions: [
			session({
				skills: [
					{ name: "verify", state: "read", path: ".agents/skills/verify/SKILL.md", how: "file_read", readAt: "2026-10-27T08:58:00Z" },
					{ name: "pr-description", state: "not_read" },
					{ name: "gone-skill", state: "unconfirmed" },
					{ name: "bug-triage", state: "read", how: "skill_tool", readAt: "2026-10-27T08:59:00Z" },
				],
			}),
		],
	});
	renderBlock();

	const block = await screen.findByTestId("lado-skill-use");
	expect(skillUse.fetchLadoSkillUse).toHaveBeenCalledWith("demo-7", expect.anything());
	expect(within(block).getByText("Skill use")).toBeInTheDocument();
	const [one] = within(block).getAllByTestId("lado-skill-use-session");
	// What needs a look comes first.
	expect(within(one!).getAllByTestId("lado-skill-use-state").map((line) => line.dataset.state)).toEqual(["not_read", "unconfirmed", "read"]);
	expect(stateLine(one!, "read")).toHaveTextContent("Read");
	expect(stateLine(one!, "read")).toHaveTextContent("verify, bug-triage");
	expect(stateLine(one!, "not_read")).toHaveTextContent("Not readpr-description");
	expect(stateLine(one!, "unconfirmed")).toHaveTextContent("Not confirmedgone-skill");
	// A run of one worker gets no role label, only when LADO looked.
	expect(within(one!).getByTestId("lado-skill-use-header").textContent).toMatch(/^Last checked 5m ago$/);
	// Subagents' reads do not count, and the block says so.
	expect(within(block).getByTestId("lado-skill-use-limits")).toHaveTextContent("subagent");
	expect(within(block).getByTestId("lado-skill-use-limits")).toHaveTextContent("does not block");
});

test("labels the sessions of a run in parts and says which one LADO has not read yet", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockResolvedValue({
		sessions: [
			session({ sessionId: "demo-8", role: "part", partId: "ui-use", skills: [{ name: "verify", state: "read" }] }),
			session({
				sessionId: "demo-9",
				role: "integration",
				scannedAt: undefined,
				skills: [{ name: "pr-description", state: "unconfirmed" }],
			}),
			session({
				sessionId: "demo-10",
				role: "part",
				partId: "core",
				problem: "transcript unreadable",
				skills: [{ name: "bug-triage", state: "unconfirmed" }],
			}),
		],
	});
	renderBlock("demo-9");

	const sessions = await screen.findAllByTestId("lado-skill-use-session");
	expect(sessions.map((element) => element.dataset.session)).toEqual(["demo-8", "demo-9", "demo-10"]);
	expect(within(sessions[0]!).getByTestId("lado-skill-use-header")).toHaveTextContent("Part ui-use · Last checked 5m ago");
	expect(within(sessions[1]!).getByTestId("lado-skill-use-header")).toHaveTextContent("Integration worker · Not checked yet");
	expect(within(sessions[2]!).getByTestId("lado-skill-use-header")).toHaveTextContent("Part core · Last checked 5m ago · transcript unreadable");
});

test("lists the skills a worker reported reading beyond the plan with what its transcript shows", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockResolvedValue({
		sessions: [
			session({
				skills: [{ name: "verify", state: "read" }],
				extra: [
					{ name: "ao-desktop-dev", state: "read" },
					{ name: "bug-triage", state: "not_read" },
				],
			}),
			// Only reported skills: still shown.
			session({ sessionId: "demo-8", role: "part", partId: "core", extra: [{ name: "dataviz", state: "unconfirmed" }] }),
		],
	});
	renderBlock();

	const extras = await screen.findAllByTestId("lado-skill-use-extra");
	expect(extras[0]).toHaveTextContent("Read beyond the plan: ao-desktop-dev (Read), bug-triage (Not read)");
	expect(extras[1]).toHaveTextContent("Read beyond the plan: dataviz (Not confirmed)");
	expect(stateLine(screen.getAllByTestId("lado-skill-use-session")[1]!, "read")).toBeUndefined();
});

// LADO fork (#239): in a project with several repositories each skill is
// named with its repository, the root folder's as ./name.
test("names each skill with its repository in a workspace", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockResolvedValue({
		sessions: [
			session({
				skills: [
					{ name: "verify", repo: "back", state: "read" },
					{ name: "verify", repo: "front", state: "not_read" },
					{ name: "release", repo: ".", state: "read" },
				],
				extra: [{ name: "dataviz", repo: "front", state: "unconfirmed" }],
			}),
		],
	});
	renderBlock();

	const [one] = await screen.findAllByTestId("lado-skill-use-session");
	expect(stateLine(one!, "read")).toHaveTextContent("back/verify, ./release");
	expect(stateLine(one!, "not_read")).toHaveTextContent("Not readfront/verify");
	expect(within(one!).getByTestId("lado-skill-use-extra")).toHaveTextContent("Read beyond the plan: front/dataviz (Not confirmed)");
});

test("shows nothing when no session has a named or reported skill", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockResolvedValue({ sessions: [session()] });
	const { container } = renderBlock();

	await waitFor(() => expect(skillUse.fetchLadoSkillUse).toHaveBeenCalled());
	await waitFor(() => expect(container).toBeEmptyDOMElement());
});

test("says when it could not load the skill use, without holding anything back", async () => {
	vi.mocked(skillUse.fetchLadoSkillUse).mockRejectedValue(new LadoApiError("database is locked", "LADO_SKILL_USE_FAILED"));
	renderBlock();

	const error = await screen.findByTestId("lado-skill-use-error");
	expect(error).toHaveTextContent(/^Could not load skill use: /);
	expect(screen.queryByTestId("lado-skill-use")).not.toBeInTheDocument();
});
