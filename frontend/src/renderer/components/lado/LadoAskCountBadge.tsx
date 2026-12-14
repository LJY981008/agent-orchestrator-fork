// LADO fork: a local LADO project's open worker questions beside its name in
// the sidebar (issue #129). The daemon counts LADO mode projects only, so a
// project outside LADO mode, a remote host's or a cloud project shows
// nothing; nor does the collapsed icon rail.
import { useTranslation } from "react-i18next";
import { ladoAskOpenCount, useLadoAskCounts } from "../../lib/lado-asks";
import { cn } from "../../lib/utils";

export function LadoAskCountBadge({ projectId, hostId, cloud = false, className }: { projectId: string; hostId?: string; cloud?: boolean; className?: string }) {
	const { t } = useTranslation();
	const local = !hostId && !cloud;
	const counts = useLadoAskCounts(local);
	const count = local ? ladoAskOpenCount(counts.data, projectId) : 0;
	if (count <= 0) return null;
	const label = t("lado.ask.openCount", { n: count });
	return (
		<span
			aria-label={label}
			className={cn(
				"relative z-[1] inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full bg-status-in-review/15 px-1 text-2xs font-medium tabular-nums text-status-in-review group-data-[collapsible=icon]:hidden",
				className,
			)}
			data-lado-ask-count=""
			role="img"
			title={label}
		>
			{count}
		</span>
	);
}
