// LADO fork: a worker's open questions under its row of the Ask tab's Workers
// list (issue #129). A needs-input question takes a written answer, which
// reaches the worker as a message the developer wrote; a chat request takes
// its own answer through the chat's approval card or question form. The
// question shows as the worker wrote it, through the chat's Markdown renderer
// (no raw HTML, images inert). Since #192 a needs-input question leads with its
// first line as a title (a risk badge for "[risk]") and folds its background,
// keeping each line of the note on its own line, and a chat request's
// question leads with its headline over the original command, folded letter
// for letter and never through Markdown.
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import { AoError } from "../../../../../packages/shared/telemetry/ao-error";
import { formatTimeCompact } from "../../lib/format-time";
import { LadoApiError } from "../../lib/lado";
import { type LadoAsk, ladoAskActivity, ladoAskRecommendation, useAnswerLadoAsk, useResolveLadoAsk } from "../../lib/lado-asks";
import { ladoErrorText } from "../../lib/lado-errors";
import { ladoRoutineCategoryText, ladoRoutineReasonOf } from "../../lib/lado-routine";
import { LADO_QUESTION_REMARK_PLUGINS, splitLadoAskText, splitLadoQuestion } from "../../lib/lado-question";
import { ChatMarkdown } from "../chat/ChatMarkdown";
import { ApprovalCard } from "../chat/ChatTimelineItems";
import { CopyButton } from "../chat/CopyButton";
import { ElicitationDock, enumOptions, type PropertyEntry, questionForm, questionFormPrompt } from "../chat/ElicitationDock";
import { Badge } from "../ui/badge";
import { Button } from "../ui/button";
import { Textarea } from "../ui/textarea";
import type { ConversationActivity } from "../../types/conversation";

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

/** A worker's question as it wrote it, laid out by its kind. */
export function LadoAskQuestion({ text, kind }: { text: string; kind?: LadoAsk["kind"] }) {
	if (kind === "needs_input") return <LadoAskNeedsInputQuestion text={text} />;
	if (kind === "chat_approval" || kind === "chat_input") return <LadoAskChatQuestion text={text} />;
	return (
		<div className="min-w-0 select-text break-words" data-lado-ask-question="">
			<ChatMarkdown inertImages text={text} />
		</div>
	);
}

/** A needs-input question: its first line as the title, the options under it, the background folded. */
function LadoAskNeedsInputQuestion({ text }: { text: string }) {
	const { t } = useTranslation();
	const parts = splitLadoQuestion(text);
	// A note from before the format starts with a blank line: show it as written.
	if (!parts.title) return <LadoAskQuestion text={text} />;
	return (
		<div className="flex min-w-0 select-text flex-col gap-1 break-words" data-lado-ask-question="">
			<p className="flex min-w-0 flex-wrap items-baseline gap-1.5">
				{parts.risky ? (
					<Badge data-lado-ask-risky="" variant="error">
						{t("lado.ask.risky")}
					</Badge>
				) : null}
				<span className="min-w-0 text-sm font-semibold text-foreground" data-lado-ask-title="">
					{parts.title}
				</span>
			</p>
			{parts.body.trim() ? <ChatMarkdown inertImages remarkPlugins={LADO_QUESTION_REMARK_PLUGINS} text={parts.body} /> : null}
			{parts.background.trim() ? (
				<details className="min-w-0 text-xs text-settings-muted" data-lado-ask-background="">
					<summary className="select-none">{t("lado.ask.background")}</summary>
					<div className="mt-1">
						<ChatMarkdown inertImages remarkPlugins={LADO_QUESTION_REMARK_PLUGINS} text={parts.background} />
					</div>
				</details>
			) : null}
		</div>
	);
}

/** A chat request's question: its first line as the title, the original folded as written, with copy. */
function LadoAskChatQuestion({ text }: { text: string }) {
	const { t } = useTranslation();
	const parts = splitLadoAskText(text);
	return (
		<div className="flex min-w-0 flex-col gap-1" data-lado-ask-question="">
			<p className="min-w-0 select-text break-words text-sm font-medium text-foreground" data-lado-ask-title="">
				{parts.title}
			</p>
			{parts.original ? (
				<details className="min-w-0 text-xs text-settings-muted" data-lado-ask-original="">
					<summary className="select-none">{t("lado.ask.fullText")}</summary>
					<div className="mt-1 flex min-w-0 items-start gap-1 rounded-(--radius-control) border border-border bg-background py-1 pr-1 pl-2">
						<pre className="m-0 max-h-48 min-w-0 flex-1 select-text overflow-auto whitespace-pre-wrap break-words py-1 font-mono text-xs text-foreground">
							{parts.original}
						</pre>
						<CopyButton compact copiedLabel={t("lado.ask.copied")} label={t("lado.ask.copyFullText")} size="icon-xs" text={parts.original} />
					</div>
				</details>
			) : null}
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
					{ask.kind === "needs_input" || ask.kind === "report_question" ? <LadoAskQuestion kind={ask.kind} text={ask.question} /> : null}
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
	const recommendation = ladoAskRecommendation(ask);
	return (
		<div className="flex flex-col gap-1.5">
			{recommendation && recommendation.length <= LADO_ASK_ANSWER_MAX ? (
				<LadoAskRecommendation
					busy={busy}
					onAccept={() => {
						resolve.reset();
						answer.mutate({ projectId, sessionId: ask.sessionId, key: ask.key, text: recommendation }, { onSuccess: () => setText("") });
					}}
				>
					<p className="select-text whitespace-pre-wrap break-words text-sm text-foreground">{recommendation}</p>
				</LadoAskRecommendation>
			) : null}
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
	if (!activity) return <LadoAskQuestion kind={ask.kind} text={ask.question} />;
	// Why LADO did not approve a run worker's request by itself (#196).
	const routine = ladoRoutineReasonOf(activity.detail);
	return (
		<div className="flex flex-col gap-1.5">
			{routine ? (
				<p className="text-xs text-muted-foreground" data-lado-ask-routine-reason="">
					{routine.category
						? t("lado.ask.routineReasonCategory", { reason: routine.reason, category: ladoRoutineCategoryText(t, routine.category) })
						: t("lado.ask.routineReason", { reason: routine.reason })}
				</p>
			) : null}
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
	const accept = useAnswerLadoAsk(projectId);
	const activity = ladoAskActivity(ask);
	if (!activity) return <LadoAskQuestion kind={ask.kind} text={ask.question} />;
	const recommended = ladoAskRecommendedChoices(activity, harness);
	const busy = answer.isPending || accept.isPending;
	return (
		<div className="flex flex-col gap-1.5">
			{recommended ? (
				<LadoAskRecommendation
					busy={busy}
					onAccept={() =>
						accept.mutate({ projectId, sessionId: ask.sessionId, key: ask.key, action: "accept", content: Object.fromEntries(recommended.map((choice) => [choice.name, choice.value])) })
					}
				>
					<ul className="flex flex-col gap-0.5">
						{recommended.map((choice) => (
							<li className="select-text break-words text-sm text-foreground" key={choice.name}>
								{recommended.length > 1 ? `${choice.prompt}: ${choice.label}` : choice.label}
							</li>
						))}
					</ul>
				</LadoAskRecommendation>
			) : null}
			{recommended && accept.error ? (
				<p className="text-xs text-destructive" role="alert">
					{ladoErrorText(t, accept.error)}
				</p>
			) : null}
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
		</div>
	);
}

const RECOMMENDED_OPTION = /\s*\((recommended|권장|추천)\)\s*$/i;

type LadoAskRecommendedChoice = { name: string; prompt: string; label: string; value: string };

/**
 * The recommended choice of each question a chat request shows, only when
 * every question takes one choice and marks exactly one option recommended.
 */
export function ladoAskRecommendedChoices(activity: ConversationActivity, harness?: string): LadoAskRecommendedChoice[] | null {
	const properties: PropertyEntry[] = Object.entries(activity.detail?.schema?.properties ?? {});
	const form = questionForm(properties, harness);
	const questions = form ? form.groups.flatMap((group) => (group[0] ? [group[0]] : [])) : properties;
	if (questions.length === 0) return null;
	const choices: LadoAskRecommendedChoice[] = [];
	for (const question of questions) {
		const [name, property] = question;
		if (property.type === "array") return null;
		const marked = enumOptions(property).filter((option) => RECOMMENDED_OPTION.test(option.label));
		if (marked.length !== 1) return null;
		const title = typeof property.title === "string" && property.title ? property.title : name;
		const prompt = form ? questionFormPrompt(form, question, activity.detail?.message) : title;
		choices.push({ name, prompt, label: marked[0].label.replace(RECOMMENDED_OPTION, ""), value: marked[0].value });
	}
	return choices;
}

/** A question's recommended answer, sent as the answer with one click; the developer can still answer otherwise. */
export function LadoAskRecommendation({ busy, onAccept, children }: { busy: boolean; onAccept: () => void; children: ReactNode }) {
	const { t } = useTranslation();
	return (
		<div className="flex min-w-0 flex-col gap-1 rounded-(--radius-control) border border-border px-2.5 py-2" data-lado-ask-recommendation="">
			<p className="text-xs text-muted-foreground">{t("lado.ask.recommendation")}</p>
			{children}
			<div>
				<Button disabled={busy} onClick={onAccept} size="xs" variant="accent">
					{t("lado.ask.acceptRecommendation")}
				</Button>
			</div>
		</div>
	);
}
