// LADO fork: a local LADO project's open worker questions beside its name in
// the sidebar (issue #129). The daemon counts LADO mode projects only, so a
// project outside LADO mode, a remote host's or a cloud project shows
// nothing; nor does the collapsed icon rail. The questions of done reports
// (#191) do not hold any work up, so they count apart, in a muted badge.
import { useTranslation } from "react-i18next";
import { ladoAskNonBlockingCount, ladoAskOpenCount, useLadoAskCounts } from "../../lib/lado-asks";
import { cn } from "../../lib/utils";

const badgeClass =
	"relative z-[1] inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full px-1 text-caption font-medium tabular-nums group-data-[collapsible=icon]:hidden";

export function LadoAskCountBadge({ projectId, hostId, cloud = false, className }: { projectId: string; hostId?: string; cloud?: boolean; className?: string }) {
	const { t } = useTranslation();
	const local = !hostId && !cloud;
	const counts = useLadoAskCounts(local);
	const count = local ? ladoAskOpenCount(counts.data, projectId) : 0;
	const nonBlocking = local ? ladoAskNonBlockingCount(counts.data, projectId) : 0;
	if (count <= 0 && nonBlocking <= 0) return null;
	const label = t("lado.ask.openCount", { n: count });
	const nonBlockingLabel = t("lado.ask.nonBlockingCount", { n: nonBlocking });
	return (
		<>
			{count > 0 ? (
				<span
					aria-label={label}
					className={cn(badgeClass, "bg-status-in-review/15 text-status-in-review", className)}
					data-lado-ask-count=""
					role="img"
					title={label}
				>
					{count}
				</span>
			) : null}
			{nonBlocking > 0 ? (
				<span
					aria-label={nonBlockingLabel}
					className={cn(badgeClass, "bg-muted text-muted-foreground", className)}
					data-lado-ask-non-blocking-count=""
					role="img"
					title={nonBlockingLabel}
				>
					{nonBlocking}
				</span>
			) : null}
		</>
	);
}
