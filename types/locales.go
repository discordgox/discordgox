// Package types defines pure, serializable Discord API v10 data models
// free of client/transport references so they can be shared across rest,
// gateway, cache, builders, and router packages without circular imports.
package types

// Locale represents a Discord-supported language locale tag.
type Locale string

const (
	// LocaleIndonesian is the Indonesian locale ("id").
	LocaleIndonesian Locale = "id"
	// LocaleDanish is the Danish locale ("da").
	LocaleDanish Locale = "da"
	// LocaleGerman is the German locale ("de").
	LocaleGerman Locale = "de"
	// LocaleEnglishGB is the English (UK) locale ("en-GB").
	LocaleEnglishGB Locale = "en-GB"
	// LocaleEnglishUS is the English (US) locale ("en-US").
	LocaleEnglishUS Locale = "en-US"
	// LocaleSpanishES is the Spanish (Spain) locale ("es-ES").
	LocaleSpanishES Locale = "es-ES"
	// LocaleSpanishLATAM is the Spanish (LATAM) locale ("es-419").
	LocaleSpanishLATAM Locale = "es-419"
	// LocaleFrench is the French locale ("fr").
	LocaleFrench Locale = "fr"
	// LocaleCroatian is the Croatian locale ("hr").
	LocaleCroatian Locale = "hr"
	// LocaleItalian is the Italian locale ("it").
	LocaleItalian Locale = "it"
	// LocaleLithuanian is the Lithuanian locale ("lt").
	LocaleLithuanian Locale = "lt"
	// LocaleHungarian is the Hungarian locale ("hu").
	LocaleHungarian Locale = "hu"
	// LocaleDutch is the Dutch locale ("nl").
	LocaleDutch Locale = "nl"
	// LocaleNorwegian is the Norwegian locale ("no").
	LocaleNorwegian Locale = "no"
	// LocalePolish is the Polish locale ("pl").
	LocalePolish Locale = "pl"
	// LocalePortugueseBR is the Portuguese (Brazil) locale ("pt-BR").
	LocalePortugueseBR Locale = "pt-BR"
	// LocaleRomanian is the Romanian locale ("ro").
	LocaleRomanian Locale = "ro"
	// LocaleFinnish is the Finnish locale ("fi").
	LocaleFinnish Locale = "fi"
	// LocaleSwedish is the Swedish locale ("sv-SE").
	LocaleSwedish Locale = "sv-SE"
	// LocaleVietnamese is the Vietnamese locale ("vi").
	LocaleVietnamese Locale = "vi"
	// LocaleTurkish is the Turkish locale ("tr").
	LocaleTurkish Locale = "tr"
	// LocaleCzech is the Czech locale ("cs").
	LocaleCzech Locale = "cs"
	// LocaleGreek is the Greek locale ("el").
	LocaleGreek Locale = "el"
	// LocaleBulgarian is the Bulgarian locale ("bg").
	LocaleBulgarian Locale = "bg"
	// LocaleRussian is the Russian locale ("ru").
	LocaleRussian Locale = "ru"
	// LocaleUkrainian is the Ukrainian locale ("uk").
	LocaleUkrainian Locale = "uk"
	// LocaleHindi is the Hindi locale ("hi").
	LocaleHindi Locale = "hi"
	// LocaleThai is the Thai locale ("th").
	LocaleThai Locale = "th"
	// LocaleChineseCN is the Chinese (China) locale ("zh-CN").
	LocaleChineseCN Locale = "zh-CN"
	// LocaleJapanese is the Japanese locale ("ja").
	LocaleJapanese Locale = "ja"
	// LocaleChineseTW is the Chinese (Taiwan) locale ("zh-TW").
	LocaleChineseTW Locale = "zh-TW"
	// LocaleKorean is the Korean locale ("ko").
	LocaleKorean Locale = "ko"
)

var localeNames = map[Locale]string{
	LocaleIndonesian:   "Indonesian",
	LocaleDanish:       "Danish",
	LocaleGerman:       "German",
	LocaleEnglishGB:    "English (UK)",
	LocaleEnglishUS:    "English (US)",
	LocaleSpanishES:    "Spanish (Spain)",
	LocaleSpanishLATAM: "Spanish (LATAM)",
	LocaleFrench:       "French",
	LocaleCroatian:     "Croatian",
	LocaleItalian:      "Italian",
	LocaleLithuanian:   "Lithuanian",
	LocaleHungarian:    "Hungarian",
	LocaleDutch:        "Dutch",
	LocaleNorwegian:    "Norwegian",
	LocalePolish:       "Polish",
	LocalePortugueseBR: "Portuguese (Brazil)",
	LocaleRomanian:     "Romanian",
	LocaleFinnish:      "Finnish",
	LocaleSwedish:      "Swedish",
	LocaleVietnamese:   "Vietnamese",
	LocaleTurkish:      "Turkish",
	LocaleCzech:        "Czech",
	LocaleGreek:        "Greek",
	LocaleBulgarian:    "Bulgarian",
	LocaleRussian:      "Russian",
	LocaleUkrainian:    "Ukrainian",
	LocaleHindi:        "Hindi",
	LocaleThai:         "Thai",
	LocaleChineseCN:    "Chinese (China)",
	LocaleJapanese:     "Japanese",
	LocaleChineseTW:    "Chinese (Taiwan)",
	LocaleKorean:       "Korean",
}

// DisplayName returns the human-readable English name for the locale, or the code itself if unknown.
func (l Locale) DisplayName() string {
	if name, ok := localeNames[l]; ok {
		return name
	}
	return string(l)
}
