package domain

import "strings"

// LadoResponseLanguage is the language LADO's sessions answer the developer
// in and LADO's orchestrator notices are written in (issue #116). Its values
// are the desktop app's locale codes.
type LadoResponseLanguage string

// Response languages, one for each app locale.
const (
	LadoResponseLanguageEnglish    LadoResponseLanguage = "en"
	LadoResponseLanguageChinese    LadoResponseLanguage = "zh-CN"
	LadoResponseLanguageJapanese   LadoResponseLanguage = "ja"
	LadoResponseLanguageKorean     LadoResponseLanguage = "ko"
	LadoResponseLanguageSpanish    LadoResponseLanguage = "es"
	LadoResponseLanguageFrench     LadoResponseLanguage = "fr"
	LadoResponseLanguageGerman     LadoResponseLanguage = "de"
	LadoResponseLanguagePortuguese LadoResponseLanguage = "pt-BR"
	LadoResponseLanguageRussian    LadoResponseLanguage = "ru"
	LadoResponseLanguageTurkish    LadoResponseLanguage = "tr"
)

// LadoResponseLanguageDefault is the language when neither the setting nor
// the app locale names one: LADO's desktop starts in Korean.
const LadoResponseLanguageDefault = LadoResponseLanguageKorean

// ladoResponseLanguageNames are the names the standing instructions use.
var ladoResponseLanguageNames = map[LadoResponseLanguage]string{
	LadoResponseLanguageEnglish:    "English",
	LadoResponseLanguageChinese:    "Simplified Chinese (简体中文)",
	LadoResponseLanguageJapanese:   "Japanese (日本語)",
	LadoResponseLanguageKorean:     "Korean (한국어)",
	LadoResponseLanguageSpanish:    "Spanish (Español)",
	LadoResponseLanguageFrench:     "French (Français)",
	LadoResponseLanguageGerman:     "German (Deutsch)",
	LadoResponseLanguagePortuguese: "Brazilian Portuguese (Português do Brasil)",
	LadoResponseLanguageRussian:    "Russian (Русский)",
	LadoResponseLanguageTurkish:    "Turkish (Türkçe)",
}

// LadoResponseLanguages lists every response language in the app's locale
// order.
func LadoResponseLanguages() []LadoResponseLanguage {
	return []LadoResponseLanguage{
		LadoResponseLanguageEnglish,
		LadoResponseLanguageChinese,
		LadoResponseLanguageJapanese,
		LadoResponseLanguageKorean,
		LadoResponseLanguageSpanish,
		LadoResponseLanguageFrench,
		LadoResponseLanguageGerman,
		LadoResponseLanguagePortuguese,
		LadoResponseLanguageRussian,
		LadoResponseLanguageTurkish,
	}
}

// Valid reports whether l is one of the app's locale codes.
func (l LadoResponseLanguage) Valid() bool {
	_, ok := ladoResponseLanguageNames[l]
	return ok
}

// Name is the language's name for the standing instructions, such as
// "Korean (한국어)". A language Valid refuses is named as the default.
func (l LadoResponseLanguage) Name() string {
	if name, ok := ladoResponseLanguageNames[l]; ok {
		return name
	}
	return ladoResponseLanguageNames[LadoResponseLanguageDefault]
}

// ResolveLadoResponseLanguage picks the response language: the developer's
// choice when it is a known code, else the app locale when it is one, else
// LadoResponseLanguageDefault. "" as the choice follows the app locale.
func ResolveLadoResponseLanguage(choice, appLocale string) LadoResponseLanguage {
	if l := LadoResponseLanguage(strings.TrimSpace(choice)); l.Valid() {
		return l
	}
	if l := LadoResponseLanguage(strings.TrimSpace(appLocale)); l.Valid() {
		return l
	}
	return LadoResponseLanguageDefault
}

// ladoNoticeKorean reports whether notices in lang keep their Korean
// wording. Notices are Korean for Korean and English for every other
// language; a value Valid refuses, such as "", is the default, Korean.
func ladoNoticeKorean(lang LadoResponseLanguage) bool {
	return lang == LadoResponseLanguageKorean || !lang.Valid()
}

// ladoNoticeText picks the Korean or the English wording for lang.
func ladoNoticeText(lang LadoResponseLanguage, ko, en string) string {
	if ladoNoticeKorean(lang) {
		return ko
	}
	return en
}
