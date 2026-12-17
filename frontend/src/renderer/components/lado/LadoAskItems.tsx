// LADO fork: a worker's open questions under its row of the Ask tab's Workers
// list (issue #129). A needs-input question takes a written answer, which
// reaches the worker as a message the developer wrote; a chat request takes
// its own answer through the chat's approval card or question form. The
// question shows as the worker wrote it, through the chat's Markdown renderer
// (no raw HTML, images inert).
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AoError } from "../../../../../packages/shared/telemetry/ao-error";
import { formatTimeCompact } from "../../lib/format-time";
import { LadoApiError } from "../../lib/lado";
import { type LadoAsk, ladoAskActivity, useAnswerLadoAsk, useResolveLadoAsk } from "../../lib/lado-asks";
import { ladoErrorText } from "../../lib/lado-errors";
import { ChatMarkdown } from "../chat/ChatMarkdown";
import { ApprovalCard } from "../chat/ChatTimelineItems";
import { ElicitationDock } from "../chat/ElicitationDock";
import { Button } from "../ui/button";
import { Textarea } from "../ui/textarea";

/** The longest needs-input answer the daemon takes. */
export const LADO_ASK_ANSWER_MAX = 4000;

/** A question's issue, when it was asked and how often: "#129 · 3m ago · Times asked: 2". */
export function LadoAskMeta({ ask, name }: { ask: Pick<LadoAsk, "issue" | "lastAskedAt" | "repeatCount">; name?: string }) {
	const { t } = useTranslation();
	const parts = [
		name,
		ask.issue > 0 ? t("lado.ask.issue", { number: ask.issue }) : undefined,
		t("lado.ask.askedAt", { time: formatTimeCompact(ask.lastAskedAt) }),
		ask.repeatCount > 1 ? t("lado.ask.repeat", { n: ask.repeatCount }) : undefined,
	].filter((part): part is string => Boolean(part));
	return (
		<p className="truncate text-xs text-settings-muted" title={new Date(ask.lastAskedAt).toLocaleString()}>
			{parts.join(" · ")}
		</p>
	);
}

/** A worker's question as it wrote it. */
export function LadoAskQuestion({ text }: { text: string }) {
	return (
		<div className="min-w-0 select-text break-words" data-lado-ask-question="">
			<ChatMarkdown inertImages text={text} />
		</div>
	);
}

/** One worker's open questions, each with its answer. */
export function LadoAskItems({ asks, projectId, workerName, harness }: { asks: readonly LadoAsk[]; projectId: string; workerName: string; harness?: string }) {
	return (
		<ul className="flex min-w-0 flex-col gap-2" data-lado-asks="">
			{asks.map((ask) => (
				<li className="flex min-w-0 flex-col gap-1.5 rounded-(--radius-control) bg-settings-row px-2.5 py-2" data-lado-ask={ask.kind} key={`${ask.sessionId}/${ask.key}`}>
					<LadoAskMeta ask={ask} />
					{ask.kind === "needs_input" || ask.kind === "report_question" ? <LadoAskQuestion text={ask.question} /> : null}
					{ask.kind === "needs_input" ? (
						<NeedsInputAnswer ask={ask} projectId={projectId} workerName={workerName} />
					) : ask.kind === "chat_approval" ? (
						<ChatApprovalAnswer ask={ask} projectId={projectId} />
					) : ask.kind === "chat_input" ? (
						<ChatInputAnswer ask={ask} harness={harness} projectId={projectId} />
					) : null /* A done report's question (#191) is answered in its own section, never here. */}
				</li>
			))}
		</ul>
	);
}

function NeedsInputAnswer({ ask, projectId, workerName }: { ask: LadoAsk; projectId: string; workerName: string }) {
	const { t } = useTranslation();
	const [text, setText] = useState("");
	const answer = useAnswerLadoAsk(projectId);
	const resolve = useResolveLadoAsk(projectId);
	const busy = answer.isPending || resolve.isPending;
	const answerText = text.trim();
	const error = answer.error ?? resolve.error;
	// An answer that did not reach the worker left the question open: send it again.
	const deliveryFailed = answer.error instanceof LadoApiError && answer.error.code === "LADO_ASK_DELIVERY_FAILED";
	const send = () => {
		if (!answerText || busy) return;
		resolve.reset();
		answer.mutate({ projectId, sessionId: ask.sessionId, key: ask.key, text: answerText }, { onSuccess: () => setText("") });
	};
	return (
		<div className="flex flex-col gap-1.5">
			<Textarea
				aria-label={t("lado.ask.answerLabel", { name: workerName })}
				className="min-h-16 text-sm"
				data-field="textarea"
				disabled={busy}
				maxLength={LADO_ASK_ANSWER_MAX}
				onChange={(event) => setText(event.target.value)}
				onKeyDown={(event) => {
					if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
						event.preventDefault();
						send();
					}
				}}
				placeholder={t("lado.ask.answerPlaceholder")}
				rows={3}
				value={text}
			/>
			<div className="flex flex-wrap items-center gap-1">
				<Button disabled={!answerText || busy} onClick={send} size="xs" variant="primary">
					{deliveryFailed ? t("lado.ask.sendAgain") : t("lado.ask.send")}
				</Button>
				<Button
					disabled={busy}
					onClick={() => {
						answer.reset();
						resolve.mutate({ projectId, sessionId: ask.sessionId, key: ask.key });
					}}
					size="xs"
					variant="quiet"
				>
					{t("lado.ask.resolveWithoutSending")}
				</Button>
			</div>
			{error ? (
				<p className="text-xs text-destructive" role="alert">
					{ladoErrorText(t, error)}
				</p>
			) : null}
		</div>
	);
}

function ChatApprovalAnswer({ ask, projectId }: { ask: LadoAsk; projectId: string }) {
	const { t } = useTranslation();
	const answer = useAnswerLadoAsk(projectId);
	const activity = ladoAskActivity(ask);
	if (!activity) return <LadoAskQuestion text={ask.question} />;
	return (
		<div className="flex flex-col gap-1.5">
			<ApprovalCard
				activity={activity}
				busy={answer.isPending}
				onDecide={(_requestId, decisionId) => answer.mutate({ projectId, sessionId: ask.sessionId, key: ask.key, decisionId })}
			/>
			{answer.error ? (
				<p className="text-xs text-destructive" role="alert">
					{ladoErrorText(t, answer.error)}
				</p>
			) : null}
		</div>
	);
}

function ChatInputAnswer({ ask, harness, projectId }: { ask: LadoAsk; harness?: string; projectId: string }) {
	const { t } = useTranslation();
	const answer = useAnswerLadoAsk(projectId);
	const activity = ladoAskActivity(ask);
	if (!activity) return <LadoAskQuestion text={ask.question} />;
	return (
		<ElicitationDock
			activity={activity}
			harness={harness}
			onResolve={async (_requestId, action, content) => {
				try {
					await answer.mutateAsync({ projectId, sessionId: ask.sessionId, key: ask.key, action, ...(content ? { content } : {}) });
				} catch (reason) {
					// The form shows the error's message: the daemon's reason in the app's language.
					throw new AoError((reason instanceof LadoApiError && reason.code) || "LADO_ASK_ANSWER_FAILED", ladoErrorText(t, reason), { cause: reason });
				}
			}}
		/>
	);
}
