// LADO fork: the My turn entry of the sidebars and their collapsed rails
// (issue #280). Where the row has no room for the number, it sits on the icon.
import { Hand } from "@/components/app-icons";
import { cn } from "../../lib/utils";

export function LadoMyTurnIcon({ count, className }: { count: number; className?: string }) {
	return (
		<span className="relative inline-flex">
			<Hand aria-hidden="true" />
			{count > 0 ? (
				<span
					aria-hidden="true"
					className={cn(
						"pointer-events-none absolute -right-2 -top-1.5 grid h-3 min-w-3 place-items-center rounded-full bg-accent-strong px-0.5 font-mono text-glyph-xs font-semibold leading-none text-accent-foreground shadow-sm ring-1 ring-sidebar",
						className,
					)}
					data-lado-my-turn-badge=""
				>
					{count > 99 ? "99+" : count}
				</span>
			) : null}
		</span>
	);
}
