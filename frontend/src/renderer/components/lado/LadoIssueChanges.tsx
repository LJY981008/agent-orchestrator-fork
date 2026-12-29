// LADO fork: what changed on a task's issue since the snapshot its plan must
// match (issue #134): the title and the body, with what the plan saw folded
// away, and each comment added, edited or removed since, by whom and when.
// The developer reads it to decide whether the change affects the plan: a
// new plan through Request changes, or "Ignore changes and approve".
import { ChevronDown } from "@/components/app-icons";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { formatTimeCompact } from "../../lib/format-time";
import type { LadoIssueChanges as LadoIssueChangesData, LadoIssueCommentChange } from "../../lib/lado";
import { cn } from "../../lib/utils";
import { ChatMarkdown } from "../chat/ChatMarkdown";
import { ProductExternalLink } from "../ProductExternalLink";
import { Pressable } from "../ui/pressable";

type CommentKind = "added" | "edited" | "removed";

const commentKindKeys = {
	added: "lado.view.issueChanges.commentAdded",
	edited: "lado.view.issueChanges.commentEdited",
	removed: "lado.view.issueChanges.commentRemoved",
} as const;

export function LadoIssueChanges({ changes }: { changes: LadoIssueChangesData }) {
	const { t } = useTranslation();
	const comments: { kind: CommentKind; comment: LadoIssueCommentChange }[] = [
		...changes.commentsAdded.map((comment) => ({ kind: "added" as const, comment })),
		...changes.commentsEdited.map((comment) => ({ kind: "edited" as const, comment })),
		...changes.commentsRemoved.map((comment) => ({ kind: "removed" as const, comment })),
	];
	return (
		<section className="flex flex-col gap-2" aria-label={t("lado.view.issueChanges.heading")} data-testid="lado-issue-changes">
			<h4 className="text-xs font-semibold text-foreground">{t("lado.view.issueChanges.heading")}</h4>
			{changes.titleChanged ? (
				<div className="flex flex-col gap-1" data-testid="lado-issue-changes-title">
					<p className="text-caption leading-4 text-foreground">{t("lado.view.issueChanges.title")}</p>
					{changes.plannedTitle !== undefined ? (
						<Planned>
							<p className="break-words text-xs text-settings-label">{changes.plannedTitle}</p>
						</Planned>
					) : null}
				</div>
			) : null}
			{changes.bodyChanged ? (
				<div className="flex flex-col gap-1" data-testid="lado-issue-changes-body">
					<p className="text-caption leading-4 text-foreground">{t("lado.view.issueChanges.body")}</p>
					{changes.plannedBody !== undefined ? (
						<Planned>
							<ChatMarkdown text={changes.plannedBody} safeOrigin muted />
						</Planned>
					) : null}
				</div>
			) : null}
			{comments.length > 0 ? (
				<ul className="overflow-hidden rounded-md border border-[var(--color-border-settings-dialog)]">
					{comments.map(({ kind, comment }) => (
						<li
							key={`${kind}:${comment.id}`}
							className="flex flex-col gap-2 border-b border-[var(--color-border-settings-dialog)] px-3 py-2.5 last:border-b-0"
							data-testid="lado-issue-change-comment"
							data-change={kind}
							data-comment-id={comment.id}
						>
							<div className="flex min-w-0 items-center gap-2 text-caption text-muted-foreground">
								<span className="shrink-0 font-medium text-foreground">{t(commentKindKeys[kind])}</span>
								<span className="truncate">{comment.author}</span>
								{comment.url ? (
									<ProductExternalLink href={comment.url} className="shrink-0 tabular-nums hover:text-foreground">
										{formatTimeCompact(comment.createdAt)}
									</ProductExternalLink>
								) : (
									<span className="shrink-0 tabular-nums">{formatTimeCompact(comment.createdAt)}</span>
								)}
							</div>
							{/* A removed comment is shown as the plan saw it. */}
							<div className={cn(kind === "removed" && "opacity-70")}>
								<ChatMarkdown text={comment.body} safeOrigin muted={kind === "removed"} />
							</div>
							{kind === "edited" && comment.plannedBody !== undefined ? (
								<Planned>
									<ChatMarkdown text={comment.plannedBody} safeOrigin muted />
								</Planned>
							) : null}
						</li>
					))}
				</ul>
			) : null}
		</section>
	);
}

/** What the plan saw, folded away until asked for. */
function Planned({ children }: { children: ReactNode }) {
	const { t } = useTranslation();
	const [open, setOpen] = useState(false);
	return (
		<div className="flex flex-col gap-1">
			<Pressable
				aria-expanded={open}
				onClick={() => setOpen((current) => !current)}
				className="flex h-5 w-fit items-center gap-1 rounded-sm text-settings-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
			>
				{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
				<span className="text-caption font-medium">{t("lado.view.issueChanges.planned")}</span>
				<ChevronDown aria-hidden="true" className={cn("size-icon-xs transition-transform duration-fast", open && "rotate-180")} />
			</Pressable>
			{open ? (
				<div className="rounded-md bg-(--color-bg-secondary) px-3 py-2" data-testid="lado-issue-changes-planned">
					{children}
				</div>
			) : null}
		</div>
	);
}
