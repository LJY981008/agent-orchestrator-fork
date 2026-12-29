import { useCallback, useEffect, useRef } from "react";

type BlurSource = { addListener: (event: "blur", listener: () => void) => () => void };

/** Starts a request whose result counts only until a newer one starts, the screen blurs, the key changes, or it unmounts. */
export function useFocusedRequest(key: string, navigation: BlurSource): () => () => boolean {
	const latest = useRef(0);
	useEffect(() => {
		const unsubscribe = navigation.addListener("blur", () => { latest.current++; });
		return () => {
			unsubscribe();
			// oxlint-disable-next-line react-hooks/exhaustive-deps -- upstream code as merged in the #251 sync
			latest.current++;
		};
	}, [key, navigation]);
	return useCallback(() => {
		const request = ++latest.current;
		return () => request === latest.current;
	}, []);
}
