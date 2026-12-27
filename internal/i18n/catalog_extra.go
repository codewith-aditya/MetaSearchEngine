package i18n

// This file carries the eight catalogues that were added on top of the first
// twelve, plus the hook that teaches the formatting tables in formats.go about
// them. It is data plus registration only; the lookup logic stays in i18n.go
// and the formatting logic stays in formats.go.
//
// The eight are: ja, ko, fa (one form for every count), ar, sv, el (one/other)
// and pl, cs (Slavic, one/few/many).
//
// Two things this file deliberately does not do:
//
//   - It does not touch formats.go. That file owns the plural, number and date
//     tables and is policed by formats_test.go, so the entries for these eight
//     locales are added to the same package-level maps from init() below, which
//     runs after every package-level variable of the package is initialised.
//     Nothing else changes: a table entry added here is indistinguishable from
//     one spelled out in the map literal.
//   - It does not change any existing key or value. The catalogues below are
//     new maps, and the only additions to catalog.go are the eight names in
//     localeNames, the eight entries in catalogues and the Polish and Czech
//     plural overrides.
//
// Translation policy is catalog.go's: only user-visible UI text lives here,
// product names and output-format labels (JSON, RSS, OpenSearch) stay as they
// are, and a term that would have to be guessed was kept close to the English.
// Nothing here is machine-translated from a string the author did not
// understand; where a wording is a judgement call, the reason sits in the
// comment above the catalogue that carries it, and the two plural systems have
// theirs on registerExtraPluralRules and on the Arabic catalogue.

// init registers the eight new locales in the formatting tables of formats.go.
//
// Why an init and not a literal edit: formats.go is not owned by this change.
// The tables are plain package-level maps, so extending them from another file
// in the same package is exactly the registration hook the package shape
// already allows — a new locale needs an entry, not a code change.
//
// The writes are unconditional: if formats.go ever grows a literal entry for
// one of these locales, this registration overwrites it with the values this
// catalogue was written for. That is the one sharp edge of the hook, so the
// tests in catalog_extra_test.go pin the resulting behaviour rather than the
// source of the entry: whoever moves these eight into formats.go can delete the
// hook and the tests will still say whether the table is right.
func init() {
	registerExtraPluralRules()
	registerExtraNumberFormats()
	registerExtraDateFormats()
}

// registerExtraPluralRules plugs the eight locales into the plural systems
// formats.go defines.
//
// ja, ko and fa have a single form: every count uses the general message, the
// same way tr, id, zh and hi already work. ar, sv and el are one/other: one is
// a singular, everything else the general form. pl and cs need the Slavic
// one/few/many split, so they take pluralSlavic (the rule ru already uses) and
// carry their extra forms in pluralOverrides.
//
// Known deviation, and why it is acceptable for now: pluralSlavic is the
// Russian rule, and Russian disagrees with both Polish and Czech at the
// numbers where n%10 is 1 but n%100 is not 11 (21, 31, …) and where n%10 is
// 2..4 but n%100 is 12..14 (22, 23, 24). Russian says "one" for 21 and "few"
// for 22; Polish says "many" for 21 ("21 wyników") and "few" for 22 ("22
// wyniki"); Czech says "many" for 21 and "many" for 22 ("22 výsledků"). The
// three rules cannot be told apart with the constants formats.go exposes — a
// distinct Polish/Czech rule has to be added there — so every count from 0 to
// 20 reads correctly in both languages and Polish also reads correctly at
// 22–24; the mismatches are 21, 31, 41, … in Polish and 22–24, 32–34, … in
// Czech. Those counts are rare in a result list, and the alternative — English's
// two-form rule — gets 2–4 wrong, which is not. TestExtraPluralPolish and
// TestExtraPluralCzech record the behaviour at 1/2/5/22 explicitly so the
// deviation cannot rot unnoticed.
func registerExtraPluralRules() {
	pluralRules["ja"] = pluralSingle
	pluralRules["ko"] = pluralSingle
	pluralRules["fa"] = pluralSingle

	pluralRules["ar"] = pluralOneOther
	pluralRules["sv"] = pluralOneOther
	pluralRules["el"] = pluralOneOther

	pluralRules["pl"] = pluralSlavic
	pluralRules["cs"] = pluralSlavic
}

// registerExtraNumberFormats adds the group and decimal separators of the
// eight locales.
//
// Japanese and Korean use the same separators as English (1,234.5), which is
// what both languages do when they write Latin digits. Swedish, Polish and
// Czech group with a no-break space and use a decimal comma (1 234,5), the same
// choice French already makes here: CLDR's narrower U+202F is a typographic
// refinement this UI does not need, and a break space would split a number
// across lines. Greek and Arabic use a point with a decimal comma. Persian
// keeps the ASCII separators because the digits this package emits are ASCII
// too — U+066C/U+066B would be mismatched typography around Latin digits.
func registerExtraNumberFormats() {
	numberFormats["ja"] = numberFormat{group: ",", decimal: "."}
	numberFormats["ko"] = numberFormat{group: ",", decimal: "."}
	numberFormats["ar"] = numberFormat{group: ",", decimal: "."}
	numberFormats["fa"] = numberFormat{group: ",", decimal: "."}

	numberFormats["sv"] = numberFormat{group: "\u00a0", decimal: ","}
	numberFormats["pl"] = numberFormat{group: "\u00a0", decimal: ","}
	numberFormats["cs"] = numberFormat{group: "\u00a0", decimal: ","}

	numberFormats["el"] = numberFormat{group: ".", decimal: ","}
}

// registerExtraDateFormats adds the date pattern (and, where the pattern spells
// the month out, the month names) of the eight locales.
//
// ja and ko write the date the way the Chinese catalogue already does, with the
// unit characters after each number: 2026年12月27日 and 2026년 12월 27일. sv
// uses the ISO-like 2026-12-27 that Swedish convention prefers, pl prints
// 27.12.2026, cs prints 27. 12. 2026 (Czech writes the dots with spaces), el
// prints 27/12/2026, and ar spells the month out (27 ديسمبر 2026).
//
// fa is numeric — 2026/12/27 — on purpose. Persian text normally pairs the
// Jalali months (فروردین …) with the Solar Hijri calendar, and this package
// formats the Gregorian date it is handed: printing the Jalali month names next
// to a Gregorian day number would be wrong twice over, and converting calendars
// is a formats.go job. A numeric Gregorian date is the honest rendering until
// that exists. The Arabic pattern keeps Latin digits for the same reason the
// number separators do: the package emits ASCII digits, so the day and year are
// ASCII and only the prose is Arabic.
func registerExtraDateFormats() {
	dateFormats["ja"] = dateFormat{pattern: "{y}年{m}月{d}日"}
	dateFormats["ko"] = dateFormat{pattern: "{y}년 {m}월 {d}일"}
	dateFormats["fa"] = dateFormat{pattern: "{y}/{m}/{d}"}

	dateFormats["sv"] = dateFormat{pattern: "{y}-{mm}-{dd}"}
	dateFormats["pl"] = dateFormat{pattern: "{dd}.{mm}.{y}"}
	dateFormats["cs"] = dateFormat{pattern: "{d}. {m}. {y}"}
	dateFormats["el"] = dateFormat{pattern: "{d}/{m}/{y}"}

	dateFormats["ar"] = dateFormat{pattern: "{d} {M} {y}", months: [12]string{
		"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو",
		"يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر",
	}}
}

// japaneseCatalogue is the Japanese UI text.
//
// Japanese has no plural distinction, so results.count and results.count_one
// carry the same wording, exactly like the Chinese and Turkish catalogues do:
// the general form has to read correctly for every count. The counters %d 個
// are used as a counter word rather than a translation of "engines".
var japaneseCatalogue = catalogue{
	// Shared words.
	"common.search":      "検索",
	"common.home":        "ホーム",
	"common.preferences": "設定",
	"common.categories":  "カテゴリ",
	"common.engines":     "エンジン",

	// Home page.
	"index.placeholder":  "追跡されずにウェブを検索",
	"index.tagline":      "ウェブを検索。",
	"index.tagline_note": "プロフィールも追跡も広告もありません。",
	"index.stats":        "エンジン %d 件 · カテゴリ %d 件 · JSON、CSV、RSS 出力",

	// Results.
	"results.count":             "%d 件の結果",
	"results.count_one":         "%d 件の結果",
	"results.showing":           "%d / %d 件を表示",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d 件のエンジンが応答しません",
	"results.unavailable_one":   "%d 件のエンジンが応答しません",
	"results.unavailable_title": "応答しなかったエンジン",
	"results.answer":            "回答",
	"results.none":              "結果がありません。",
	"results.none_hint":         "別の言い回し、別のカテゴリ、またはフィルタを減らしてお試しください。",
	"results.did_you_mean":      "もしかして: %s",
	"results.pagination":        "ページ送り",
	"results.previous":          "前へ",
	"results.next":              "次へ",
	"results.page":              "%d ページ",

	// Sidebar headings.
	"sidebar.time_range":  "期間",
	"sidebar.safe_search": "セーフサーチ",
	"sidebar.language":    "言語",
	"sidebar.engines":     "エンジン (%d)",
	"sidebar.timings":     "応答時間",

	// Time range filter.
	"time_range.any":   "すべての期間",
	"time_range.day":   "過去 1 日",
	"time_range.week":  "過去 1 週間",
	"time_range.month": "過去 1 か月",
	"time_range.year":  "過去 1 年",

	// Safe search filter.
	"safe_search.off":      "オフ",
	"safe_search.moderate": "中程度",
	"safe_search.strict":   "厳格",

	// Language picker.
	"language.default":          "デフォルト",
	"language.any":              "すべての言語",
	"language.instance_default": "インスタンスのデフォルト",

	// Theme.
	"preferences.theme": "テーマ",
	"theme.auto":        "システムに合わせる",
	"theme.light":       "ライト",
	"theme.dark":        "ダーク",

	// Preferences form.
	"preferences.intro":            "この端末の署名付きクッキーにのみ保存されます。運営側のサーバーには何も送信されず、アカウントもありません。",
	"preferences.saved":            "設定を保存しました。",
	"preferences.save":             "設定を保存",
	"preferences.reset":            "デフォルトに戻す",
	"preferences.back":             "検索に戻る",
	"preferences.default_category": "デフォルトのカテゴリ",
	"preferences.form_method":      "検索フォームのメソッド",
	"preferences.method_get":       "GET — URL を共有できます",
	"preferences.method_post":      "POST — 検索語を URL やログに残しません",
	"preferences.cookie_note":      "このインスタンスのクッキー: %s — 設定するのはこれだけです。HMAC で署名されているため、書き換えると設定が変わるのではなく無効になります。",

	// About page.
	"about.title":            "このサイトについて",
	"about.intro":            "メタ検索エンジンです。1 つの検索語を多くのエンジンに送り、統合して並べ替えた 1 つの答えを返します。アカウントもプロフィールも広告もありません。",
	"about.version":          "バージョン",
	"about.build":            "ビルド",
	"about.uptime":           "稼働時間",
	"about.licence":          "ライセンス",
	"about.formats":          "出力形式",
	"about.engines_summary":  "%d 件を組み込み、%d 件を有効化",
	"about.privacy_heading":  "検索語の扱い",
	"about.privacy_routing":  "要求されたカテゴリを担当するエンジンにのみ送信され、それ以外には送信されません。",
	"about.privacy_memory":   "ディスクには何も書き込みません。エンジンごとのカウンタはメモリ上にあり、再起動でリセットされます。",
	"about.privacy_cookie":   "設定を保存しない限りクッキーは設定されず、そのクッキーは署名されています。",
	"about.privacy_tracking": "結果のリンクは、表示前に追跡パラメータが取り除かれます。",
	"about.by_category":      "カテゴリ別のエンジン",
	"about.col_category":     "カテゴリ",
	"about.credits":          "クレジット",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) に触発された独立した Go 実装です。エンジンのリクエストと解析の知識はそこから移植し、Go での実装は独自です。このインスタンスは同じライセンスで配布されます。",

	// Footer links.
	"footer.preferences": "設定",
	"footer.about":       "このサイトについて",
	"footer.config":      "構成",
	"footer.stats":       "統計",
	"footer.search":      "検索",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// koreanCatalogue is the Korean UI text.
//
// Like Japanese, Korean has no plural distinction here, so the two result-count
// keys carry the same wording.
var koreanCatalogue = catalogue{
	// Shared words.
	"common.search":      "검색",
	"common.home":        "홈",
	"common.preferences": "설정",
	"common.categories":  "카테고리",
	"common.engines":     "엔진",

	// Home page.
	"index.placeholder":  "추적 없이 웹 검색",
	"index.tagline":      "웹을 검색하세요.",
	"index.tagline_note": "프로필도, 추적도, 광고도 없습니다.",
	"index.stats":        "엔진 %d개 · 카테고리 %d개 · JSON, CSV, RSS 출력",

	// Results.
	"results.count":             "결과 %d개",
	"results.count_one":         "결과 %d개",
	"results.showing":           "%d / %d개 표시",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "엔진 %d개가 응답하지 않음",
	"results.unavailable_one":   "엔진 %d개가 응답하지 않음",
	"results.unavailable_title": "응답하지 않은 엔진",
	"results.answer":            "답변",
	"results.none":              "결과가 없습니다.",
	"results.none_hint":         "다른 표현, 다른 카테고리 또는 더 적은 필터로 시도해 보세요.",
	"results.did_you_mean":      "%s을(를) 찾으셨나요?",
	"results.pagination":        "쪽 번호",
	"results.previous":          "이전",
	"results.next":              "다음",
	"results.page":              "%d페이지",

	// Sidebar headings.
	"sidebar.time_range":  "기간",
	"sidebar.safe_search": "세이프서치",
	"sidebar.language":    "언어",
	"sidebar.engines":     "엔진 (%d)",
	"sidebar.timings":     "응답 시간",

	// Time range filter.
	"time_range.any":   "전체 기간",
	"time_range.day":   "지난 하루",
	"time_range.week":  "지난주",
	"time_range.month": "지난달",
	"time_range.year":  "지난해",

	// Safe search filter.
	"safe_search.off":      "사용 안 함",
	"safe_search.moderate": "보통",
	"safe_search.strict":   "엄격",

	// Language picker.
	"language.default":          "기본",
	"language.any":              "모든 언어",
	"language.instance_default": "인스턴스 기본값",

	// Theme.
	"preferences.theme": "테마",
	"theme.auto":        "시스템 설정 따르기",
	"theme.light":       "라이트",
	"theme.dark":        "다크",

	// Preferences form.
	"preferences.intro":            "이 기기의 서명된 쿠키에만 저장됩니다. 운영자가 관리하는 서버로 아무것도 전송되지 않으며 계정도 없습니다.",
	"preferences.saved":            "설정을 저장했습니다.",
	"preferences.save":             "설정 저장",
	"preferences.reset":            "기본값으로 되돌리기",
	"preferences.back":             "검색으로 돌아가기",
	"preferences.default_category": "기본 카테고리",
	"preferences.form_method":      "검색 양식 방식",
	"preferences.method_get":       "GET — 공유할 수 있는 URL",
	"preferences.method_post":      "POST — 검색어를 URL과 로그에 남기지 않음",
	"preferences.cookie_note":      "이 인스턴스의 쿠키: %s — 저희가 설정하는 유일한 쿠키입니다. HMAC 서명이 되어 있어 수정하면 설정이 바뀌는 대신 무효가 됩니다.",

	// About page.
	"about.title":            "소개",
	"about.intro":            "메타 검색 엔진입니다. 하나의 검색어를 여러 엔진으로 보내 하나로 합쳐 순위를 다시 매긴 답을 돌려줍니다. 계정도, 프로필도, 광고도 없습니다.",
	"about.version":          "버전",
	"about.build":            "빌드",
	"about.uptime":           "가동 시간",
	"about.licence":          "라이선스",
	"about.formats":          "출력 형식",
	"about.engines_summary":  "%d개 내장, %d개 사용 중",
	"about.privacy_heading":  "검색어는 어떻게 처리되나요",
	"about.privacy_routing":  "요청한 카테고리를 처리하는 엔진에만 전송되며 그 밖에는 전송되지 않습니다.",
	"about.privacy_memory":   "디스크에 아무것도 쓰지 않습니다. 엔진별 카운터는 메모리에 있으며 다시 시작하면 초기화됩니다.",
	"about.privacy_cookie":   "설정을 저장하지 않으면 쿠키가 설정되지 않으며, 그 쿠키는 서명되어 있습니다.",
	"about.privacy_tracking": "결과 링크는 표시되기 전에 추적 매개변수가 제거됩니다.",
	"about.by_category":      "카테고리별 엔진",
	"about.col_category":     "카테고리",
	"about.credits":          "크레딧",
	"about.credits_text":     "SearXNG(AGPL-3.0-or-later)에서 영감을 받은 독립적인 Go 구현입니다. 엔진 요청과 파싱 지식은 그곳에서 이식했고 Go 구현은 자체 제작입니다. 이 인스턴스는 동일한 라이선스로 배포됩니다.",

	// Footer links.
	"footer.preferences": "설정",
	"footer.about":       "소개",
	"footer.config":      "구성",
	"footer.stats":       "통계",
	"footer.search":      "검색",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// arabicCatalogue is the Arabic UI text.
//
// Documented simplification: Arabic has six CLDR plural categories (zero, one,
// two, few, many, other) and this catalogue collapses them into the two forms
// the package's Plural API can select — n == 1 is the singular ("%d نتيجة") and
// every other count uses the plural noun ("%d نتائج"), which is the correct
// wording for 3–10 and the usual software compromise for the dual and for 11+.
// Getting the rest right needs a plural rule with four more branches in
// formats.go, not a translation.
var arabicCatalogue = catalogue{
	// Shared words.
	"common.search":      "بحث",
	"common.home":        "الرئيسية",
	"common.preferences": "التفضيلات",
	"common.categories":  "الفئات",
	"common.engines":     "المحركات",

	// Home page.
	"index.placeholder":  "ابحث في الويب دون أن تُتتبَّع",
	"index.tagline":      "ابحث في الويب.",
	"index.tagline_note": "لا ملف تعريفي، لا تتبّع، لا إعلانات.",
	"index.stats":        "%d محركًا · %d فئة · إخراج بصيغ JSON وCSV وRSS",

	// Results.
	"results.count":             "%d نتائج",
	"results.count_one":         "%d نتيجة",
	"results.showing":           "عرض %d من %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d محركات بحث غير متوفرة",
	"results.unavailable_one":   "%d محرك بحث غير متوفر",
	"results.unavailable_title": "هذه المحركات لم تُجب",
	"results.answer":            "إجابة",
	"results.none":              "لا نتائج.",
	"results.none_hint":         "جرّب صياغة أخرى أو فئة أخرى أو مرشّحات أقل.",
	"results.did_you_mean":      "هل تقصد %s؟",
	"results.pagination":        "ترقيم الصفحات",
	"results.previous":          "السابق",
	"results.next":              "التالي",
	"results.page":              "صفحة %d",

	// Sidebar headings.
	"sidebar.time_range":  "الفترة الزمنية",
	"sidebar.safe_search": "البحث الآمن",
	"sidebar.language":    "اللغة",
	"sidebar.engines":     "المحركات (%d)",
	"sidebar.timings":     "أزمنة الاستجابة",

	// Time range filter.
	"time_range.any":   "أي وقت",
	"time_range.day":   "آخر يوم",
	"time_range.week":  "آخر أسبوع",
	"time_range.month": "آخر شهر",
	"time_range.year":  "آخر سنة",

	// Safe search filter.
	"safe_search.off":      "معطّل",
	"safe_search.moderate": "متوسط",
	"safe_search.strict":   "صارم",

	// Language picker.
	"language.default":          "افتراضي",
	"language.any":              "أي لغة",
	"language.instance_default": "افتراضي النسخة",

	// Theme.
	"preferences.theme": "المظهر",
	"theme.auto":        "حسب النظام",
	"theme.light":       "فاتح",
	"theme.dark":        "داكن",

	// Preferences form.
	"preferences.intro":            "يُخزَّن في ملف تعريف ارتباط موقّع على هذا الجهاز فقط. لا يُرسَل شيء إلى خادم نتحكم به، ولا يوجد حساب.",
	"preferences.saved":            "تم حفظ التفضيلات.",
	"preferences.save":             "حفظ التفضيلات",
	"preferences.reset":            "العودة إلى الإعدادات الافتراضية",
	"preferences.back":             "رجوع إلى البحث",
	"preferences.default_category": "الفئة الافتراضية",
	"preferences.form_method":      "طريقة نموذج البحث",
	"preferences.method_get":       "GET — روابط قابلة للمشاركة",
	"preferences.method_post":      "POST — يُبقي الاستعلامات خارج الروابط والسجلات",
	"preferences.cookie_note":      "ملفات تعريف الارتباط على هذا الخادم: %s — الوحيد الذي نضعه. موقّع بـ HMAC، لذا فإن تعديله يجعله غير صالح بدلًا من تغيير إعداداتك.",

	// About page.
	"about.title":            "حول",
	"about.intro":            "محرّك بحث وصفي: استعلام واحد، محركات كثيرة، وإجابة واحدة مدموجة ومعاد ترتيبها. لا حساب، لا ملف تعريفي، لا إعلانات.",
	"about.version":          "الإصدار",
	"about.build":            "البناء",
	"about.uptime":           "مدة التشغيل",
	"about.licence":          "الترخيص",
	"about.formats":          "صيغ الإخراج",
	"about.engines_summary":  "%d مضمَّن، %d مفعَّل",
	"about.privacy_heading":  "ما يحدث لاستعلامك",
	"about.privacy_routing":  "يُرسَل إلى المحركات التي تخدم الفئة المطلوبة — ولا شيء غيرها.",
	"about.privacy_memory":   "لا يُكتب شيء على القرص؛ العدّادات لكل محرك في الذاكرة وتُصفَّر عند إعادة التشغيل.",
	"about.privacy_cookie":   "لا يُضبط أي ملف تعريف ارتباط إلا إذا حفظت التفضيلات، وذلك الملف موقّع.",
	"about.privacy_tracking": "تُنظَّف روابط النتائج من معاملات التتبّع قبل عرضها.",
	"about.by_category":      "المحركات حسب الفئة",
	"about.col_category":     "الفئة",
	"about.credits":          "شكر وتقدير",
	"about.credits_text":     "تنفيذ مستقل بلغة Go مستوحى من SearXNG (AGPL-3.0-or-later). نُقلت منه معرفة طلبات المحركات وتحليلها، أما تنفيذ Go فأصلي. يُوزَّع هذا الخادم تحت الترخيص نفسه.",

	// Footer links.
	"footer.preferences": "التفضيلات",
	"footer.about":       "حول",
	"footer.config":      "الإعدادات",
	"footer.stats":       "الإحصاءات",
	"footer.search":      "بحث",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// persianCatalogue is the Persian UI text.
//
// Persian has a single plural form for counted nouns in this UI's register
// ("%d نتیجه" reads correctly for 1 and for 12), so both result-count keys
// carry the same wording.
var persianCatalogue = catalogue{
	// Shared words.
	"common.search":      "جستجو",
	"common.home":        "خانه",
	"common.preferences": "تنظیمات",
	"common.categories":  "دسته‌ها",
	"common.engines":     "موتورها",

	// Home page.
	"index.placeholder":  "بدون ردیابی در وب جستجو کنید",
	"index.tagline":      "در وب جستجو کنید.",
	"index.tagline_note": "بدون نمایه، بدون ردیابی، بدون تبلیغات.",
	"index.stats":        "%d موتور · %d دسته · خروجی JSON، CSV و RSS",

	// Results.
	"results.count":             "%d نتیجه",
	"results.count_one":         "%d نتیجه",
	"results.showing":           "نمایش %d از %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d موتور در دسترس نیست",
	"results.unavailable_one":   "%d موتور در دسترس نیست",
	"results.unavailable_title": "این موتورها پاسخ ندادند",
	"results.answer":            "پاسخ",
	"results.none":              "نتیجه‌ای نیست.",
	"results.none_hint":         "عبارت دیگری، دسته دیگری یا فیلترهای کمتر را امتحان کنید.",
	"results.did_you_mean":      "منظورتان %s بود؟",
	"results.pagination":        "صفحه‌بندی",
	"results.previous":          "قبلی",
	"results.next":              "بعدی",
	"results.page":              "صفحه %d",

	// Sidebar headings.
	"sidebar.time_range":  "بازه زمانی",
	"sidebar.safe_search": "جستجوی ایمن",
	"sidebar.language":    "زبان",
	"sidebar.engines":     "موتورها (%d)",
	"sidebar.timings":     "زمان پاسخ",

	// Time range filter.
	"time_range.any":   "هر زمان",
	"time_range.day":   "روز گذشته",
	"time_range.week":  "هفته گذشته",
	"time_range.month": "ماه گذشته",
	"time_range.year":  "سال گذشته",

	// Safe search filter.
	"safe_search.off":      "خاموش",
	"safe_search.moderate": "متوسط",
	"safe_search.strict":   "سخت‌گیرانه",

	// Language picker.
	"language.default":          "پیش‌فرض",
	"language.any":              "همه زبان‌ها",
	"language.instance_default": "پیش‌فرض نمونه",

	// Theme.
	"preferences.theme": "پوسته",
	"theme.auto":        "هماهنگ با سیستم",
	"theme.light":       "روشن",
	"theme.dark":        "تیره",

	// Preferences form.
	"preferences.intro":            "فقط روی این دستگاه و در یک کوکی امضاشده ذخیره می‌شود. چیزی به سروری که در اختیار ما باشد فرستاده نمی‌شود و حساب کاربری هم وجود ندارد.",
	"preferences.saved":            "تنظیمات ذخیره شد.",
	"preferences.save":             "ذخیره تنظیمات",
	"preferences.reset":            "بازگشت به پیش‌فرض‌ها",
	"preferences.back":             "بازگشت به جستجو",
	"preferences.default_category": "دسته پیش‌فرض",
	"preferences.form_method":      "روش فرم جستجو",
	"preferences.method_get":       "GET — نشانی‌های قابل اشتراک",
	"preferences.method_post":      "POST — پرس‌وجوها را از نشانی‌ها و گزارش‌ها بیرون نگه می‌دارد",
	"preferences.cookie_note":      "کوکی‌های این نمونه: %s — تنها کوکی‌ای که ما می‌گذاریم. با HMAC امضا شده است، بنابراین ویرایش آن به‌جای تغییر تنظیمات، آن را بی‌اعتبار می‌کند.",

	// About page.
	"about.title":            "درباره",
	"about.intro":            "یک فراجستجوگر: یک پرس‌وجو، موتورهای بسیار، یک پاسخ ادغام‌شده و دوباره رتبه‌بندی‌شده. بدون حساب، بدون نمایه، بدون تبلیغات.",
	"about.version":          "نسخه",
	"about.build":            "ساخت",
	"about.uptime":           "مدت اجرا",
	"about.licence":          "پروانه",
	"about.formats":          "قالب‌های خروجی",
	"about.engines_summary":  "%d تعبیه‌شده، %d فعال",
	"about.privacy_heading":  "با پرس‌وجوی شما چه می‌شود",
	"about.privacy_routing":  "فقط به موتورهایی فرستاده می‌شود که دسته درخواستی را پوشش می‌دهند — و به هیچ جای دیگری.",
	"about.privacy_memory":   "چیزی روی دیسک نوشته نمی‌شود؛ شمارنده‌های هر موتور در حافظه‌اند و با راه‌اندازی دوباره صفر می‌شوند.",
	"about.privacy_cookie":   "تا وقتی تنظیمات را ذخیره نکنید کوکی‌ای گذاشته نمی‌شود، و همان کوکی امضاشده است.",
	"about.privacy_tracking": "پیوندهای نتیجه پیش از نمایش از پارامترهای ردیابی پاک می‌شوند.",
	"about.by_category":      "موتورها بر پایه دسته",
	"about.col_category":     "دسته",
	"about.credits":          "قدردانی",
	"about.credits_text":     "پیاده‌سازی مستقل با زبان Go، الهام‌گرفته از SearXNG (AGPL-3.0-or-later). دانش درخواست و تجزیه موتورها از آنجا منتقل شده و پیاده‌سازی Go اصلی است. این نمونه با همان پروانه توزیع می‌شود.",

	// Footer links.
	"footer.preferences": "تنظیمات",
	"footer.about":       "درباره",
	"footer.config":      "پیکربندی",
	"footer.stats":       "آمار",
	"footer.search":      "جستجو",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// polishCatalogue is the Polish UI text.
//
// The count keys carry the general (many) form, like the Russian catalogue: a
// caller that only knows two forms still reads correctly for every count. The
// few and many forms are in pluralOverrides, and the deviation from CLDR at 21,
// 31, … is described on registerExtraPluralRules.
var polishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Szukaj",
	"common.home":        "Strona główna",
	"common.preferences": "Ustawienia",
	"common.categories":  "Kategorie",
	"common.engines":     "Wyszukiwarki",

	// Home page.
	"index.placeholder":  "Szukaj w sieci bez śledzenia",
	"index.tagline":      "Szukaj w sieci.",
	"index.tagline_note": "Bez profilu, bez śledzenia, bez reklam.",
	"index.stats":        "%d wyszukiwarek · %d kategorii · wyjście w formatach JSON, CSV i RSS",

	// Results.
	"results.count":             "%d wyników",
	"results.count_one":         "%d wynik",
	"results.showing":           "wyświetlono %d z %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d wyszukiwarek niedostępnych",
	"results.unavailable_one":   "%d wyszukiwarka niedostępna",
	"results.unavailable_title": "Te wyszukiwarki nie odpowiedziały",
	"results.answer":            "Odpowiedź",
	"results.none":              "Brak wyników.",
	"results.none_hint":         "Spróbuj innego sformułowania, innej kategorii lub mniejszej liczby filtrów.",
	"results.did_you_mean":      "Czy chodziło o %s?",
	"results.pagination":        "Nawigacja po stronach",
	"results.previous":          "Poprzednia",
	"results.next":              "Następna",
	"results.page":              "Strona %d",

	// Sidebar headings.
	"sidebar.time_range":  "Zakres czasu",
	"sidebar.safe_search": "Bezpieczne wyszukiwanie",
	"sidebar.language":    "Język",
	"sidebar.engines":     "Wyszukiwarki (%d)",
	"sidebar.timings":     "Czasy odpowiedzi",

	// Time range filter.
	"time_range.any":   "Dowolny czas",
	"time_range.day":   "Ostatni dzień",
	"time_range.week":  "Ostatni tydzień",
	"time_range.month": "Ostatni miesiąc",
	"time_range.year":  "Ostatni rok",

	// Safe search filter.
	"safe_search.off":      "Wyłączone",
	"safe_search.moderate": "Umiarkowane",
	"safe_search.strict":   "Ścisłe",

	// Language picker.
	"language.default":          "Domyślny",
	"language.any":              "Dowolny język",
	"language.instance_default": "Domyślny instancji",

	// Theme.
	"preferences.theme": "Motyw",
	"theme.auto":        "Zgodnie z systemem",
	"theme.light":       "Jasny",
	"theme.dark":        "Ciemny",

	// Preferences form.
	"preferences.intro":            "Przechowywane tylko na tym urządzeniu, w podpisanym pliku cookie. Nic nie jest wysyłane na serwer, który kontrolujemy, i nie ma konta.",
	"preferences.saved":            "Ustawienia zapisane.",
	"preferences.save":             "Zapisz ustawienia",
	"preferences.reset":            "Przywróć domyślne",
	"preferences.back":             "Wróć do wyszukiwania",
	"preferences.default_category": "Domyślna kategoria",
	"preferences.form_method":      "Metoda formularza wyszukiwania",
	"preferences.method_get":       "GET — linki do udostępniania",
	"preferences.method_post":      "POST — zapytania nie trafiają do adresów URL i logów",
	"preferences.cookie_note":      "Pliki cookie w tej instancji: %s — jedyny, który ustawiamy. Jest podpisany przez HMAC, więc edycja unieważnia go, zamiast zmieniać ustawienia.",

	// About page.
	"about.title":            "O projekcie",
	"about.intro":            "Wyszukiwarka metainformacyjna: jedno zapytanie, wiele wyszukiwarek, jedna scalona i ponownie uszeregowana odpowiedź. Bez konta, bez profilu, bez reklam.",
	"about.version":          "Wersja",
	"about.build":            "Kompilacja",
	"about.uptime":           "Czas działania",
	"about.licence":          "Licencja",
	"about.formats":          "Formaty wyjściowe",
	"about.engines_summary":  "%d wkompilowanych, %d włączonych",
	"about.privacy_heading":  "Co się dzieje z zapytaniem",
	"about.privacy_routing":  "Jest wysyłane tylko do wyszukiwarek obsługujących wybraną kategorię — i nigdzie indziej.",
	"about.privacy_memory":   "Nic nie jest zapisywane na dysku; liczniki poszczególnych wyszukiwarek żyją w pamięci i zerują się po restarcie.",
	"about.privacy_cookie":   "Cookie nie jest ustawiane, chyba że zapiszesz ustawienia, a to cookie jest podpisane.",
	"about.privacy_tracking": "Linki w wynikach są czyszczone z parametrów śledzących przed wyświetleniem.",
	"about.by_category":      "Wyszukiwarki według kategorii",
	"about.col_category":     "Kategoria",
	"about.credits":          "Podziękowania",
	"about.credits_text":     "Niezależna implementacja w Go, inspirowana SearXNG (AGPL-3.0-or-later). Wiedza o zapytaniach i parsowaniu wyszukiwarek została z niej przeniesiona; implementacja w Go jest oryginalna. Ta instancja jest rozpowszechniana na tej samej licencji.",

	// Footer links.
	"footer.preferences": "ustawienia",
	"footer.about":       "o projekcie",
	"footer.config":      "konfiguracja",
	"footer.stats":       "statystyki",
	"footer.search":      "szukaj",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// swedishCatalogue is the Swedish UI text.
//
// Swedish has one/other: "%d resultat" is both the singular and the plural of
// resultat, so the two keys differ only where the noun does (engine/sökmotor —
// sökmotorer).
var swedishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Sök",
	"common.home":        "Startsida",
	"common.preferences": "Inställningar",
	"common.categories":  "Kategorier",
	"common.engines":     "Sökmotorer",

	// Home page.
	"index.placeholder":  "Sök på webben utan att bli spårad",
	"index.tagline":      "Sök på webben.",
	"index.tagline_note": "Ingen profil, ingen spårning, inga annonser.",
	"index.stats":        "%d sökmotorer · %d kategorier · utdata som JSON, CSV och RSS",

	// Results.
	"results.count":             "%d resultat",
	"results.count_one":         "%d resultat",
	"results.showing":           "visar %d av %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d sökmotorer otillgängliga",
	"results.unavailable_one":   "%d sökmotor otillgänglig",
	"results.unavailable_title": "De här sökmotorerna svarade inte",
	"results.answer":            "Svar",
	"results.none":              "Inga resultat.",
	"results.none_hint":         "Prova en annan formulering, en annan kategori eller färre filter.",
	"results.did_you_mean":      "Menade du %s?",
	"results.pagination":        "Sidnavigering",
	"results.previous":          "Föregående",
	"results.next":              "Nästa",
	"results.page":              "Sida %d",

	// Sidebar headings.
	"sidebar.time_range":  "Tidsintervall",
	"sidebar.safe_search": "Säker sökning",
	"sidebar.language":    "Språk",
	"sidebar.engines":     "Sökmotorer (%d)",
	"sidebar.timings":     "Svarstider",

	// Time range filter.
	"time_range.any":   "All tid",
	"time_range.day":   "Senaste dygnet",
	"time_range.week":  "Senaste veckan",
	"time_range.month": "Senaste månaden",
	"time_range.year":  "Senaste året",

	// Safe search filter.
	"safe_search.off":      "Av",
	"safe_search.moderate": "Måttlig",
	"safe_search.strict":   "Strikt",

	// Language picker.
	"language.default":          "Standard",
	"language.any":              "Alla språk",
	"language.instance_default": "Instansens standard",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Följ systemet",
	"theme.light":       "Ljust",
	"theme.dark":        "Mörkt",

	// Preferences form.
	"preferences.intro":            "Sparas bara på den här enheten, i en signerad kaka. Inget skickas till en server vi kontrollerar, och det finns inget konto.",
	"preferences.saved":            "Inställningarna är sparade.",
	"preferences.save":             "Spara inställningar",
	"preferences.reset":            "Återställ till standard",
	"preferences.back":             "Tillbaka till sökningen",
	"preferences.default_category": "Standardkategori",
	"preferences.form_method":      "Metod för sökformuläret",
	"preferences.method_get":       "GET — delbara webbadresser",
	"preferences.method_post":      "POST — håller sökningar borta från webbadresser och loggar",
	"preferences.cookie_note":      "Kakor på den här instansen: %s — den enda vi sätter. Den är HMAC-signerad, så en ändring gör den ogiltig i stället för att ändra dina inställningar.",

	// About page.
	"about.title":            "Om",
	"about.intro":            "En metaskökmotor: en fråga, många sökmotorer, ett sammanfogat och omrankat svar. Inget konto, ingen profil, ingen reklam.",
	"about.version":          "Version",
	"about.build":            "Bygge",
	"about.uptime":           "Drifttid",
	"about.licence":          "Licens",
	"about.formats":          "Utdataformat",
	"about.engines_summary":  "%d inbyggda, %d aktiva",
	"about.privacy_heading":  "Vad som händer med din fråga",
	"about.privacy_routing":  "Den skickas till de sökmotorer som betjänar den valda kategorin — inget annat.",
	"about.privacy_memory":   "Inget skrivs till disk; räknarna per sökmotor ligger i minnet och nollställs vid omstart.",
	"about.privacy_cookie":   "Ingen kaka sätts om du inte sparar inställningar, och den kakan är signerad.",
	"about.privacy_tracking": "Länkar i resultaten rensas från spårningsparametrar innan de visas.",
	"about.by_category":      "Sökmotorer per kategori",
	"about.col_category":     "Kategori",
	"about.credits":          "Tack",
	"about.credits_text":     "En oberoende Go-implementation inspirerad av SearXNG (AGPL-3.0-or-later). Kunskap om sökmotorernas anrop och parsning har förts över därifrån; Go-implementationen är egen. Den här instansen distribueras under samma licens.",

	// Footer links.
	"footer.preferences": "inställningar",
	"footer.about":       "om",
	"footer.config":      "konfiguration",
	"footer.stats":       "statistik",
	"footer.search":      "sök",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// czechCatalogue is the Czech UI text.
//
// Like Polish, the count keys carry the general (many) form and the few form
// lives in pluralOverrides. Czech disagrees with the Russian rule at 22–24,
// 32–34, … ("22 výsledků", where the rule selects "few"); that is recorded on
// registerExtraPluralRules and pinned by TestExtraPluralCzech.
var czechCatalogue = catalogue{
	// Shared words.
	"common.search":      "Hledat",
	"common.home":        "Domů",
	"common.preferences": "Nastavení",
	"common.categories":  "Kategorie",
	"common.engines":     "Vyhledávače",

	// Home page.
	"index.placeholder":  "Hledejte na webu bez sledování",
	"index.tagline":      "Hledejte na webu.",
	"index.tagline_note": "Žádný profil, žádné sledování, žádné reklamy.",
	"index.stats":        "%d vyhledávačů · %d kategorií · výstup JSON, CSV a RSS",

	// Results.
	"results.count":             "%d výsledků",
	"results.count_one":         "%d výsledek",
	"results.showing":           "zobrazeno %d z %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d vyhledávačů nedostupných",
	"results.unavailable_one":   "%d vyhledávač nedostupný",
	"results.unavailable_title": "Tyto vyhledávače neodpověděly",
	"results.answer":            "Odpověď",
	"results.none":              "Žádné výsledky.",
	"results.none_hint":         "Zkuste jinou formulaci, jinou kategorii nebo méně filtrů.",
	"results.did_you_mean":      "Mysleli jste %s?",
	"results.pagination":        "Stránkování",
	"results.previous":          "Předchozí",
	"results.next":              "Další",
	"results.page":              "Strana %d",

	// Sidebar headings.
	"sidebar.time_range":  "Časové rozmezí",
	"sidebar.safe_search": "Bezpečné hledání",
	"sidebar.language":    "Jazyk",
	"sidebar.engines":     "Vyhledávače (%d)",
	"sidebar.timings":     "Doby odezvy",

	// Time range filter.
	"time_range.any":   "Kdykoli",
	"time_range.day":   "Poslední den",
	"time_range.week":  "Poslední týden",
	"time_range.month": "Poslední měsíc",
	"time_range.year":  "Poslední rok",

	// Safe search filter.
	"safe_search.off":      "Vypnuto",
	"safe_search.moderate": "Střední",
	"safe_search.strict":   "Přísné",

	// Language picker.
	"language.default":          "Výchozí",
	"language.any":              "Jakýkoli jazyk",
	"language.instance_default": "Výchozí pro instanci",

	// Theme.
	"preferences.theme": "Motiv",
	"theme.auto":        "Podle systému",
	"theme.light":       "Světlý",
	"theme.dark":        "Tmavý",

	// Preferences form.
	"preferences.intro":            "Ukládá se jen na tomto zařízení, v podepsané cookies. Nic se neposílá na námi provozovaný server a účet neexistuje.",
	"preferences.saved":            "Nastavení uloženo.",
	"preferences.save":             "Uložit nastavení",
	"preferences.reset":            "Obnovit výchozí",
	"preferences.back":             "Zpět na hledání",
	"preferences.default_category": "Výchozí kategorie",
	"preferences.form_method":      "Metoda vyhledávacího formuláře",
	"preferences.method_get":       "GET — adresy lze sdílet",
	"preferences.method_post":      "POST — dotazy zůstávají mimo adresy a logy",
	"preferences.cookie_note":      "Cookies na této instanci: %s — jediná, kterou nastavujeme. Je podepsaná pomocí HMAC, takže její úprava ji zneplatní, místo aby změnila vaše nastavení.",

	// About page.
	"about.title":            "O projektu",
	"about.intro":            "Metavyhledávač: jeden dotaz, mnoho vyhledávačů, jedna sloučená a přeuspořádaná odpověď. Bez účtu, bez profilu, bez reklam.",
	"about.version":          "Verze",
	"about.build":            "Sestavení",
	"about.uptime":           "Doba běhu",
	"about.licence":          "Licence",
	"about.formats":          "Výstupní formáty",
	"about.engines_summary":  "%d zabudováno, %d zapnuto",
	"about.privacy_heading":  "Co se děje s vaším dotazem",
	"about.privacy_routing":  "Posílá se jen vyhledávačům, které obsluhují zvolenou kategorii — a nikam jinam.",
	"about.privacy_memory":   "Na disk se nic nezapisuje; počítadla pro jednotlivé vyhledávače jsou v paměti a při restartu se vynulují.",
	"about.privacy_cookie":   "Cookies se nenastaví, pokud neuložíte nastavení, a ta cookies je podepsaná.",
	"about.privacy_tracking": "Odkazy ve výsledcích se před zobrazením zbaví parametrů sledování.",
	"about.by_category":      "Vyhledávače podle kategorií",
	"about.col_category":     "Kategorie",
	"about.credits":          "Poděkování",
	"about.credits_text":     "Nezávislá implementace v Go inspirovaná SearXNG (AGPL-3.0-or-later). Znalosti o požadavcích a parserech vyhledávačů jsou odtud převzaté; implementace v Go je původní. Tato instance se šíří pod stejnou licencí.",

	// Footer links.
	"footer.preferences": "nastavení",
	"footer.about":       "o projektu",
	"footer.config":      "konfigurace",
	"footer.stats":       "statistiky",
	"footer.search":      "hledat",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// greekCatalogue is the Greek UI text.
//
// Greek has one/other, and the neuter plural αποτελέσματα is the general form;
// the singular αποτέλεσμα is what results.count_one carries.
var greekCatalogue = catalogue{
	// Shared words.
	"common.search":      "Αναζήτηση",
	"common.home":        "Αρχική",
	"common.preferences": "Προτιμήσεις",
	"common.categories":  "Κατηγορίες",
	"common.engines":     "Μηχανές",

	// Home page.
	"index.placeholder":  "Αναζητήστε στον ιστό χωρίς παρακολούθηση",
	"index.tagline":      "Αναζητήστε στον ιστό.",
	"index.tagline_note": "Χωρίς προφίλ, χωρίς παρακολούθηση, χωρίς διαφημίσεις.",
	"index.stats":        "%d μηχανές · %d κατηγορίες · έξοδος JSON, CSV και RSS",

	// Results.
	"results.count":             "%d αποτελέσματα",
	"results.count_one":         "%d αποτέλεσμα",
	"results.showing":           "εμφάνιση %d από %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d μηχανές μη διαθέσιμες",
	"results.unavailable_one":   "%d μηχανή μη διαθέσιμη",
	"results.unavailable_title": "Αυτές οι μηχανές δεν απάντησαν",
	"results.answer":            "Απάντηση",
	"results.none":              "Κανένα αποτέλεσμα.",
	"results.none_hint":         "Δοκιμάστε διαφορετική διατύπωση, άλλη κατηγορία ή λιγότερα φίλτρα.",
	"results.did_you_mean":      "Μήπως εννοούσατε %s;",
	"results.pagination":        "Σελιδοποίηση",
	"results.previous":          "Προηγούμενη",
	"results.next":              "Επόμενη",
	"results.page":              "Σελίδα %d",

	// Sidebar headings.
	"sidebar.time_range":  "Χρονικό εύρος",
	"sidebar.safe_search": "Ασφαλής αναζήτηση",
	"sidebar.language":    "Γλώσσα",
	"sidebar.engines":     "Μηχανές (%d)",
	"sidebar.timings":     "Χρόνοι απόκρισης",

	// Time range filter.
	"time_range.any":   "Οποτεδήποτε",
	"time_range.day":   "Τελευταία ημέρα",
	"time_range.week":  "Τελευταία εβδομάδα",
	"time_range.month": "Τελευταίος μήνας",
	"time_range.year":  "Τελευταίο έτος",

	// Safe search filter.
	"safe_search.off":      "Ανενεργό",
	"safe_search.moderate": "Μέτριο",
	"safe_search.strict":   "Αυστηρό",

	// Language picker.
	"language.default":          "Προεπιλογή",
	"language.any":              "Οποιαδήποτε γλώσσα",
	"language.instance_default": "Προεπιλογή στιγμιοτύπου",

	// Theme.
	"preferences.theme": "Θέμα",
	"theme.auto":        "Όπως το σύστημα",
	"theme.light":       "Φωτεινό",
	"theme.dark":        "Σκούρο",

	// Preferences form.
	"preferences.intro":            "Αποθηκεύεται μόνο σε αυτή τη συσκευή, σε υπογεγραμμένο cookie. Τίποτα δεν αποστέλλεται σε διακομιστή που ελέγχουμε και δεν υπάρχει λογαριασμός.",
	"preferences.saved":            "Οι προτιμήσεις αποθηκεύτηκαν.",
	"preferences.save":             "Αποθήκευση προτιμήσεων",
	"preferences.reset":            "Επαναφορά προεπιλογών",
	"preferences.back":             "Πίσω στην αναζήτηση",
	"preferences.default_category": "Προεπιλεγμένη κατηγορία",
	"preferences.form_method":      "Μέθοδος φόρμας αναζήτησης",
	"preferences.method_get":       "GET — διευθύνσεις κοινής χρήσης",
	"preferences.method_post":      "POST — κρατά τα ερωτήματα έξω από διευθύνσεις και αρχεία καταγραφής",
	"preferences.cookie_note":      "Cookies σε αυτό το στιγμιότυπο: %s — το μόνο που ορίζουμε. Είναι υπογεγραμμένο με HMAC, οπότε η επεξεργασία του το ακυρώνει αντί να αλλάξει τις ρυθμίσεις σας.",

	// About page.
	"about.title":            "Σχετικά",
	"about.intro":            "Μια μηχανή μετα-αναζήτησης: ένα ερώτημα, πολλές μηχανές, μία ενοποιημένη και επαναταξινομημένη απάντηση. Χωρίς λογαριασμό, χωρίς προφίλ, χωρίς διαφημίσεις.",
	"about.version":          "Έκδοση",
	"about.build":            "Κατασκευή",
	"about.uptime":           "Χρόνος λειτουργίας",
	"about.licence":          "Άδεια",
	"about.formats":          "Μορφές εξόδου",
	"about.engines_summary":  "%d ενσωματωμένες, %d ενεργές",
	"about.privacy_heading":  "Τι γίνεται με το ερώτημά σας",
	"about.privacy_routing":  "Αποστέλλεται μόνο στις μηχανές που εξυπηρετούν την κατηγορία που ζητήσατε — πουθενά αλλού.",
	"about.privacy_memory":   "Τίποτα δεν γράφεται στον δίσκο· οι μετρητές ανά μηχανή μένουν στη μνήμη και μηδενίζονται με την επανεκκίνηση.",
	"about.privacy_cookie":   "Δεν ορίζεται cookie αν δεν αποθηκεύσετε προτιμήσεις, και αυτό το cookie είναι υπογεγραμμένο.",
	"about.privacy_tracking": "Οι σύνδεσμοι των αποτελεσμάτων καθαρίζονται από παραμέτρους παρακολούθησης πριν εμφανιστούν.",
	"about.by_category":      "Μηχανές ανά κατηγορία",
	"about.col_category":     "Κατηγορία",
	"about.credits":          "Ευχαριστίες",
	"about.credits_text":     "Μια ανεξάρτητη υλοποίηση σε Go, εμπνευσμένη από το SearXNG (AGPL-3.0-or-later). Η γνώση για τα αιτήματα και τους αναλυτές των μηχανών μεταφέρθηκε από εκεί· η υλοποίηση σε Go είναι πρωτότυπη. Αυτό το στιγμιότυπο διανέμεται με την ίδια άδεια.",

	// Footer links.
	"footer.preferences": "προτιμήσεις",
	"footer.about":       "σχετικά",
	"footer.config":      "διαμόρφωση",
	"footer.stats":       "στατιστικά",
	"footer.search":      "αναζήτηση",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}
