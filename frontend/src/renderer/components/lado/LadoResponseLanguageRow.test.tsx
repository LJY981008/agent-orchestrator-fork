import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { LadoDesktopSettings } from "../../../shared/lado-desktop";
import { appI18n } from "../../i18n";
import { aoBridge } from "../../lib/bridge";
import { useLocaleStore } from "../../stores/locale-store";
import { LadoResponseLanguageRow } from "./LadoResponseLanguageRow";

vi.mock("../../lib/bridge", () => ({
	aoBridge: { lado: { desktop: { get: vi.fn(), set: vi.fn() } }, uiSettings: { get: vi.fn(), set: vi.fn() } },
}));

const get = aoBridge.lado.desktop.get as ReturnType<typeof vi.fn>;
const set = aoBridge.lado.desktop.set as ReturnType<typeof vi.fn>;

function view(overrides: Partial<LadoDesktopSettings> = {}): LadoDesktopSettings {
	return {
		startAtLogin: { supported: true, enabled: false },
		keepRunning: { enabled: true, setByEnvironment: false },
		responseLanguage: "",
		...overrides,
	};
}

beforeEach(async () => {
	await appI18n.changeLanguage("en");
	useLocaleStore.setState({ locale: "ko", loaded: true, saving: false, saveError: false });
	get.mockReset();
	set.mockReset();
});

describe("LadoResponseLanguageRow", () => {
	it("renders nothing outside the desktop app", async () => {
		get.mockResolvedValue(null);
		const { container } = render(<LadoResponseLanguageRow />);
		await waitFor(() => expect(get).toHaveBeenCalled());
		expect(container).toBeEmptyDOMElement();
	});

	it("follows the app language by default and names the current one", async () => {
		get.mockResolvedValue(view());
		render(<LadoResponseLanguageRow />);
		const trigger = await screen.findByLabelText("Response language");
		expect(trigger).toHaveTextContent("Follow app language (now: 한국어)");
		expect(screen.getByText(/Applies to sessions that start or are restored afterwards/)).toBeInTheDocument();
	});

	it("shows a saved language", async () => {
		get.mockResolvedValue(view({ responseLanguage: "ja" }));
		render(<LadoResponseLanguageRow />);
		expect(await screen.findByLabelText("Response language")).toHaveTextContent("日本語");
	});

	it("saves a picked language and can go back to following the app", async () => {
		const user = userEvent.setup();
		get.mockResolvedValue(view());
		set.mockImplementation(async (patch: { responseLanguage: LadoDesktopSettings["responseLanguage"] }) =>
			view({ responseLanguage: patch.responseLanguage }),
		);
		render(<LadoResponseLanguageRow />);

		await user.click(await screen.findByLabelText("Response language"));
		await user.click(await screen.findByRole("menuitem", { name: "English" }));
		expect(set).toHaveBeenCalledWith({ responseLanguage: "en" });
		await waitFor(() => expect(screen.getByLabelText("Response language")).toHaveTextContent("English"));

		await user.click(screen.getByLabelText("Response language"));
		await user.click(await screen.findByRole("menuitem", { name: "Follow app language (now: 한국어)" }));
		expect(set).toHaveBeenLastCalledWith({ responseLanguage: "" });
	});

	it("reports a failed save and keeps the old value", async () => {
		const user = userEvent.setup();
		get.mockResolvedValue(view({ responseLanguage: "de" }));
		set.mockRejectedValue(new Error("denied"));
		render(<LadoResponseLanguageRow />);

		await user.click(await screen.findByLabelText("Response language"));
		await user.click(await screen.findByRole("menuitem", { name: "English" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("Could not save this setting.");
		expect(screen.getByLabelText("Response language")).toHaveTextContent("Deutsch");
	});
});
