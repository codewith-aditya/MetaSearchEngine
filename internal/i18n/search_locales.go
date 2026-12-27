package i18n

import "strings"

// The search-language table: every language and region SearXNG offers for the
// search itself. This is data, not translation — the search language tells the
// engines which language's results to ask for, while the UI locale picks a
// catalogue. They are independent: a German-speaking user can search French
// pages, and an English UI can search Japanese.
//
// Ported from SearXNG's searx/sxng_locales.py: 110 entries, 43 languages plus
// their 67 region variants. That file is generated upstream by
// "./manage data.traits"; keep this list in step with it and keep the order,
// because it is the order the picker shows.

// SearchLocale is one entry of the search-language table.
type SearchLocale struct {
	// Code is the canonical BCP 47 code, "de" or "de-AT".
	Code string
	// Native is the language's own name, "Deutsch".
	Native string
	// Region is the region's name in that language, empty for a bare language.
	Region string
	// English is the language name in English, for sorting and debugging.
	English string
	// Flag is the flag emoji for a region, a globe for a bare language.
	Flag string
}

// searchLocales is the table itself, in picker order.
var searchLocales = []SearchLocale{
	{"af", "Afrikaans", "", "Afrikaans", "🌐"},
	{"ar", "العربية", "", "Arabic", "🌐"},
	{"ar-SA", "العربية", "المملكة العربية السعودية", "Arabic", "🇸🇦"},
	{"bg", "Български", "", "Bulgarian", "🌐"},
	{"bg-BG", "Български", "България", "Bulgarian", "🇧🇬"},
	{"ca", "Català", "", "Catalan", "🌐"},
	{"ca-ES", "Català", "Espanya", "Catalan", "🇪🇸"},
	{"cs", "Čeština", "", "Czech", "🌐"},
	{"cs-CZ", "Čeština", "Česko", "Czech", "🇨🇿"},
	{"cy", "Cymraeg", "", "Welsh", "🌐"},
	{"da", "Dansk", "", "Danish", "🌐"},
	{"da-DK", "Dansk", "Danmark", "Danish", "🇩🇰"},
	{"de", "Deutsch", "", "German", "🌐"},
	{"de-AT", "Deutsch", "Österreich", "German", "🇦🇹"},
	{"de-BE", "Deutsch", "Belgien", "German", "🇧🇪"},
	{"de-CH", "Deutsch", "Schweiz", "German", "🇨🇭"},
	{"de-DE", "Deutsch", "Deutschland", "German", "🇩🇪"},
	{"el", "Ελληνικά", "", "Greek", "🌐"},
	{"el-GR", "Ελληνικά", "Ελλάδα", "Greek", "🇬🇷"},
	{"en", "English", "", "English", "🌐"},
	{"en-AU", "English", "Australia", "English", "🇦🇺"},
	{"en-CA", "English", "Canada", "English", "🇨🇦"},
	{"en-GB", "English", "United Kingdom", "English", "🇬🇧"},
	{"en-HK", "English", "Hong Kong SAR China", "English", "🇭🇰"},
	{"en-IE", "English", "Ireland", "English", "🇮🇪"},
	{"en-IN", "English", "India", "English", "🇮🇳"},
	{"en-NZ", "English", "New Zealand", "English", "🇳🇿"},
	{"en-PH", "English", "Philippines", "English", "🇵🇭"},
	{"en-PK", "English", "Pakistan", "English", "🇵🇰"},
	{"en-SG", "English", "Singapore", "English", "🇸🇬"},
	{"en-US", "English", "United States", "English", "🇺🇸"},
	{"en-ZA", "English", "South Africa", "English", "🇿🇦"},
	{"es", "Español", "", "Spanish", "🌐"},
	{"es-AR", "Español", "Argentina", "Spanish", "🇦🇷"},
	{"es-CL", "Español", "Chile", "Spanish", "🇨🇱"},
	{"es-CO", "Español", "Colombia", "Spanish", "🇨🇴"},
	{"es-ES", "Español", "España", "Spanish", "🇪🇸"},
	{"es-MX", "Español", "México", "Spanish", "🇲🇽"},
	{"es-PE", "Español", "Perú", "Spanish", "🇵🇪"},
	{"es-VE", "Español", "Venezuela", "Spanish", "🇻🇪"},
	{"et", "Eesti", "", "Estonian", "🌐"},
	{"et-EE", "Eesti", "Eesti", "Estonian", "🇪🇪"},
	{"fa", "فارسی", "", "Persian", "🌐"},
	{"fi", "Suomi", "", "Finnish", "🌐"},
	{"fi-FI", "Suomi", "Suomi", "Finnish", "🇫🇮"},
	{"fil", "Filipino", "", "Filipino", "🌐"},
	{"fil-PH", "Filipino", "Pilipinas", "Filipino", "🇵🇭"},
	{"fr", "Français", "", "French", "🌐"},
	{"fr-BE", "Français", "Belgique", "French", "🇧🇪"},
	{"fr-CA", "Français", "Canada", "French", "🇨🇦"},
	{"fr-CH", "Français", "Suisse", "French", "🇨🇭"},
	{"fr-FR", "Français", "France", "French", "🇫🇷"},
	{"gl", "Galego", "", "Galician", "🌐"},
	{"hi", "हिन्दी", "", "Hindi", "🌐"},
	{"hi-IN", "हिन्दी", "भारत", "Hindi", "🇮🇳"},
	{"hr", "Hrvatski", "", "Croatian", "🌐"},
	{"hr-HR", "Hrvatski", "Hrvatska", "Croatian", "🇭🇷"},
	{"hu", "Magyar", "", "Hungarian", "🌐"},
	{"hu-HU", "Magyar", "Magyarország", "Hungarian", "🇭🇺"},
	{"id", "Indonesia", "", "Indonesian", "🌐"},
	{"id-ID", "Indonesia", "Indonesia", "Indonesian", "🇮🇩"},
	{"it", "Italiano", "", "Italian", "🌐"},
	{"it-CH", "Italiano", "Svizzera", "Italian", "🇨🇭"},
	{"it-IT", "Italiano", "Italia", "Italian", "🇮🇹"},
	{"ja", "日本語", "", "Japanese", "🌐"},
	{"ja-JP", "日本語", "日本", "Japanese", "🇯🇵"},
	{"ko", "한국어", "", "Korean", "🌐"},
	{"ko-KR", "한국어", "대한민국", "Korean", "🇰🇷"},
	{"lt", "Lietuvių", "", "Lithuanian", "🌐"},
	{"lt-LT", "Lietuvių", "Lietuva", "Lithuanian", "🇱🇹"},
	{"lv", "Latviešu", "", "Latvian", "🌐"},
	{"lv-LV", "Latviešu", "Latvija", "Latvian", "🇱🇻"},
	{"mi", "Māori", "", "Māori", "🌐"},
	{"mi-NZ", "Māori", "Aotearoa", "Māori", "🇳🇿"},
	{"nb", "Norsk Bokmål", "", "Norwegian Bokmål", "🌐"},
	{"nb-NO", "Norsk Bokmål", "Norge", "Norwegian Bokmål", "🇳🇴"},
	{"nl", "Nederlands", "", "Dutch", "🌐"},
	{"nl-BE", "Nederlands", "België", "Dutch", "🇧🇪"},
	{"nl-NL", "Nederlands", "Nederland", "Dutch", "🇳🇱"},
	{"nn", "Norsk Nynorsk", "", "Norwegian Nynorsk", "🌐"},
	{"nn-NO", "Norsk Nynorsk", "Noreg", "Norwegian Nynorsk", "🇳🇴"},
	{"pl", "Polski", "", "Polish", "🌐"},
	{"pl-PL", "Polski", "Polska", "Polish", "🇵🇱"},
	{"pt", "Português", "", "Portuguese", "🌐"},
	{"pt-BR", "Português", "Brasil", "Portuguese", "🇧🇷"},
	{"pt-PT", "Português", "Portugal", "Portuguese", "🇵🇹"},
	{"ro", "Română", "", "Romanian", "🌐"},
	{"ro-RO", "Română", "România", "Romanian", "🇷🇴"},
	{"ru", "Русский", "", "Russian", "🌐"},
	{"ru-RU", "Русский", "Россия", "Russian", "🇷🇺"},
	{"sk", "Slovenčina", "", "Slovak", "🌐"},
	{"sk-SK", "Slovenčina", "Slovensko", "Slovak", "🇸🇰"},
	{"sl", "Slovenščina", "", "Slovenian", "🌐"},
	{"sl-SI", "Slovenščina", "Slovenija", "Slovenian", "🇸🇮"},
	{"sq", "Shqip", "", "Albanian", "🌐"},
	{"sv", "Svenska", "", "Swedish", "🌐"},
	{"sv-FI", "Svenska", "Finland", "Swedish", "🇫🇮"},
	{"sv-SE", "Svenska", "Sverige", "Swedish", "🇸🇪"},
	{"th", "ไทย", "", "Thai", "🌐"},
	{"th-TH", "ไทย", "ไทย", "Thai", "🇹🇭"},
	{"tr", "Türkçe", "", "Turkish", "🌐"},
	{"tr-TR", "Türkçe", "Türkiye", "Turkish", "🇹🇷"},
	{"uk", "Українська", "", "Ukrainian", "🌐"},
	{"uk-UA", "Українська", "Україна", "Ukrainian", "🇺🇦"},
	{"vi", "Tiếng Việt", "", "Vietnamese", "🌐"},
	{"vi-VN", "Tiếng Việt", "Việt Nam", "Vietnamese", "🇻🇳"},
	{"zh", "中文", "", "Chinese", "🌐"},
	{"zh-CN", "中文", "中国", "Chinese", "🇨🇳"},
	{"zh-HK", "中文", "中國香港特別行政區", "Chinese", "🇭🇰"},
	{"zh-TW", "中文", "台灣", "Chinese", "🇹🇼"},
}

// SearchLocales returns the whole table as a copy: callers may sort or filter it
// without disturbing the package.
func SearchLocales() []SearchLocale {
	return append([]SearchLocale(nil), searchLocales...)
}

// SearchLocaleCodes returns just the codes, in picker order.
func SearchLocaleCodes() []string {
	out := make([]string, 0, len(searchLocales))
	for _, l := range searchLocales {
		out = append(out, l.Code)
	}
	return out
}

// FindSearchLocale looks a code up, tolerating case and POSIX separators:
// "de_at", "de-AT" and "DE-at" all find the Austrian entry.
func FindSearchLocale(code string) (SearchLocale, bool) {
	want := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "_", "-"))
	for _, l := range searchLocales {
		if strings.ToLower(l.Code) == want {
			return l, true
		}
	}
	return SearchLocale{}, false
}

// SearchLocaleLabel renders a code for the picker: the language's own name, with
// the region in brackets when the entry is regional. An unknown code — a value
// from settings.yml, say — is returned unchanged rather than hidden.
func SearchLocaleLabel(code string) string {
	if code == "" {
		return ""
	}
	l, ok := FindSearchLocale(code)
	if !ok {
		return code
	}
	if l.Region != "" {
		return l.Native + " (" + l.Region + ")"
	}
	return l.Native
}
