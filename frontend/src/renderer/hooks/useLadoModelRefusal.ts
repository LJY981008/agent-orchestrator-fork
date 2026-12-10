// LADO fork (#155): why the model picker of an approved run snapped back.
// The daemon refuses a model change of a LADO execution with
// LADO_EXECUTION_FIXED and change "model" (backend/internal/service/chat
// lado_gate.go). The settings write that follows on its own, such as the
// effort default the bar applies after a model pick (lib/effort.ts), can
// succeed and clear the mutation's error, so the refusal is kept here instead:
// per session, until the next model pick or another session.
import { useCallback, useEffect, useState } from "react";
import { appI18n } from "../i18n";
import { ladoModelRefusalText } from "../lib/lado-errors";

type Kept = { sessionId: string; text: string };

export function useLadoModelRefusal(sessionId: string | undefined) {
	const [kept, setKept] = useState<Kept | undefined>(undefined);

	// Another session drops the refusal; it was about the session before.
	useEffect(() => {
		setKept((current) => (current && current.sessionId !== sessionId ? undefined : current));
	}, [sessionId]);

	/** Keeps a refused model change's words; any other error is left to the mutation. */
	const record = useCallback(
		(error: unknown, forSessionId: string | undefined = sessionId) => {
			const text = ladoModelRefusalText(appI18n.t, error);
			if (text && forSessionId) setKept({ sessionId: forSessionId, text });
		},
		[sessionId],
	);

	/** A new model pick asks again, so the old refusal goes. */
	const clearOnModelPick = useCallback(() => setKept(undefined), []);

	return {
		text: kept && kept.sessionId === sessionId ? kept.text : undefined,
		record,
		clearOnModelPick,
	};
}
