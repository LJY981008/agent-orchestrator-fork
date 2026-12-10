// LADO fork (#155): a refused model change of an approved run says why, in the
// app's language, on both settings paths, and stays past the effort write that
// may follow it.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { appI18n } from "../i18n";
import { chatFixtureEmpty } from "../lib/chat-fixture";
import { LadoApiError } from "../lib/lado";
import { ladoErrorText } from "../lib/lado-errors";

const { getMock, postMock, patchMock } = vi.hoisted(() => ({ getMock: vi.fn(), postMock: vi.fn(), patchMock: vi.fn() }));
// Only the client is replaced: the real apiErrorCode, apiErrorDetails and
// apiErrorMessage read the daemon's error envelope.
vi.mock("../lib/api-client", async (importOriginal) => ({
	...await importOriginal<typeof import("../lib/api-client")>(),
	apiClient: { GET: getMock, POST: postMock, PATCH: patchMock },
}));

import { conversationConfigOptionsQueryKey, conversationQueryKey, useConversationCommands, useConversationConfigOptions } from "./useConversation";

const modelRefusal = (sessionId: string) => ({
	code: "LADO_EXECUTION_FIXED",
	message: "This session runs an approved LADO task: its model stays as LADO started it.",
	details: { sessionId, change: "model" },
});
const modelFixed = () => appI18n.t("lado.error.modelFixed");

function newClient() {
	return new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
}

function wrapperFor(client: QueryClient) {
	return ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function seedSnapshot(client: QueryClient, sessionId: string, settings: Record<string, unknown>) {
	client.setQueryData(conversationQueryKey(sessionId), {
		pages: [{ ...chatFixtureEmpty, sessionId, settings }],
		pageParams: [undefined],
	});
}

beforeEach(() => {
	getMock.mockReset();
	postMock.mockReset();
	patchMock.mockReset();
	getMock.mockResolvedValue({ data: undefined, error: undefined });
});

type Commands = { current: ReturnType<typeof useConversationCommands> };

// Picks settings and waits for the daemon's answer to land.
async function pick(result: Commands, settings: Parameters<Commands["current"]["chooseSettings"]>[0]) {
	const calls = patchMock.mock.calls.length;
	act(() => result.current.chooseSettings(settings));
	await waitFor(() => expect(patchMock).toHaveBeenCalledTimes(calls + 1));
	await waitFor(() => expect(result.current.choosingSettings).toBe(false));
}

describe("turn settings model refusal", () => {
	function renderCommands(client: QueryClient, sessionId = "lado-1") {
		return renderHook(({ id }) => useConversationCommands(id), { wrapper: wrapperFor(client), initialProps: { id: sessionId } });
	}

	it("says the model is fixed, and keeps saying it past an effort write that succeeds", async () => {
		const client = newClient();
		seedSnapshot(client, "lado-1", { model: "gpt-5.5", reasoningEffort: "high" });
		const { result } = renderCommands(client);

		patchMock.mockResolvedValueOnce({ data: undefined, error: modelRefusal("lado-1") });
		await pick(result, { model: "gpt-5.4", reasoningEffort: "high" });
		await waitFor(() => expect(result.current.error).toBe(modelFixed()));

		// The background refresh brings back the saved model; an effort pick on it succeeds.
		seedSnapshot(client, "lado-1", { model: "gpt-5.5", reasoningEffort: "high" });
		patchMock.mockResolvedValueOnce({ data: { model: "gpt-5.5", reasoningEffort: "low" }, error: undefined });
		await pick(result, { model: "gpt-5.5", reasoningEffort: "low" });
		expect(result.current.error).toBe(modelFixed());
	});

	it("lets a failed send lead the refusal", async () => {
		const client = newClient();
		seedSnapshot(client, "lado-1", { model: "gpt-5.5" });
		const { result } = renderCommands(client);
		patchMock.mockResolvedValueOnce({ data: undefined, error: modelRefusal("lado-1") });
		await pick(result, { model: "gpt-5.4" });
		await waitFor(() => expect(result.current.error).toBe(modelFixed()));

		postMock.mockResolvedValueOnce({ data: undefined, error: { code: "CHAT_TURN_FAILED", message: "The agent could not start the turn." } });
		await act(async () => {
			await result.current.send("hello").catch(() => undefined);
		});
		await waitFor(() => expect(result.current.error).toBe("The agent could not start the turn."));
	});

	it("drops the refusal in another session", async () => {
		const client = newClient();
		seedSnapshot(client, "lado-1", { model: "gpt-5.5", reasoningEffort: "high" });
		const { result, rerender } = renderCommands(client);
		patchMock.mockResolvedValueOnce({ data: undefined, error: modelRefusal("lado-1") });
		await pick(result, { model: "gpt-5.4", reasoningEffort: "high" });
		seedSnapshot(client, "lado-1", { model: "gpt-5.5", reasoningEffort: "high" });
		patchMock.mockResolvedValueOnce({ data: { model: "gpt-5.5", reasoningEffort: "low" }, error: undefined });
		await pick(result, { model: "gpt-5.5", reasoningEffort: "low" });
		await waitFor(() => expect(result.current.error).toBe(modelFixed()));

		rerender({ id: "other-2" });
		expect(result.current.error).toBeUndefined();
	});
});

describe("config option model refusal", () => {
	const catalog = (model: string, effort = "high", mode = "acceptEdits") => [
		{ id: "model", name: "Model", category: "model", type: "select", currentValue: model, choices: [{ value: "opus", name: "Opus" }, { value: "sonnet", name: "Sonnet" }] },
		{ id: "effort", name: "Effort", category: "thought_level", type: "select", currentValue: effort, choices: [{ value: "low", name: "Low" }, { value: "high", name: "High" }] },
		{ id: "mode", name: "Mode", category: "mode", type: "select", currentValue: mode, choices: [{ value: "acceptEdits", name: "Accept edits" }, { value: "bypassPermissions", name: "Bypass" }] },
	];

	function renderOptions(client: QueryClient, sessionId = "lado-1") {
		client.setQueryData(conversationConfigOptionsQueryKey(sessionId), catalog("opus"));
		return renderHook(({ id }) => useConversationConfigOptions(id, false), { wrapper: wrapperFor(client), initialProps: { id: sessionId } });
	}

	it("says the model is fixed past an overlapping effort write, and the picker goes back", async () => {
		const client = newClient();
		const { result } = renderOptions(client);
		patchMock
			.mockResolvedValueOnce({ data: undefined, error: modelRefusal("lado-1") })
			.mockResolvedValueOnce({ data: { options: catalog("opus", "low") }, error: undefined });

		let modelWrite!: Promise<unknown>;
		let effortWrite!: Promise<unknown>;
		act(() => {
			modelWrite = result.current.setOption("model", { value: "sonnet" }).catch(() => undefined);
			effortWrite = result.current.setOption("effort", { value: "low" });
		});
		await act(async () => {
			await modelWrite;
			await effortWrite;
		});
		await waitFor(() => expect(result.current.pending).toBe(false));
		expect(result.current.error).toBe(modelFixed());
		expect(result.current.options.find((option) => option.id === "model")?.currentValue).toBe("opus");

		// The next model pick asks again, and its success clears the words.
		patchMock.mockResolvedValueOnce({ data: { options: catalog("opus", "low") }, error: undefined });
		await act(async () => {
			await result.current.setOption("model", { value: "opus" });
		});
		expect(result.current.error).toBeUndefined();
	});

	it("words an approval above the ceiling, and leaves other errors as the daemon wrote them", async () => {
		const client = newClient();
		const { result } = renderOptions(client);
		const ceiling = { code: "LADO_APPROVAL_ABOVE_CEILING", message: "daemon words", details: { sessionId: "lado-1", mode: "bypassPermissions", ceiling: "auto" } };
		patchMock.mockResolvedValueOnce({ data: undefined, error: ceiling });
		await act(async () => {
			await result.current.setOption("mode", { value: "bypassPermissions" }).catch(() => undefined);
		});
		const expected = ladoErrorText(appI18n.t, new LadoApiError(ceiling.message, ceiling.code, ceiling.details));
		expect(expected).not.toBe("daemon words");
		await waitFor(() => expect(result.current.error).toBe(expected));

		patchMock.mockResolvedValueOnce({ data: undefined, error: { code: "CHAT_CONFIG_OPTION_FAILED", message: "The agent refused the option." } });
		await act(async () => {
			await result.current.setOption("effort", { value: "low" }).catch(() => undefined);
		});
		await waitFor(() => expect(result.current.error).toBe("The agent refused the option."));
	});
});
