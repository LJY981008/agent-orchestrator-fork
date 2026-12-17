// LADO fork (#186): the button beside an orchestrator chat's context meter
// that runs the same clear as typing `/clear`: the orchestrator writes the
// project memo, then the chat starts a fresh conversation. ContextMeter is an
// upstream component, so the button sits next to it rather than inside it.
import { useTranslation } from "react-i18next";
import { LoaderCircle, NotebookPen } from "../app-icons";
import { Button } from "../ui/button";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../ui/tooltip";

export function ContextClearButton({
	onRun,
	clearing = false,
	disabledReason,
}: {
	/** Runs the shared clear action. */
	onRun: () => void;
	/** A clear is replacing the agent's context. */
	clearing?: boolean;
	/** Why the chat cannot be cleared now; absent when it can. */
	disabledReason?: string;
}) {
	const { t } = useTranslation();
	const label = t("chat.clear.memoButton");
	const blocked = clearing || disabledReason !== undefined;
	const tip = clearing ? t("chat.clear.clearing") : disabledReason ?? label;
	return (
		// Scoped like ContextMeter's: not every surface sits under the route's provider.
		<TooltipProvider>
			<Tooltip>
				<TooltipTrigger asChild>
					{/* aria-disabled, not disabled: a disabled button takes no focus or pointer,
					    so its tooltip (why it cannot clear now) could never be reached. */}
					<Button
						type="button"
						variant="quiet"
						size="icon-sm"
						onClick={blocked ? undefined : onRun}
						aria-disabled={blocked || undefined}
						aria-label={label}
						aria-busy={clearing || undefined}
						data-testid="context-clear-button"
						className="aria-disabled:cursor-default aria-disabled:opacity-50"
					>
						{clearing ? (
							<LoaderCircle aria-hidden="true" className="size-3.5 animate-spin motion-reduce:animate-none" />
						) : (
							<NotebookPen aria-hidden="true" className="size-3.5" />
						)}
					</Button>
				</TooltipTrigger>
				<TooltipContent side="bottom">{tip}</TooltipContent>
			</Tooltip>
		</TooltipProvider>
	);
}
