import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as lado from "../../lib/lado";
import { LadoVerifySkillCard } from "./LadoVerifySkillCard";

vi.mock("../../lib/lado", async (original) => ({
	...(await original<typeof import("../../lib/lado")>()),
	fetchLadoVerifySkill: vi.fn(),
	createLadoTask: vi.fn(),
}));

const foundRepo: lado.LadoVerifySkillRepo = { repo: "github:acme/demo", folder: "", path: ".claude/skills/verify/SKILL.md" };
const missingRepo: lado.LadoVerifySkillRepo = { repo: "github:acme/api", folder: "", path: "" };
const unreadRepo: lado.LadoVerifySkillRepo = { repo: "gitlab:group/web@gitlab.example.com", folder: "", path: "", error: "git ls-tree: exit status 128" };

const taskText = [
	"Create a verify skill — acme/api",
	"",
	"Add .claude/skills/verify/SKILL.md to this repository: a skill that tells an agent how to check a change by running it.",
	"",
	"- Start the app: the commands, ports, settings and test data or accounts it needs.",
	"- Drive it: the screens, commands or requests that reach the changed behavior.",
	"- Check the result: what to look at, and which screenshots or logs to keep as evidence.",
	"",
	"Keep it short and runnable. LADO's workers run it before they open a pull request.",
].join("\n");

const note = "Create task opens an issue in the project's tracker. LADO plans it for your approval, and a worker adds the skill in a pull request.";

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoVerifySkillCard projectId="demo" />
		</QueryClientProvider>,
	);
}

function rowOf(label: string): HTMLElement {
	const row = screen.getAllByTestId("lado-verify-skill-repository").find((element) => element.textContent?.startsWith(label));
	if (!row) throw new Error(`no row for ${label}`);
	return row;
}

// LADO fork: Project settings → LADO → Verify skill (issue #123).
describe("LadoVerifySkillCard", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(lado.fetchLadoVerifySkill).mockResolvedValue({ repositories: [foundRepo, missingRepo, unreadRepo] });
	});

	afterEach(cleanup);

	it("names the skill a repository holds, offers one where it is missing and says where it could not read", async () => {
		renderCard();

		expect(await screen.findByRole("heading", { name: "Verify skill" })).toBeInTheDocument();
		await waitFor(() => expect(screen.getAllByTestId("lado-verify-skill-repository")).toHaveLength(3));
		expect(lado.fetchLadoVerifySkill).toHaveBeenCalledWith("demo");

		const found = rowOf("acme/demo");
		expect(found).toHaveAttribute("data-state", "found");
		expect(within(found).getByText("Found")).toBeInTheDocument();
		expect(within(found).getByText(".claude/skills/verify/SKILL.md")).toHaveClass("font-mono");
		expect(within(found).queryByRole("button")).not.toBeInTheDocument();

		const missing = rowOf("acme/api");
		expect(missing).toHaveAttribute("data-state", "missing");
		expect(within(missing).getByText("Missing")).toBeInTheDocument();
		expect(within(missing).getByText("The base branch holds no verify skill.")).toBeInTheDocument();
		expect(within(missing).getByRole("button", { name: "Create task: add a verify skill to acme/api" })).toHaveTextContent("Create task");

		const unread = rowOf("group/web");
		expect(unread).toHaveAttribute("data-state", "unread");
		expect(within(unread).getByText("Could not read")).toBeInTheDocument();
		expect(within(unread).getByText("Could not read the base branch: git ls-tree: exit status 128")).toBeInTheDocument();
		expect(within(unread).queryByRole("button")).not.toBeInTheDocument();

		// The offer says before the click that it opens an issue in the tracker.
		expect(screen.getByTestId("lado-verify-skill-note")).toHaveTextContent(note);
	});

	it("names a workspace's repositories by their folders", async () => {
		vi.mocked(lado.fetchLadoVerifySkill).mockResolvedValue({
			repositories: [
				{ repo: "github:acme/back", folder: "back", path: ".agents/skills/verify/SKILL.md" },
				{ repo: "github:acme/front", folder: "front", path: "" },
			],
		});
		renderCard();

		await waitFor(() => expect(screen.getAllByTestId("lado-verify-skill-repository")).toHaveLength(2));
		expect(within(rowOf("back")).getByText(".agents/skills/verify/SKILL.md")).toBeInTheDocument();
		expect(within(rowOf("front")).getByRole("button", { name: "Create task: add a verify skill to front" })).toBeInTheDocument();
	});

	it("says no repository can be read when the list is empty", async () => {
		vi.mocked(lado.fetchLadoVerifySkill).mockResolvedValue({ repositories: [] });
		renderCard();

		expect(await screen.findByText("No repository LADO can read: none has an origin on a host LADO supports.")).toBeInTheDocument();
		expect(screen.queryByTestId("lado-verify-skill-repository")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-verify-skill-note")).not.toBeInTheDocument();
	});

	it("shows why the daemon could not answer", async () => {
		vi.mocked(lado.fetchLadoVerifySkill).mockRejectedValue(new lado.LadoApiError("project not found", "PROJECT_NOT_FOUND"));
		renderCard();

		expect(await screen.findByRole("alert")).toBeInTheDocument();
		expect(screen.queryByTestId("lado-verify-skill-repository")).not.toBeInTheDocument();
	});

	it("creates a LADO task with the prepared text in the repository that lacks the skill", async () => {
		const user = userEvent.setup();
		let answer!: (task: lado.LadoTask) => void;
		vi.mocked(lado.createLadoTask).mockReturnValue(new Promise((resolve) => (answer = resolve)));
		renderCard();

		const create = await screen.findByRole("button", { name: "Create task: add a verify skill to acme/api" });
		await user.click(create);

		expect(lado.createLadoTask).toHaveBeenCalledWith({ projectId: "demo", repository: "github:acme/api", text: taskText });
		await waitFor(() => expect(create).toBeDisabled());
		expect(create).toHaveTextContent("Creating…");

		answer({ id: "lado-task-1", issue: { ref: "github:acme/api#12" } } as lado.LadoTask);
		const missing = rowOf("acme/api");
		expect(await within(missing).findByText("Task created: github:acme/api#12")).toBeInTheDocument();
		expect(within(missing).queryByRole("button")).not.toBeInTheDocument();
		// No repository is left to offer, so the note goes too.
		expect(screen.queryByTestId("lado-verify-skill-note")).not.toBeInTheDocument();
	});

	it("shows a refused task under the card and keeps the offer", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.createLadoTask).mockRejectedValue(new Error("the tracker refused the issue"));
		renderCard();

		await user.click(await screen.findByRole("button", { name: "Create task: add a verify skill to acme/api" }));

		expect(await screen.findByRole("alert")).toBeInTheDocument();
		expect(within(rowOf("acme/api")).getByRole("button", { name: "Create task: add a verify skill to acme/api" })).toBeEnabled();
	});
});
