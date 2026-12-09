import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test } from "vitest";
import type { LadoIssueChanges as LadoIssueChangesData } from "../../lib/lado";
import { LadoIssueChanges } from "./LadoIssueChanges";

afterEach(cleanup);

const none: LadoIssueChangesData = { titleChanged: false, bodyChanged: false, commentsAdded: [], commentsEdited: [], commentsRemoved: [] };

// LADO fork: what changed on the issue since the plan (#134).
test("a changed title folds away the title the plan saw", async () => {
	const user = userEvent.setup();
	render(<LadoIssueChanges changes={{ ...none, titleChanged: true, plannedTitle: "Add a login" }} />);
	const title = screen.getByTestId("lado-issue-changes-title");
	expect(title).toHaveTextContent("The title changed.");
	expect(screen.queryByText("Add a login")).not.toBeInTheDocument();
	await user.click(within(title).getByRole("button", { name: "As planned" }));
	expect(within(title).getByTestId("lado-issue-changes-planned")).toHaveTextContent("Add a login");
	expect(screen.queryByTestId("lado-issue-changes-body")).not.toBeInTheDocument();
	expect(screen.queryAllByTestId("lado-issue-change-comment")).toHaveLength(0);
});

test("a comment links to the tracker when it has an address, and an edited one keeps what the plan saw", async () => {
	const user = userEvent.setup();
	render(
		<LadoIssueChanges
			changes={{
				...none,
				commentsAdded: [{ id: "40", author: "orchestrator", createdAt: "2026-10-20T11:00:00Z", body: "Decision", url: "https://github.com/acme/demo/issues/12#issuecomment-40" }],
				commentsEdited: [{ id: "30", author: "ljy", createdAt: "2026-10-20T08:00:00Z", body: "Now", plannedBody: "Before" }],
			}}
		/>,
	);
	const [added, edited] = screen.getAllByTestId("lado-issue-change-comment");
	expect(within(added).getByRole("link")).toHaveAttribute("href", "https://github.com/acme/demo/issues/12#issuecomment-40");
	expect(within(added).queryByRole("button", { name: "As planned" })).not.toBeInTheDocument();
	expect(edited).toHaveTextContent("Now");
	expect(edited).not.toHaveTextContent("Before");
	await user.click(within(edited).getByRole("button", { name: "As planned" }));
	expect(edited).toHaveTextContent("Before");
});
