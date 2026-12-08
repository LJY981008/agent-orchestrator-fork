import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import type { LadoResponseLanguageChoice } from "../../../shared/lado-desktop";
import type { AppLocale } from "../../i18n";
import { aoBridge } from "../../lib/bridge";
import { useLocaleStore } from "../../stores/locale-store";
import { SettingsOptionMenu, type SettingsOption } from "../settings/SettingsOptionMenu";
import { SettingsRow } from "../settings/SettingsRow";

// The language names are the app language menu's own labels.
const LANGUAGE_LABEL_KEYS = {
	en: "settings.language.en",
	"zh-CN": "settings.language.zhCN",
	ja: "settings.language.ja",
	ko: "settings.language.ko",
	es: "settings.language.es",
	fr: "settings.language.fr",
	de: "settings.language.de",
	"pt-BR": "settings.language.ptBR",
	ru: "settings.language.ru",
	tr: "settings.language.tr",
} as const satisfies Record<AppLocale, string>;

const LANGUAGES = Object.keys(LANGUAGE_LABEL_KEYS) as AppLocale[];

/**
 * LADO fork (#116): the language LADO sessions and LADO notices use with the
 * developer. Stored in the desktop settings file the daemon reads; "" follows
 * the app language. Desktop only: renders nothing without the bridge.
 */
export function LadoResponseLanguageRow() {
	const { t } = useTranslation();
	const appLocale = useLocaleStore((state) => state.locale);
	const [value, setValue] = useState<LadoResponseLanguageChoice | null>(null);
	const [saving, setSaving] = useState(false);
	const [failed, setFailed] = useState(false);

	useEffect(() => {
		let cancelled = false;
		Promise.resolve(aoBridge.lado?.desktop?.get?.() ?? null)
			.then((next) => {
				if (!cancelled && next) setValue(next.responseLanguage ?? "");
			})
			.catch(() => undefined);
		return () => {
			cancelled = true;
		};
	}, []);

	if (value === null) return null;

	const options: SettingsOption<LadoResponseLanguageChoice>[] = [
		{
			value: "",
			label: t("lado.settings.responseLanguageFollowApp", { language: t(LANGUAGE_LABEL_KEYS[appLocale]) }),
		},
		...LANGUAGES.map((locale) => ({ value: locale, label: t(LANGUAGE_LABEL_KEYS[locale]) })),
	];

	const apply = async (next: LadoResponseLanguageChoice) => {
		setSaving(true);
		setFailed(false);
		try {
			const view = await aoBridge.lado.desktop.set({ responseLanguage: next });
			if (view) setValue(view.responseLanguage ?? "");
		} catch {
			setFailed(true);
		} finally {
			setSaving(false);
		}
	};

	return (
		<SettingsRow
			label={t("lado.settings.responseLanguage")}
			description={
				failed ? (
					<span role="alert" className="text-error">
						{t("lado.settings.saveFailed")}
					</span>
				) : (
					t("lado.settings.responseLanguageHint")
				)
			}
		>
			<SettingsOptionMenu
				aria-label={t("lado.settings.responseLanguage")}
				disabled={saving}
				value={value}
				options={options}
				onChange={(next) => {
					void apply(next);
				}}
			/>
		</SettingsRow>
	);
}
