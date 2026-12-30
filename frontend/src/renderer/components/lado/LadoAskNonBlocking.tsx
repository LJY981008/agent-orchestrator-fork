// LADO fork: the Ask tab's questions that do not block the work (issue #191,
// docs/LJY-PRD/adr/0026-ask-report-questions.md). A worker adds them to its
// done report with `ao report --done --question`; the work went on, so the
// worker has usually ended. The developer's answer goes to the project's
// orchestrator, never to the worker, and a question stays until it is answered
// or closed. Each item links to its worker's session and its task.
import { InspectorSection } from "@aoagents/product-ui";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { requestLadoTaskOpen, showProjectBoard } from "../../lib/lado-alert-notifications";
import { type LadoAsk, ladoAskRecommendation, useAnswerLadoAsk, useResolveLadoAsk } from "../../lib/lado-asks";
import { ladoErrorText } from "../../lib/lado-errors";
import { useNavigateToSession } from "../../lib/navigate-to-session";
import { Button } from "../ui/button";
import { Textarea } from "../ui/textarea";
import { LADO_ASK_ANSWER_MAX, LadoAskMeta, LadoAskQuestion, LadoAskRecommendation } from "./LadoAskItems";

/** The questions of done reports waiting for an answer, oldest first. */
export function LadoAskNonBlocking({ asks, projectId, workerName }: { asks: readonly LadoAsk[]; projectId: string; workerName: (sessionId: string) => string }) {
	const { t } = useTranslation();
	return (
		<InspectorSection meta={<span className="tabular-nums">{asks.length}</span>} surface={false} title={t("lado.ask.nonBlockingTitle")}>
			<ul className="flex flex-col gap-2" data-testid="lado-ask-non-blocking">
				{asks.map((ask) => (
					<LadoAskNonBlockingItem ask={ask} key={`${ask.sessionId}/${ask.key}`} name={workerName(ask.sessionId)} projectId={projectId} />
				))}
			</ul>
		</InspectorSection>
	);
}

function LadoAskNonBlockingItem({ ask, name, projectId }: { ask: LadoAsk; name: string; projectId: string }) {
	const { t } = useTranslation();
	const navigate = useNavigateToSession();
	const [text, setText] = useState("");
	const answer = useAnswerLadoAsk(projectId);
	const resolve = useResolveLadoAsk(projectId);
	const busy = answer.isPending || resolve.isPending;
	const answerText = text.trim();
	const error = answer.error ?? resolve.error;
	const send = () => {
		if (!answerText || busy) return;
		resolve.reset();
		answer.mutate({ projectId, sessionId: ask.sessionId, key: ask.key, text: answerText }, { onSuccess: () => setText("") });
	};
	const taskId = ask.taskId;
	const recommendation = ladoAskRecommendation(ask);
	return (
		<li className="flex min-w-0 flex-col gap-1.5 rounded-(--radius-control) bg-settings-row px-2.5 py-2" data-lado-ask-non-blocking="">
			<LadoAskMeta ask={ask} name={name} />
			<LadoAskQuestion text={ask.question} />
			<div className="flex flex-wrap items-center gap-1">
				<Button onClick={() => navigate(projectId, ask.sessionId)} size="xs" variant="quiet">
					{t("lado.ask.openSession")}
				</Button>
				{taskId ? (
					<Button
						onClick={() => {
							requestLadoTaskOpen({ projectId, taskId, tab: "plan" });
							showProjectBoard(projectId);
						}}
						size="xs"
						variant="quiet"
					>
						{t("lado.ask.openTask")}
					</Button>
				) : null}
			</div>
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
				aria-label={t("lado.ask.answerOrchestratorLabel", { name })}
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
					{t("lado.ask.answerOrchestrator")}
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
					{t("lado.ask.close")}
				</Button>
			</div>
			{error ? (
				<p className="text-xs text-destructive" role="alert">
					{ladoErrorText(t, error)}
				</p>
			) : null}
		</li>
	);
}
