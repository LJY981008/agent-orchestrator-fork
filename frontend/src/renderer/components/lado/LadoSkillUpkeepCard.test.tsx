import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import * as notes from "../../lib/lado-skill-notes";
import { LadoSkillUpkeepCard } from "./LadoSkillUpkeepCard";

vi.mock("../../lib/lado-skill-notes", async (original) => ({
	...(await original<typeof import("../../lib/lado-skill-notes")>()),
	fetchLadoSkillNotes: vi.fn(),
	dismissLadoSkillNote: vi.fn(),
	createLadoSkillUpkeep: vi.fn(),
}));

const update: notes.LadoSkillNote = {
	id: 7,
	kind: "update",
	skill: "verify",
	wrong: "The dev server listens on 5173",
	right: "It listens on 5180 (frontend/vite.renderer.config.ts)",
	taskId: "lado-task-1",
	issueRef: "github:acme/demo#12",
	createdAt: "2026-12-20T09:00:00Z",
};
const candidate: notes.LadoSkillNote = {
	id: 8,
	kind: "candidate",
	skill: "log-watch",
	wrong: "How the production log watch picks its targets",
	taskId: "lado-task-2",
	createdAt: "2026-12-21T09:00:00Z",
};

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoSkillUpkeepCard projectId="demo" />
		</QueryClientProvider>,
	);
}

function itemOf(skill: string): HTMLElement {
	const item = screen.getAllByTestId("lado-skill-upkeep-item").find((element) => element.textContent?.includes(skill));
	if (!item) throw new Error(`no item for ${skill}`);
	return item;
}

// LADO fork: Project settings → LADO → Skill upkeep (issue #236).
describe("LadoSkillUpkeepCard", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [update, candidate], waiting: 2 });
	});

	afterEach(cleanup);

	it("lists the open items with their count, what is wrong and who reported them, and offers one upkeep task", async () => {
		renderCard();

		expect(await screen.findByRole("heading", { name: "Skill upkeep" })).toBeInTheDocument();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-item")).toHaveLength(2));
		expect(notes.fetchLadoSkillNotes).toHaveBeenCalledWith("demo", expect.anything());

		const summary = screen.getByTestId("lado-skill-upkeep-summary");
		expect(summary).toHaveTextContent("2 items to fix");
		expect(within(summary).getByTestId("lado-skill-upkeep-waiting")).toHaveTextContent("2 more wait for their work to merge");
		expect(within(summary).getByRole("button", { name: "Create upkeep task" })).toBeEnabled();
		expect(screen.getByTestId("lado-skill-upkeep-note")).toHaveTextContent(
			"Create upkeep task opens one issue in the project's tracker. The task fixes only the wrong statements or deletes a skill whole",
		);

		const fix = itemOf("verify");
		expect(fix).toHaveAttribute("data-kind", "update");
		expect(within(fix).getByText("Out of date")).toBeInTheDocument();
		expect(within(fix).getByText("verify")).toHaveClass("font-mono");
		expect(within(fix).getByTestId("lado-skill-upkeep-wrong")).toHaveTextContent("Wrong: The dev server listens on 5173");
		expect(within(fix).getByTestId("lado-skill-upkeep-right")).toHaveTextContent("Now: It listens on 5180 (frontend/vite.renderer.config.ts)");
		expect(within(fix).getByTestId("lado-skill-upkeep-source")).toHaveTextContent("Reported in github:acme/demo#12");

		// A candidate names what the skill would cover and has nothing right to say yet;
		// a task without an issue is named by its id.
		const proposed = itemOf("log-watch");
		expect(proposed).toHaveAttribute("data-kind", "candidate");
		expect(within(proposed).getByText("Skill candidate")).toBeInTheDocument();
		expect(within(proposed).getByTestId("lado-skill-upkeep-covers")).toHaveTextContent("How the production log watch picks its targets");
		expect(within(proposed).queryByTestId("lado-skill-upkeep-right")).not.toBeInTheDocument();
		expect(within(proposed).getByTestId("lado-skill-upkeep-source")).toHaveTextContent("Reported in lado-task-2");
	});

	it("dismisses one item and reads the items again", async () => {
		const user = userEvent.setup();
		vi.mocked(notes.dismissLadoSkillNote).mockResolvedValue(undefined);
		renderCard();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-item")).toHaveLength(2));
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [candidate], waiting: 2 });

		await user.click(within(itemOf("verify")).getByRole("button", { name: "Dismiss: verify" }));

		expect(notes.dismissLadoSkillNote).toHaveBeenCalledWith("demo", 7);
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-item")).toHaveLength(1));
		expect(screen.getByTestId("lado-skill-upkeep-summary")).toHaveTextContent("1 item to fix");
		expect(notes.createLadoSkillUpkeep).not.toHaveBeenCalled();
	});

	it("makes the upkeep task only on the button, then shows it in progress and offers no second one", async () => {
		const user = userEvent.setup();
		vi.mocked(notes.createLadoSkillUpkeep).mockResolvedValue({ taskId: "lado-task-9", items: 2 });
		renderCard();
		const button = await screen.findByRole("button", { name: "Create upkeep task" });
		expect(notes.createLadoSkillUpkeep).not.toHaveBeenCalled();
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [], waiting: 2, upkeepTaskId: "lado-task-9" });

		await user.click(button);

		expect(notes.createLadoSkillUpkeep).toHaveBeenCalledWith("demo");
		expect(await screen.findByTestId("lado-skill-upkeep-created")).toHaveTextContent("Upkeep task created (items: 2)");
		const progress = await screen.findByTestId("lado-skill-upkeep-in-progress");
		expect(progress).toHaveTextContent("An upkeep task is in progress. New items wait until it ends. lado-task-9");
		expect(screen.getByTestId("lado-skill-upkeep-summary")).toHaveTextContent("No skill upkeep items.");
		expect(screen.queryByRole("button", { name: "Create upkeep task" })).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-skill-upkeep-note")).not.toBeInTheDocument();
	});

	it("lists the open items beside an upkeep task in progress, without offering another", async () => {
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [candidate], waiting: 0, upkeepTaskId: "lado-task-9" });
		renderCard();

		await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-item")).toHaveLength(1));
		expect(screen.getByTestId("lado-skill-upkeep-in-progress")).toHaveAttribute("data-task-id", "lado-task-9");
		expect(screen.queryByTestId("lado-skill-upkeep-waiting")).not.toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Create upkeep task" })).not.toBeInTheDocument();
		expect(within(itemOf("log-watch")).getByRole("button", { name: "Dismiss: log-watch" })).toBeEnabled();
	});

	it("words the daemon's refusal of a second upkeep task and reads the items again", async () => {
		const user = userEvent.setup();
		vi.mocked(notes.createLadoSkillUpkeep).mockRejectedValue(new LadoApiError("A skill upkeep task is already open", "LADO_SKILL_UPKEEP_OPEN"));
		renderCard();
		const button = await screen.findByRole("button", { name: "Create upkeep task" });
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [update, candidate], waiting: 2, upkeepTaskId: "lado-task-3" });

		await user.click(button);

		expect(await screen.findByRole("alert")).toHaveTextContent("An upkeep task is already open. Finish or cancel it first.");
		expect(await screen.findByTestId("lado-skill-upkeep-in-progress")).toHaveAttribute("data-task-id", "lado-task-3");
		expect(screen.queryByTestId("lado-skill-upkeep-created")).not.toBeInTheDocument();
	});

	it("says when there is nothing to fix, and how many wait for their work to merge", async () => {
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [], waiting: 1 });
		renderCard();

		const summary = await screen.findByTestId("lado-skill-upkeep-summary");
		expect(summary).toHaveTextContent("No skill upkeep items.");
		expect(within(summary).getByTestId("lado-skill-upkeep-waiting")).toHaveTextContent("1 more waits for its work to merge");
		expect(screen.queryByTestId("lado-skill-upkeep-item")).not.toBeInTheDocument();
		expect(screen.queryByRole("button")).not.toBeInTheDocument();
	});

	it("says it could not load the items", async () => {
		vi.mocked(notes.fetchLadoSkillNotes).mockRejectedValue(new LadoApiError("Skill use failed", "LADO_SKILL_USE_FAILED"));
		renderCard();

		expect(await screen.findByRole("alert")).toHaveTextContent("Could not load skill upkeep items: LADO could not read or save skill use.");
	});

	// LADO fork (#239): a project with several repositories.
	describe("in a workspace", () => {
		const back: notes.LadoSkillNote = { ...update, id: 11, repo: "back" };
		const front: notes.LadoSkillNote = { ...candidate, id: 12, repo: "front" };
		const atRoot: notes.LadoSkillNote = { ...update, id: 13, skill: "release", repo: "." };
		const untold: notes.LadoSkillNote = { ...candidate, id: 14, skill: "deploy" };
		const workspace: notes.LadoSkillNotes = {
			open: [front, back, atRoot, untold],
			waiting: 1,
			repos: [
				{ repo: "front", open: 1, waiting: 0, blocked: "no_origin" },
				{ repo: "back", open: 1, waiting: 1 },
				{ repo: ".", open: 1, waiting: 0, blocked: "root" },
				{ repo: "", open: 1, waiting: 0, blocked: "unknown_repo" },
			],
			unread: ["infra"],
		};

		function group(repo: string): HTMLElement {
			const row = screen.getAllByTestId("lado-skill-upkeep-repo").find((element) => element.dataset.repo === repo);
			if (!row) throw new Error(`no group for ${repo}`);
			return row;
		}

		it("groups the items by repository, with a button only where an upkeep task can be made", async () => {
			vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue(workspace);
			renderCard();

			await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-repo")).toHaveLength(4));
			// Child folders by name, then the root folder, then the items no repository was told for.
			expect(screen.getAllByTestId("lado-skill-upkeep-repo").map((row) => row.dataset.repo)).toEqual(["back", "front", ".", ""]);
			expect(screen.getByTestId("lado-skill-upkeep-summary")).toHaveTextContent("4 items to fix");
			expect(within(screen.getByTestId("lado-skill-upkeep-summary")).queryByRole("button")).not.toBeInTheDocument();

			const backRow = group("back");
			expect(within(backRow).getByTestId("lado-skill-upkeep-repo-name")).toHaveTextContent("back");
			expect(within(backRow).getByTestId("lado-skill-upkeep-repo-name")).toHaveClass("font-mono");
			expect(backRow).toHaveTextContent("1 item to fix");
			expect(within(backRow).getByTestId("lado-skill-upkeep-waiting")).toHaveTextContent("1 more waits for its work to merge");
			expect(within(backRow).getByRole("button", { name: "Create upkeep task: back" })).toBeEnabled();
			// The group's items follow it.
			expect(backRow.compareDocumentPosition(itemOf("verify"))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);

			const frontRow = group("front");
			expect(within(frontRow).queryByRole("button")).not.toBeInTheDocument();
			expect(within(frontRow).getByTestId("lado-skill-upkeep-blocked")).toHaveAttribute("data-reason", "no_origin");
			expect(within(frontRow).getByTestId("lado-skill-upkeep-blocked")).toHaveTextContent("This repository has no GitHub or GitLab origin");

			const rootRow = group(".");
			expect(within(rootRow).getByTestId("lado-skill-upkeep-repo-name")).toHaveTextContent("Root folder");
			expect(within(rootRow).getByTestId("lado-skill-upkeep-repo-name")).not.toHaveClass("font-mono");
			expect(within(rootRow).queryByRole("button")).not.toBeInTheDocument();
			expect(within(rootRow).getByTestId("lado-skill-upkeep-blocked")).toHaveTextContent("The root folder has no tracker of its own");

			const untoldRow = group("");
			expect(within(untoldRow).getByTestId("lado-skill-upkeep-repo-name")).toHaveTextContent("Repository not known");
			expect(within(untoldRow).queryByRole("button")).not.toBeInTheDocument();
			expect(within(untoldRow).getByTestId("lado-skill-upkeep-blocked")).toHaveTextContent("Dismiss the ones that no longer apply");
			// An untold item can still be dismissed.
			expect(within(itemOf("deploy")).getByRole("button", { name: "Dismiss: deploy" })).toBeEnabled();

			const unread = screen.getByTestId("lado-skill-upkeep-unread");
			expect(unread).toHaveTextContent("Repositories LADO could not read the skills of");
			expect(within(unread).getByRole("status")).toHaveTextContent("infra");
			expect(screen.getByTestId("lado-skill-upkeep-note")).toHaveTextContent("opens one issue in that repository's tracker, for its items only");
		});

		it("makes one repository's upkeep task on its button and shows it in progress there", async () => {
			const user = userEvent.setup();
			vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue(workspace);
			vi.mocked(notes.createLadoSkillUpkeep).mockResolvedValue({ taskId: "lado-task-9", items: 1 });
			renderCard();
			const button = await screen.findByRole("button", { name: "Create upkeep task: back" });
			vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({
				...workspace,
				open: [front, atRoot, untold],
				repos: workspace.repos?.map((repo) => (repo.repo === "back" ? { ...repo, open: 0, upkeepTaskId: "lado-task-9" } : repo)),
			});

			await user.click(button);

			expect(notes.createLadoSkillUpkeep).toHaveBeenCalledWith("demo", "back");
			await waitFor(() => expect(within(group("back")).getByTestId("lado-skill-upkeep-created")).toHaveTextContent("Upkeep task created (items: 1)"));
			expect(within(group("back")).getByTestId("lado-skill-upkeep-in-progress")).toHaveAttribute("data-task-id", "lado-task-9");
			expect(within(group("front")).queryByTestId("lado-skill-upkeep-created")).not.toBeInTheDocument();
			expect(screen.queryByRole("button", { name: /^Create upkeep task/ })).not.toBeInTheDocument();
		});

		it("puts items of a repository it was not counted for with the untold ones", async () => {
			vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({
				open: [back, { ...candidate, id: 15, skill: "gone", repo: "old" }],
				waiting: 0,
				repos: [{ repo: "back", open: 1, waiting: 0 }],
			});
			renderCard();

			await waitFor(() => expect(screen.getAllByTestId("lado-skill-upkeep-repo")).toHaveLength(2));
			const untoldRow = group("");
			expect(untoldRow).toHaveAttribute("data-blocked", "unknown_repo");
			expect(untoldRow.compareDocumentPosition(itemOf("gone"))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
			expect(screen.queryByTestId("lado-skill-upkeep-unread")).not.toBeInTheDocument();
		});

		it("words the daemon's refusal of an upkeep task without a repository", async () => {
			const user = userEvent.setup();
			vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue(workspace);
			vi.mocked(notes.createLadoSkillUpkeep).mockRejectedValue(new LadoApiError("repo required", "LADO_SKILL_REPO_REQUIRED"));
			renderCard();

			await user.click(await screen.findByRole("button", { name: "Create upkeep task: back" }));

			expect(await screen.findByRole("alert")).toHaveTextContent("Choose the repository the upkeep task is for.");
		});
	});

	it("keeps the single-repository card when the response has no repositories", async () => {
		vi.mocked(notes.fetchLadoSkillNotes).mockResolvedValue({ open: [update], waiting: 0, repos: [], unread: [] });
		renderCard();

		expect(await screen.findByRole("button", { name: "Create upkeep task" })).toBeEnabled();
		expect(screen.queryByTestId("lado-skill-upkeep-repo")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-skill-upkeep-unread")).not.toBeInTheDocument();
	});
});
