package i18n

// This file carries ten catalogues: af, bg, bn, bo, ca, cy, da, dv, eo and et.
// It is data only — the lookup logic stays in i18n.go and the plural, number
// and date tables stay in formats.go, which does not yet know these locales.
//
// Translation policy is catalog.go's: only user-visible UI text lives here.
// Product names and output-format labels (JSON, CSV, RSS, OpenSearch) and the
// HTTP and signing terms (GET, POST, HMAC) stay as they are, and every fmt verb
// is carried over from the English template unchanged, because the callers
// format the translated template with the same arguments.
//
// Two shapes were a judgement call rather than a translation:
//
//   - bo: Tibetan does not mark plurality on counted nouns, so results.count
//     and results.count_one carry the same wording, exactly like the Chinese
//     and Japanese catalogues do. The general form has to read correctly for
//     every count.
//   - dv: written in Thaana, right to left. No key carries a bidi control
//     character: the page's own direction attribute orders the text, and an
//     embedded override in a message would reorder the surrounding markup.
//
// The other eight are one/other languages here: results.count carries the
// general form and results.count_one the singular, the way English and German
// already split them.

// afrikaansCatalogue is the Afrikaans UI text.
var afrikaansCatalogue = catalogue{
	// Shared words.
	"common.search":      "Soek",
	"common.home":        "Tuisblad",
	"common.preferences": "Voorkeure",
	"common.categories":  "Kategorieë",
	"common.engines":     "Enjins",

	// Home page.
	"index.placeholder":  "Soek op die web sonder dat jy gevolg word",
	"index.tagline":      "Soek op die web.",
	"index.tagline_note": "Geen profiel, geen naspeuring, geen advertensies.",
	"index.stats":        "%d enjins · %d kategorieë · uitset as JSON, CSV en RSS",

	// Results.
	"results.count":             "%d resultate",
	"results.count_one":         "%d resultaat",
	"results.showing":           "%d van %d word gewys",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d enjins nie beskikbaar nie",
	"results.unavailable_one":   "%d enjin nie beskikbaar nie",
	"results.unavailable_title": "Hierdie enjins het nie geantwoord nie",
	"results.answer":            "Antwoord",
	"results.none":              "Geen resultate nie.",
	"results.none_hint":         "Probeer 'n ander bewoording, 'n ander kategorie of minder filters.",
	"results.did_you_mean":      "Het jy %s bedoel?",
	"results.pagination":        "Bladsynavigasie",
	"results.previous":          "Vorige",
	"results.next":              "Volgende",
	"results.page":              "Bladsy %d",

	// Sidebar headings.
	"sidebar.time_range":  "Tydperk",
	"sidebar.safe_search": "Veilige soektog",
	"sidebar.language":    "Taal",
	"sidebar.engines":     "Enjins (%d)",
	"sidebar.timings":     "Reaksietye",

	// Time range filter.
	"time_range.any":   "Enige tyd",
	"time_range.day":   "Afgelope dag",
	"time_range.week":  "Afgelope week",
	"time_range.month": "Afgelope maand",
	"time_range.year":  "Afgelope jaar",

	// Safe search filter.
	"safe_search.off":      "Af",
	"safe_search.moderate": "Matig",
	"safe_search.strict":   "Streng",

	// Language picker.
	"language.default":          "Standaard",
	"language.any":              "Enige taal",
	"language.instance_default": "Standaard van die instansie",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Volg die stelsel",
	"theme.light":       "Lig",
	"theme.dark":        "Donker",

	// Preferences form.
	"preferences.intro":            "Word net op hierdie toestel in 'n ondertekende koekie gestoor. Niks word aan 'n bediener wat ons beheer gestuur nie, en daar is geen rekening nie.",
	"preferences.saved":            "Voorkeure gestoor.",
	"preferences.save":             "Stoor voorkeure",
	"preferences.reset":            "Herstel na standaard",
	"preferences.back":             "Terug na soek",
	"preferences.default_category": "Standaardkategorie",
	"preferences.form_method":      "Metode van die soekvorm",
	"preferences.method_get":       "GET — deelbare URL's",
	"preferences.method_post":      "POST — hou navrae uit URL's en logboeke",
	"preferences.cookie_note":      "Koekies op hierdie instansie: %s — die enigste een wat ons stel. Dit is met HMAC onderteken, so om dit te wysig maak dit ongeldig eerder as om jou instellings te verander.",

	// About page.
	"about.title":            "Oor",
	"about.intro":            "'n Metasoekenjin: een navraag, baie enjins, een saamgevoegde en herrangskikte antwoord. Geen rekening, geen profiel, geen advertensies nie.",
	"about.version":          "Weergawe",
	"about.build":            "Bou",
	"about.uptime":           "Werkingstyd",
	"about.licence":          "Lisensie",
	"about.formats":          "Uitsetformate",
	"about.engines_summary":  "%d ingebou, %d geaktiveer",
	"about.privacy_heading":  "Wat dit met jou navraag doen",
	"about.privacy_routing":  "Dit word net na die enjins gestuur wat die gevraagde kategorie bedien — niks anders nie.",
	"about.privacy_memory":   "Niks word op skyf geskryf nie; die tellers per enjin leef in die geheue en word by herbegin teruggesit.",
	"about.privacy_cookie":   "Geen koekie word gestel tensy jy voorkeure stoor nie, en daardie koekie is onderteken.",
	"about.privacy_tracking": "Skakels in resultate word van naspeurparameters skoon-gemaak voordat hulle gewys word.",
	"about.by_category":      "Enjins per kategorie",
	"about.col_category":     "Kategorie",
	"about.credits":          "Erkenning",
	"about.credits_text":     "'n Onafhanklike Go-implementering, geïnspireer deur SearXNG (AGPL-3.0-or-later). Kennis oor enjinversoeke en -ontleding is daarvan oorgeneem; die Go-implementering is oorspronklik. Hierdie instansie word onder dieselfde lisensie versprei.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "voorkeure",
	"footer.about":       "oor",
	"footer.config":      "konfigurasie",
	"footer.stats":       "statistieke",
	"footer.search":      "soek",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// bulgarianCatalogue is the Bulgarian UI text, in Cyrillic.
var bulgarianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Търсене",
	"common.home":        "Начало",
	"common.preferences": "Настройки",
	"common.categories":  "Категории",
	"common.engines":     "Търсачки",

	// Home page.
	"index.placeholder":  "Търсете в мрежата без проследяване",
	"index.tagline":      "Търсете в мрежата.",
	"index.tagline_note": "Без профил, без проследяване, без реклами.",
	"index.stats":        "%d търсачки · %d категории · изход като JSON, CSV и RSS",

	// Results.
	"results.count":             "%d резултата",
	"results.count_one":         "%d резултат",
	"results.showing":           "показани %d от %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d търсачки недостъпни",
	"results.unavailable_one":   "%d търсачка недостъпна",
	"results.unavailable_title": "Тези търсачки не отговориха",
	"results.answer":            "Отговор",
	"results.none":              "Няма резултати.",
	"results.none_hint":         "Опитайте друга формулировка, друга категория или по-малко филтри.",
	"results.did_you_mean":      "Имахте предвид %s?",
	"results.pagination":        "Странициране",
	"results.previous":          "Предишна",
	"results.next":              "Следваща",
	"results.page":              "Страница %d",

	// Sidebar headings.
	"sidebar.time_range":  "Период",
	"sidebar.safe_search": "Безопасно търсене",
	"sidebar.language":    "Език",
	"sidebar.engines":     "Търсачки (%d)",
	"sidebar.timings":     "Времена за отговор",

	// Time range filter.
	"time_range.any":   "За всяко време",
	"time_range.day":   "Последен ден",
	"time_range.week":  "Последна седмица",
	"time_range.month": "Последен месец",
	"time_range.year":  "Последна година",

	// Safe search filter.
	"safe_search.off":      "Изключено",
	"safe_search.moderate": "Умерено",
	"safe_search.strict":   "Строго",

	// Language picker.
	"language.default":          "По подразбиране",
	"language.any":              "Всеки език",
	"language.instance_default": "По подразбиране за инстанцията",

	// Theme.
	"preferences.theme": "Тема",
	"theme.auto":        "Като системата",
	"theme.light":       "Светла",
	"theme.dark":        "Тъмна",

	// Preferences form.
	"preferences.intro":            "Съхранява се само на това устройство, в подписана бисквитка. Нищо не се изпраща до сървър, който контролираме, и няма акаунт.",
	"preferences.saved":            "Настройките са запазени.",
	"preferences.save":             "Запази настройките",
	"preferences.reset":            "Връщане към стандартните",
	"preferences.back":             "Обратно към търсенето",
	"preferences.default_category": "Категория по подразбиране",
	"preferences.form_method":      "Метод на формата за търсене",
	"preferences.method_get":       "GET — споделими адреси",
	"preferences.method_post":      "POST — пази заявките извън адресите и журналите",
	"preferences.cookie_note":      "Бисквитки в тази инстанция: %s — единствената, която задаваме. Тя е подписана с HMAC, така че редактирането ѝ я прави невалидна, вместо да промени настройките ви.",

	// About page.
	"about.title":            "Относно",
	"about.intro":            "Метатърсачка: една заявка, много търсачки, един обединен и преподреден отговор. Без акаунт, без профил, без реклами.",
	"about.version":          "Версия",
	"about.build":            "Изграждане",
	"about.uptime":           "Време на работа",
	"about.licence":          "Лиценз",
	"about.formats":          "Формати на изхода",
	"about.engines_summary":  "%d вградени, %d включени",
	"about.privacy_heading":  "Какво прави със заявката ви",
	"about.privacy_routing":  "Тя се изпраща само до търсачките, които обслужват поисканата категория — и до нищо друго.",
	"about.privacy_memory":   "Нищо не се записва на диска; броячите за всяка търсачка живеят в паметта и се нулират при рестартиране.",
	"about.privacy_cookie":   "Не се задава бисквитка, освен ако не запазите настройки, а тази бисквитка е подписана.",
	"about.privacy_tracking": "Връзките в резултатите се почистват от параметри за проследяване, преди да бъдат показани.",
	"about.by_category":      "Търсачки по категория",
	"about.col_category":     "Категория",
	"about.credits":          "Благодарности",
	"about.credits_text":     "Независима реализация на Go, вдъхновена от SearXNG (AGPL-3.0-or-later). Знанията за заявките и парсването на търсачките са пренесени оттам; реализацията на Go е оригинална. Тази инстанция се разпространява под същия лиценз.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "настройки",
	"footer.about":       "относно",
	"footer.config":      "конфигурация",
	"footer.stats":       "статистика",
	"footer.search":      "търсене",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// bengaliCatalogue is the Bengali UI text, in Bengali script.
var bengaliCatalogue = catalogue{
	// Shared words.
	"common.search":      "খুঁজুন",
	"common.home":        "হোম",
	"common.preferences": "পছন্দসমূহ",
	"common.categories":  "বিভাগসমূহ",
	"common.engines":     "ইঞ্জিন",

	// Home page.
	"index.placeholder":  "ট্র্যাক না করেই ওয়েবে খুঁজুন",
	"index.tagline":      "ওয়েবে খুঁজুন।",
	"index.tagline_note": "কোনো প্রোফাইল নেই, ট্র্যাকিং নেই, বিজ্ঞাপন নেই।",
	"index.stats":        "%dটি ইঞ্জিন · %dটি বিভাগ · JSON, CSV ও RSS আউটপুট",

	// Results.
	"results.count":             "%dটি ফলাফল",
	"results.count_one":         "%dটি ফলাফল",
	"results.showing":           "%d / %dটি দেখানো হচ্ছে",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%dটি ইঞ্জিন অনুপলব্ধ",
	"results.unavailable_one":   "%dটি ইঞ্জিন অনুপলব্ধ",
	"results.unavailable_title": "এই ইঞ্জিনগুলি সাড়া দেয়নি",
	"results.answer":            "উত্তর",
	"results.none":              "কোনো ফলাফল নেই।",
	"results.none_hint":         "অন্য শব্দে, অন্য বিভাগে বা কম ফিল্টার দিয়ে চেষ্টা করুন।",
	"results.did_you_mean":      "আপনি কি %s বোঝাতে চেয়েছেন?",
	"results.pagination":        "পৃষ্ঠা বিভাজন",
	"results.previous":          "আগের",
	"results.next":              "পরের",
	"results.page":              "পৃষ্ঠা %d",

	// Sidebar headings.
	"sidebar.time_range":  "সময়সীমা",
	"sidebar.safe_search": "নিরাপদ অনুসন্ধান",
	"sidebar.language":    "ভাষা",
	"sidebar.engines":     "ইঞ্জিন (%d)",
	"sidebar.timings":     "লাগা সময়",

	// Time range filter.
	"time_range.any":   "যেকোনো সময়",
	"time_range.day":   "গত দিন",
	"time_range.week":  "গত সপ্তাহ",
	"time_range.month": "গত মাস",
	"time_range.year":  "গত বছর",

	// Safe search filter.
	"safe_search.off":      "বন্ধ",
	"safe_search.moderate": "মাঝারি",
	"safe_search.strict":   "কঠোর",

	// Language picker.
	"language.default":          "ডিফল্ট",
	"language.any":              "যেকোনো ভাষা",
	"language.instance_default": "ইনস্ট্যান্সের ডিফল্ট",

	// Theme.
	"preferences.theme": "থিম",
	"theme.auto":        "সিস্টেম অনুযায়ী",
	"theme.light":       "হালকা",
	"theme.dark":        "গাঢ়",

	// Preferences form.
	"preferences.intro":            "কেবল এই ডিভাইসে একটি সাইন করা কুকিতে সংরক্ষিত থাকে। আমাদের নিয়ন্ত্রিত কোনো সার্ভারে কিছু পাঠানো হয় না, এবং কোনো অ্যাকাউন্ট নেই।",
	"preferences.saved":            "পছন্দসমূহ সংরক্ষিত হয়েছে।",
	"preferences.save":             "পছন্দসমূহ সংরক্ষণ করুন",
	"preferences.reset":            "ডিফল্টে ফিরুন",
	"preferences.back":             "অনুসন্ধানে ফিরে যান",
	"preferences.default_category": "ডিফল্ট বিভাগ",
	"preferences.form_method":      "অনুসন্ধান ফর্মের পদ্ধতি",
	"preferences.method_get":       "GET — শেয়ারযোগ্য URL",
	"preferences.method_post":      "POST — কুয়েরি URL ও লগের বাইরে রাখে",
	"preferences.cookie_note":      "এই ইনস্ট্যান্সের কুকি: %s — আমরা কেবল এটিই সেট করি। এটি HMAC দিয়ে সাইন করা, তাই এটি সম্পাদনা করলে আপনার সেটিংস বদলায় না, বরং এটি অকার্যকর হয়ে যায়।",

	// About page.
	"about.title":            "পরিচিতি",
	"about.intro":            "একটি মেটাসার্চ ইঞ্জিন: একটি কুয়েরি, অনেক ইঞ্জিন, একটি একত্রিত ও পুনর্বিন্যস্ত উত্তর। কোনো অ্যাকাউন্ট নেই, প্রোফাইল নেই, বিজ্ঞাপন নেই।",
	"about.version":          "সংস্করণ",
	"about.build":            "বিল্ড",
	"about.uptime":           "সক্রিয় সময়",
	"about.licence":          "লাইসেন্স",
	"about.formats":          "আউটপুট ফরম্যাট",
	"about.engines_summary":  "%dটি অন্তর্ভুক্ত, %dটি সক্রিয়",
	"about.privacy_heading":  "আপনার কুয়েরি নিয়ে কী করা হয়",
	"about.privacy_routing":  "এটি কেবল সেই ইঞ্জিনগুলিতে পাঠানো হয় যারা অনুরোধ করা বিভাগ পরিবেশন করে — আর কোথাও নয়।",
	"about.privacy_memory":   "ডিস্কে কিছু লেখা হয় না; প্রতি-ইঞ্জিন কাউন্টার মেমরিতে থাকে এবং আবার চালু করলে রিসেট হয়।",
	"about.privacy_cookie":   "আপনি পছন্দ সংরক্ষণ না করলে কোনো কুকি সেট হয় না, আর সেই কুকিটি সাইন করা।",
	"about.privacy_tracking": "ফলাফলের লিঙ্ক দেখানোর আগে ট্র্যাকিং প্যারামিটার সরিয়ে দেওয়া হয়।",
	"about.by_category":      "বিভাগ অনুযায়ী ইঞ্জিন",
	"about.col_category":     "বিভাগ",
	"about.credits":          "কৃতজ্ঞতা",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) দ্বারা অনুপ্রাণিত একটি স্বতন্ত্র Go বাস্তবায়ন। ইঞ্জিনের অনুরোধ ও পার্সিংয়ের জ্ঞান সেখান থেকেই নেওয়া; Go বাস্তবায়নটি মৌলিক। এই ইনস্ট্যান্স একই লাইসেন্সের অধীনে বিতরণ করা হয়।",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "পছন্দসমূহ",
	"footer.about":       "পরিচিতি",
	"footer.config":      "কনফিগ",
	"footer.stats":       "পরিসংখ্যান",
	"footer.search":      "খোঁজা",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// tibetanCatalogue is the Tibetan UI text, in Tibetan script.
var tibetanCatalogue = catalogue{
	// Shared words.
	"common.search":      "འཚོལ་བཤེར།",
	"common.home":        "གཙོ་ངོས།",
	"common.preferences": "སྒྲིག་བཀོད།",
	"common.categories":  "སྡེ་ཚན།",
	"common.engines":     "འཚོལ་ཆས།",

	// Home page.
	"index.placeholder":  "རྗེས་འདེད་མེད་པར་དྲ་རྒྱའི་ནང་འཚོལ།",
	"index.tagline":      "དྲ་རྒྱའི་ནང་འཚོལ།",
	"index.tagline_note": "མིང་ཐོ་མེད། རྗེས་འདེད་མེད། བརྡ་ཁྱབ་མེད།",
	"index.stats":        "འཚོལ་ཆས་ %d · སྡེ་ཚན་ %d · JSON, CSV དང་ RSS ཐོན་སྐྱེད།",

	// Results.
	"results.count":             "འབྲས་བུ་ %d",
	"results.count_one":         "འབྲས་བུ་ %d",
	"results.showing":           "%d / %d བསྟན་ཡོད།",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "འཚོལ་ཆས་ %d མི་འདུག",
	"results.unavailable_one":   "འཚོལ་ཆས་ %d མི་འདུག",
	"results.unavailable_title": "འཚོལ་ཆས་འདི་དག་གིས་ལན་མ་བཏབ།",
	"results.answer":            "ལན།",
	"results.none":              "འབྲས་བུ་མི་འདུག",
	"results.none_hint":         "ཚིག་གཞན་པ་དང་། སྡེ་ཚན་གཞན་པ། ཡང་ན་ཞིབ་བཤེར་ཉུང་བ་བཅས་ཚོད་ལྟ་བྱེད།",
	"results.did_you_mean":      "ཁྱེད་ཀྱིས་ %s ལ་འཚོལ་འདོད་པ་ཡིན་པས?",
	"results.pagination":        "ཤོག་ངོས་བགོ་བཤའ།",
	"results.previous":          "སྔོན་མ།",
	"results.next":              "རྗེས་མ།",
	"results.page":              "ཤོག་ངོས་ %d",

	// Sidebar headings.
	"sidebar.time_range":  "དུས་ཚོད་ཀྱི་བར་།",
	"sidebar.safe_search": "བདེ་འཇགས་འཚོལ་བཤེར།",
	"sidebar.language":    "སྐད་ཡིག",
	"sidebar.engines":     "འཚོལ་ཆས། (%d)",
	"sidebar.timings":     "ལན་བཏབ་པའི་དུས་ཚོད།",

	// Time range filter.
	"time_range.any":   "དུས་ཚོད་གང་རུང་།",
	"time_range.day":   "ཉིན་གཅིག་སྔོན་མ།",
	"time_range.week":  "བདུན་ཕྲག་སྔོན་མ།",
	"time_range.month": "ཟླ་བ་སྔོན་མ།",
	"time_range.year":  "ལོ་སྔོན་མ།",

	// Safe search filter.
	"safe_search.off":      "བཀག་ཡོད།",
	"safe_search.moderate": "འབྲིང་བ།",
	"safe_search.strict":   "དམ་པོ།",

	// Language picker.
	"language.default":          "སྔོན་འཛིན།",
	"language.any":              "སྐད་ཡིག་གང་རུང་།",
	"language.instance_default": "མ་ལག་གི་སྔོན་འཛིན།",

	// Theme.
	"preferences.theme": "རྣམ་པ།",
	"theme.auto":        "མ་ལག་དང་མཐུན་པ།",
	"theme.light":       "དཀར་པོ།",
	"theme.dark":        "ནག་པོ།",

	// Preferences form.
	"preferences.intro":            "ཐོན་ཆས་འདིའི་ཐོག་གི་མིང་རྟགས་བཀོད་པའི་ཁུ་ཀི་ནང་དུ་ཁོ་ན་ཉར་ཚགས་བྱེད་ཀྱི་ཡོད། ང་ཚོས་དོ་དམ་བྱེད་པའི་སར་བར་ལ་གང་ཡང་བཏང་གི་མེད་ལ། རྩིས་ཐོ་ཡང་མེད།",
	"preferences.saved":            "སྒྲིག་བཀོད་ཉར་ཚགས་བྱས་སོང་།",
	"preferences.save":             "སྒྲིག་བཀོད་ཉར་ཚགས།",
	"preferences.reset":            "སྔོན་འཛིན་ལ་སླར་གསོ།",
	"preferences.back":             "འཚོལ་བཤེར་ལ་ལོག",
	"preferences.default_category": "སྔོན་འཛིན་སྡེ་ཚན།",
	"preferences.form_method":      "འཚོལ་བཤེར་གྱི་ཐབས་ལམ།",
	"preferences.method_get":       "GET — བརྒྱུད་སྤྲོད་ཐུབ་པའི་ URL",
	"preferences.method_post":      "POST — འཚོལ་ཚིག་ URL དང་ཐོ་ཡིག་ནང་མི་འཇུག",
	"preferences.cookie_note":      "མ་ལག་འདིའི་ཁུ་ཀི: %s — ང་ཚོས་བཞག་པའི་གཅིག་པུ་དེ་ཡིན། དེ་ HMAC ཡིས་མིང་རྟགས་བཀོད་ཡོད་པས། བཟོ་བཅོས་བྱས་ན་སྒྲིག་བཀོད་འགྱུར་བ་མིན་པར་དེ་ཕན་མེད་དུ་འགྲོ།",

	// About page.
	"about.title":            "སྐོར།",
	"about.intro":            "འཚོལ་བཤེར་མ་ལག་ཅིག: འཚོལ་ཚིག་གཅིག འཚོལ་ཆས་མང་པོ། བསྡུས་ཤིང་གོ་རིམ་བསྐྱར་སྒྲིག་བྱས་པའི་ལན་གཅིག རྩིས་ཐོ་མེད། མིང་ཐོ་མེད། བརྡ་ཁྱབ་མེད།",
	"about.version":          "པར་གཞི།",
	"about.build":            "བཟོ་སྟངས།",
	"about.uptime":           "ལས་འགུལ་དུས་ཚོད།",
	"about.licence":          "ཆོག་མཆན།",
	"about.formats":          "ཐོན་སྐྱེད་ཀྱི་རྣམ་པ།",
	"about.engines_summary":  "%d ནང་འདུས། %d སྒོ་ཕྱེ་ཡོད།",
	"about.privacy_heading":  "ཁྱེད་ཀྱི་འཚོལ་ཚིག་ལ་ཅི་བྱེད་ཀྱི་ཡོད",
	"about.privacy_routing":  "དེ་རྒྱུ་ཞུས་པའི་སྡེ་ཚན་ལ་ཞབས་ཞུ་བྱེད་པའི་འཚོལ་ཆས་ཁོ་ནར་བཏང་གི་ཡོད — གཞན་དུ་གང་ལའང་མི་བཏང་།",
	"about.privacy_memory":   "ཡིག་སྣོད་ལ་གང་ཡང་འབྲི་གི་མེད། འཚོལ་ཆས་རེ་རེའི་ཀའུན་ཐར་རྣམས་དྲན་ནུས་སུ་གནས་ཤིང་། བསྐྱར་འཛུགས་བྱེད་སྐབས་སླར་གསོ་བྱེད་ཀྱི་ཡོད།",
	"about.privacy_cookie":   "ཁྱེད་ཀྱིས་སྒྲིག་བཀོད་ཉར་ཚགས་མ་བྱས་ན་ཁུ་ཀི་མི་བཞག བཞག་པ་དེ་ཡང་མིང་རྟགས་བཀོད་ཡོད།",
	"about.privacy_tracking": "འབྲས་བུའི་མཐུད་ཐག་རྣམས་བསྟན་གོང་རྗེས་འདེད་ཀྱི་ཚད་གཞི་ལས་གཙང་སྦྲ་བྱེད་ཀྱི་ཡོད།",
	"about.by_category":      "སྡེ་ཚན་ལྟར་གྱི་འཚོལ་ཆས།",
	"about.col_category":     "སྡེ་ཚན།",
	"about.credits":          "བཀའ་དྲིན་ཞུ་བ།",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) ལས་བློ་རྒྱས་པའི་ Go ཡིག་ཆས་རང་དབང་ཅན་ཞིག འཚོལ་ཆས་ཀྱི་རྒྱུ་ཞུ་དང་དབྱེ་ཞིབ་ཀྱི་ཤེས་བྱ་དེ་ནས་བརྒྱུད་པ་ཡིན། Go ཡིག་ཆས་ནི་ཐོག་མར་བཟོས་པ་ཡིན། མ་ལག་འདི་ཆོག་མཆན་དེ་གཅིག་གི་འོག་ཏུ་སྤེལ་བ་ཡིན།",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "སྒྲིག་བཀོད།",
	"footer.about":       "སྐོར།",
	"footer.config":      "གནས་སྟངས།",
	"footer.stats":       "སྡོམ་རྩིས།",
	"footer.search":      "འཚོལ་བཤེར།",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// catalanCatalogue is the Catalan UI text.
var catalanCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cerca",
	"common.home":        "Inici",
	"common.preferences": "Preferències",
	"common.categories":  "Categories",
	"common.engines":     "Motors",

	// Home page.
	"index.placeholder":  "Cerca al web sense que et rastregin",
	"index.tagline":      "Cerca al web.",
	"index.tagline_note": "Sense perfil, sense rastreig i sense anuncis.",
	"index.stats":        "%d motors · %d categories · sortida en JSON, CSV i RSS",

	// Results.
	"results.count":             "%d resultats",
	"results.count_one":         "%d resultat",
	"results.showing":           "mostrant %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motors no disponibles",
	"results.unavailable_one":   "%d motor no disponible",
	"results.unavailable_title": "Aquests motors no han respost",
	"results.answer":            "Resposta",
	"results.none":              "Cap resultat.",
	"results.none_hint":         "Prova una altra formulació, una altra categoria o menys filtres.",
	"results.did_you_mean":      "Volíeu dir %s?",
	"results.pagination":        "Paginació",
	"results.previous":          "Anterior",
	"results.next":              "Següent",
	"results.page":              "Pàgina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Interval de temps",
	"sidebar.safe_search": "Cerca segura",
	"sidebar.language":    "Llengua",
	"sidebar.engines":     "Motors (%d)",
	"sidebar.timings":     "Temps de resposta",

	// Time range filter.
	"time_range.any":   "Qualsevol moment",
	"time_range.day":   "Darrer dia",
	"time_range.week":  "Darrera setmana",
	"time_range.month": "Darrer mes",
	"time_range.year":  "Darrer any",

	// Safe search filter.
	"safe_search.off":      "Desactivada",
	"safe_search.moderate": "Moderada",
	"safe_search.strict":   "Estricta",

	// Language picker.
	"language.default":          "Predeterminada",
	"language.any":              "Qualsevol llengua",
	"language.instance_default": "Predeterminada de la instància",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Segueix el sistema",
	"theme.light":       "Clar",
	"theme.dark":        "Fosc",

	// Preferences form.
	"preferences.intro":            "S'emmagatzema només en aquest dispositiu, en una galeta signada. No s'envia res a cap servidor que controlem i no hi ha cap compte.",
	"preferences.saved":            "Preferències desades.",
	"preferences.save":             "Desa les preferències",
	"preferences.reset":            "Restaura els valors predeterminats",
	"preferences.back":             "Torna a la cerca",
	"preferences.default_category": "Categoria predeterminada",
	"preferences.form_method":      "Mètode del formulari de cerca",
	"preferences.method_get":       "GET — URL compartibles",
	"preferences.method_post":      "POST — manté les consultes fora de les URL i dels registres",
	"preferences.cookie_note":      "Galetes en aquesta instància: %s — l'única que posem. Està signada amb HMAC, així que modificar-la la invalida en lloc de canviar la configuració.",

	// About page.
	"about.title":            "Quant a",
	"about.intro":            "Un metacercador: una consulta, molts motors, una resposta fusionada i reordenada. Sense compte, sense perfil, sense publicitat.",
	"about.version":          "Versió",
	"about.build":            "Compilació",
	"about.uptime":           "Temps en marxa",
	"about.licence":          "Llicència",
	"about.formats":          "Formats de sortida",
	"about.engines_summary":  "%d integrats, %d activats",
	"about.privacy_heading":  "Què fa amb la vostra consulta",
	"about.privacy_routing":  "S'envia als motors que serveixen la categoria sol·licitada — i a res més.",
	"about.privacy_memory":   "No s'escriu res al disc; els comptadors per motor viuen a la memòria i es reinicien en reiniciar.",
	"about.privacy_cookie":   "No es posa cap galeta tret que deseu preferències, i aquesta galeta va signada.",
	"about.privacy_tracking": "Els enllaços dels resultats es netegen de paràmetres de seguiment abans de mostrar-los.",
	"about.by_category":      "Motors per categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Crèdits",
	"about.credits_text":     "Una implementació independent en Go inspirada en SearXNG (AGPL-3.0-or-later). El coneixement sobre les peticions i l'anàlisi dels motors s'ha portat d'allà; la implementació en Go és original. Aquesta instància es distribueix sota la mateixa llicència.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "preferències",
	"footer.about":       "quant a",
	"footer.config":      "configuració",
	"footer.stats":       "estadístiques",
	"footer.search":      "cerca",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// welshCatalogue is the Welsh UI text.
var welshCatalogue = catalogue{
	// Shared words.
	"common.search":      "Chwilio",
	"common.home":        "Hafan",
	"common.preferences": "Dewisiadau",
	"common.categories":  "Categorïau",
	"common.engines":     "Peiriannau",

	// Home page.
	"index.placeholder":  "Chwiliwch y we heb gael eich tracio",
	"index.tagline":      "Chwiliwch y we.",
	"index.tagline_note": "Dim proffil, dim tracio, dim hysbysebion.",
	"index.stats":        "%d peiriant · %d categori · allbwn yn JSON, CSV a RSS",

	// Results.
	"results.count":             "%d o ganlyniadau",
	"results.count_one":         "%d canlyniad",
	"results.showing":           "yn dangos %d o %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d o beiriannau ddim ar gael",
	"results.unavailable_one":   "%d peiriant ddim ar gael",
	"results.unavailable_title": "Nid yw'r peiriannau hyn wedi ateb",
	"results.answer":            "Ateb",
	"results.none":              "Dim canlyniadau.",
	"results.none_hint":         "Rhowch gynnig ar eiriau gwahanol, categori arall neu lai o hidlyddion.",
	"results.did_you_mean":      "A oeddech chi'n golygu %s?",
	"results.pagination":        "Tudalennu",
	"results.previous":          "Blaenorol",
	"results.next":              "Nesaf",
	"results.page":              "Tudalen %d",

	// Sidebar headings.
	"sidebar.time_range":  "Ystod amser",
	"sidebar.safe_search": "Chwilio diogel",
	"sidebar.language":    "Iaith",
	"sidebar.engines":     "Peiriannau (%d)",
	"sidebar.timings":     "Amseroedd",

	// Time range filter.
	"time_range.any":   "Unrhyw amser",
	"time_range.day":   "Y diwrnod diwethaf",
	"time_range.week":  "Yr wythnos ddiwethaf",
	"time_range.month": "Y mis diwethaf",
	"time_range.year":  "Y flwyddyn ddiwethaf",

	// Safe search filter.
	"safe_search.off":      "I ffwrdd",
	"safe_search.moderate": "Cymedrol",
	"safe_search.strict":   "Llym",

	// Language picker.
	"language.default":          "Rhagosodedig",
	"language.any":              "Unrhyw iaith",
	"language.instance_default": "Rhagosodiad yr enghraifft",

	// Theme.
	"preferences.theme": "Thema",
	"theme.auto":        "Dilyn y system",
	"theme.light":       "Golau",
	"theme.dark":        "Tywyll",

	// Preferences form.
	"preferences.intro":            "Caiff ei storio ar y ddyfais hon yn unig, mewn cwci wedi'i lofnodi. Nid oes dim yn cael ei anfon i weinydd sy'n eiddo i ni, ac nid oes cyfrif.",
	"preferences.saved":            "Dewisiadau wedi'u cadw.",
	"preferences.save":             "Cadw dewisiadau",
	"preferences.reset":            "Ailosod i'r rhagosodiadau",
	"preferences.back":             "Yn ôl i chwilio",
	"preferences.default_category": "Categori rhagosodedig",
	"preferences.form_method":      "Dull y ffurflen chwilio",
	"preferences.method_get":       "GET — URL y gellir eu rhannu",
	"preferences.method_post":      "POST — yn cadw ymholiadau allan o URLau a logiau",
	"preferences.cookie_note":      "Cwcis ar yr enghraifft hon: %s — yr unig un a osodwn. Mae wedi'i lofnodi â HMAC, felly bydd ei olygu'n ei annilysu yn lle newid eich gosodiadau.",

	// About page.
	"about.title":            "Ynghylch",
	"about.intro":            "Metachwiliwr: un ymholiad, llawer o beiriannau, un ateb wedi'i gyfuno a'i ailraddio. Dim cyfrif, dim proffil, dim hysbysebu.",
	"about.version":          "Fersiwn",
	"about.build":            "Adeilad",
	"about.uptime":           "Amser gweithredu",
	"about.licence":          "Trwydded",
	"about.formats":          "Fformatau allbwn",
	"about.engines_summary":  "%d wedi'u cynnwys, %d wedi'u galluogi",
	"about.privacy_heading":  "Beth mae'n ei wneud â'ch ymholiad",
	"about.privacy_routing":  "Mae'n cael ei anfon at y peiriannau sy'n gwasanaethu'r categori a ofynnwyd amdano — a dim byd arall.",
	"about.privacy_memory":   "Nid oes dim yn cael ei ysgrifennu i'r disg; mae'r cyfrifwyr fesul peiriant yn byw yn y cof ac yn ailosod pan fydd y gwasanaeth yn ailgychwyn.",
	"about.privacy_cookie":   "Ni osodir cwci oni bai eich bod yn cadw dewisiadau, ac mae'r cwci hwnnw wedi'i lofnodi.",
	"about.privacy_tracking": "Mae dolenni'r canlyniadau'n cael eu glanhau o baramedrau tracio cyn eu dangos.",
	"about.by_category":      "Peiriannau fesul categori",
	"about.col_category":     "Categori",
	"about.credits":          "Diolchiadau",
	"about.credits_text":     "Gweithrediad Go annibynnol a ysbrydolwyd gan SearXNG (AGPL-3.0-or-later). Mae'r wybodaeth am geisiadau a pharsio'r peiriannau wedi'i phorthi oddi yno; mae'r gweithrediad Go yn wreiddiol. Mae'r enghraifft hon yn cael ei dosbarthu o dan yr un drwydded.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "dewisiadau",
	"footer.about":       "ynghylch",
	"footer.config":      "ffurfweddiad",
	"footer.stats":       "ystadegau",
	"footer.search":      "chwilio",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// danishCatalogue is the Danish UI text.
var danishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Søg",
	"common.home":        "Forside",
	"common.preferences": "Indstillinger",
	"common.categories":  "Kategorier",
	"common.engines":     "Søgemaskiner",

	// Home page.
	"index.placeholder":  "Søg på nettet uden at blive sporet",
	"index.tagline":      "Søg på nettet.",
	"index.tagline_note": "Ingen profil, ingen sporing, ingen annoncer.",
	"index.stats":        "%d søgemaskiner · %d kategorier · output som JSON, CSV og RSS",

	// Results.
	"results.count":             "%d resultater",
	"results.count_one":         "%d resultat",
	"results.showing":           "viser %d af %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d søgemaskiner utilgængelige",
	"results.unavailable_one":   "%d søgemaskine utilgængelig",
	"results.unavailable_title": "Disse søgemaskiner svarede ikke",
	"results.answer":            "Svar",
	"results.none":              "Ingen resultater.",
	"results.none_hint":         "Prøv en anden formulering, en anden kategori eller færre filtre.",
	"results.did_you_mean":      "Mente du %s?",
	"results.pagination":        "Sidenavigation",
	"results.previous":          "Forrige",
	"results.next":              "Næste",
	"results.page":              "Side %d",

	// Sidebar headings.
	"sidebar.time_range":  "Tidsrum",
	"sidebar.safe_search": "Sikker søgning",
	"sidebar.language":    "Sprog",
	"sidebar.engines":     "Søgemaskiner (%d)",
	"sidebar.timings":     "Svartider",

	// Time range filter.
	"time_range.any":   "Al tid",
	"time_range.day":   "Seneste døgn",
	"time_range.week":  "Seneste uge",
	"time_range.month": "Seneste måned",
	"time_range.year":  "Seneste år",

	// Safe search filter.
	"safe_search.off":      "Fra",
	"safe_search.moderate": "Moderat",
	"safe_search.strict":   "Streng",

	// Language picker.
	"language.default":          "Standard",
	"language.any":              "Alle sprog",
	"language.instance_default": "Instansens standard",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Følg systemet",
	"theme.light":       "Lyst",
	"theme.dark":        "Mørkt",

	// Preferences form.
	"preferences.intro":            "Gemmes kun på denne enhed i en signeret cookie. Intet sendes til en server, vi kontrollerer, og der er ingen konto.",
	"preferences.saved":            "Indstillinger gemt.",
	"preferences.save":             "Gem indstillinger",
	"preferences.reset":            "Gendan standard",
	"preferences.back":             "Tilbage til søgningen",
	"preferences.default_category": "Standardkategori",
	"preferences.form_method":      "Metode for søgeformularen",
	"preferences.method_get":       "GET — delbare webadresser",
	"preferences.method_post":      "POST — holder forespørgsler ude af webadresser og logfiler",
	"preferences.cookie_note":      "Cookies på denne instans: %s — den eneste, vi sætter. Den er HMAC-signeret, så en ændring gør den ugyldig i stedet for at ændre dine indstillinger.",

	// About page.
	"about.title":            "Om",
	"about.intro":            "En metasoagemaskine: én forespørgsel, mange søgemaskiner, ét sammenflettet og omrangteret svar. Ingen konto, ingen profil, ingen reklamer.",
	"about.version":          "Version",
	"about.build":            "Byg",
	"about.uptime":           "Oppetid",
	"about.licence":          "Licens",
	"about.formats":          "Outputformater",
	"about.engines_summary":  "%d indbygget, %d aktiveret",
	"about.privacy_heading":  "Hvad der sker med din forespørgsel",
	"about.privacy_routing":  "Den sendes kun til de søgemaskiner, der betjener den ønskede kategori — og intet andet.",
	"about.privacy_memory":   "Intet skrives til disken; tællere pr. søgemaskine ligger i hukommelsen og nulstilles ved genstart.",
	"about.privacy_cookie":   "Der sættes ingen cookie, medmindre du gemmer indstillinger, og den cookie er signeret.",
	"about.privacy_tracking": "Link i resultaterne renses for sporingsparametre, før de vises.",
	"about.by_category":      "Søgemaskiner efter kategori",
	"about.col_category":     "Kategori",
	"about.credits":          "Tak til",
	"about.credits_text":     "En uafhængig Go-implementering inspireret af SearXNG (AGPL-3.0-or-later). Viden om søgemaskinernes kald og parsning er porteret derfra; Go-implementeringen er egen. Denne instans distribueres under samme licens.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "indstillinger",
	"footer.about":       "om",
	"footer.config":      "konfiguration",
	"footer.stats":       "statistik",
	"footer.search":      "søg",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// divehiCatalogue is the Divehi UI text, in Thaana.
var divehiCatalogue = catalogue{
	// Shared words.
	"common.search":      "ހޯދާ",
	"common.home":        "މައި ޞަފްޙާ",
	"common.preferences": "ތަރުޖީހުތައް",
	"common.categories":  "ބާވަތްތައް",
	"common.engines":     "އިންޖީނުތައް",

	// Home page.
	"index.placeholder":  "ޓްރެކް ނުކުރާ ޙާލަތުގައި ވެބްގައި ހޯދާ",
	"index.tagline":      "ވެބްގައި ހޯދާ.",
	"index.tagline_note": "ޕްރޮފައިލެއް ނެތް، ޓްރެކިންގެއް ނެތް، އިޢުލާނެއް ނެތް.",
	"index.stats":        "އިންޖީނު %d · ބާވަތް %d · JSON, CSV އަދި RSS އައުޓްޕުޓް",

	// Results.
	"results.count":             "ނަތީޖާ %d",
	"results.count_one":         "ނަތީޖާ %d",
	"results.showing":           "%d / %d ދައްކަނީ",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "އިންޖީނު %d ލިބެން ނެތް",
	"results.unavailable_one":   "އިންޖީނު %d ލިބެން ނެތް",
	"results.unavailable_title": "މި އިންޖީނުތަކުން ޖަވާބެއް ނުދެން",
	"results.answer":            "ޖަވާބު",
	"results.none":              "ނަތީޖާއެއް ނެތް.",
	"results.none_hint":         "އެހެން ބަހުރުވަޔަކުން، އެހެން ބާވަތަކުން ނުވަތަ ފިލްޓަރ މަދުކޮށް ބައްލަވާ.",
	"results.did_you_mean":      "%s އޭ ބޭނުންވީތޯ؟",
	"results.pagination":        "ޞަފްޙާ ބައިކުރުން",
	"results.previous":          "ކުރީ ޞަފްޙާ",
	"results.next":              "ދެންއޮތް ޞަފްޙާ",
	"results.page":              "ޞަފްޙާ %d",

	// Sidebar headings.
	"sidebar.time_range":  "ވަގުތުގެ ދާއިރާ",
	"sidebar.safe_search": "ރައްކާތެރި ހޯދުން",
	"sidebar.language":    "ބަސް",
	"sidebar.engines":     "އިންޖީނުތައް (%d)",
	"sidebar.timings":     "ވަގުތުތައް",

	// Time range filter.
	"time_range.any":   "ކޮންމެ ވަގުތެއް",
	"time_range.day":   "ފާއިތުވި ދުވަސް",
	"time_range.week":  "ފާއިތުވި ހަފްތާ",
	"time_range.month": "ފާއިތުވި މަސް",
	"time_range.year":  "ފާއިތުވި އަހަރު",

	// Safe search filter.
	"safe_search.off":      "ބަންޑް",
	"safe_search.moderate": "މެދުމިންވަރު",
	"safe_search.strict":   "ހަރުކަށި",

	// Language picker.
	"language.default":          "ޑީފޯލްޓް",
	"language.any":              "ކޮންމެ ބަހެއް",
	"language.instance_default": "އިންސްޓަންސް ޑީފޯލްޓް",

	// Theme.
	"preferences.theme": "ތީމް",
	"theme.auto":        "ސިސްޓަމާ އެއްގޮތް",
	"theme.light":       "ލައިޓް",
	"theme.dark":        "ޑާކް",

	// Preferences form.
	"preferences.intro":            "މި ޑިވައިސްގެ ސިގްން ކުރެވިފައިވާ ކުކީއެއްގައި އެކަނި ރައްކާކުރެވެއެވެ. އަހަރެމެން ކޮންޓްރޯލްކުރާ ސަރވަރަކަށް އެއްވެސް އެއްޗެއް ނުފޮނުވެއެވެ، އަދި އެކައުންޓެއް ނެތެވެ.",
	"preferences.saved":            "ތަރުޖީހުތައް ރައްކާކުރެވިއްޖެ.",
	"preferences.save":             "ތަރުޖީހުތައް ރައްކާކުރޭ",
	"preferences.reset":            "ޑީފޯލްޓަށް އެނބުރޭ",
	"preferences.back":             "ހޯދުމަށް އެނބުރޭ",
	"preferences.default_category": "ޑީފޯލްޓް ބާވަތް",
	"preferences.form_method":      "ހޯދާ ފޯމުގެ ގޮތް",
	"preferences.method_get":       "GET — ހިއްސާކުރެވޭ URL",
	"preferences.method_post":      "POST — ސުވާލުތައް URL އަދި ލޮގުން ބޭރުގައި ބަހައްޓައެވެ",
	"preferences.cookie_note":      "މި އިންސްޓަންސްގެ ކުކީތައް: %s — އަހަރެމެން ބަހައްޓާ އެންމެ ފަހަރަކީ އެއީ. އެއީ HMAC އިން ސިގްންކުރެވިފައިވާތީ، އެޑިޓްކުރުމުން ސެޓިންގްސް ބަދަލުވުމުގެ ބަދަލުގައި އެއީ ބާޠިލްވެއެވެ.",

	// About page.
	"about.title":            "މިއާ ބެހޭ",
	"about.intro":            "މެޓާސާޗް އިންޖީނެއް: އެއް ސުވާލު، ގިނަ އިންޖީނުތަކެއް، އެއް އެކުވެރިކޮށް އަލުން ތަރުތީބުކުރެވިފައިވާ ޖަވާބެއް. އެކައުންޓެއް ނެތް، ޕްރޮފައިލެއް ނެތް، އިޢުލާނެއް ނެތް.",
	"about.version":          "ވަރޝަން",
	"about.build":            "ބިލްޑް",
	"about.uptime":           "މަސައްކަތްކުރި ވަގުތު",
	"about.licence":          "ލައިސަންސް",
	"about.formats":          "އައުޓްޕުޓް ފޯމެޓްތައް",
	"about.engines_summary":  "%d ބިނާކުރެވިފައި، %d ހުޅުވިފައި",
	"about.privacy_heading":  "ތިޔަބޭފުޅާގެ ސުވާލަށް ކުރަނީ ކީއްތޯ",
	"about.privacy_routing":  "އެދެންވާ ބާވަތް ދޭ އިންޖީނުތަކަށް އެކަނި ފޮނުވައެވެ — އެހެން އެއްވެސް ތަނަކަށް ނޫނެވެ.",
	"about.privacy_memory":   "ޑިސްކަށް އެއްވެސް އެއްޗެއް ނުލިޔެވެ؛ ކޮންމެ އިންޖީނެއްގެ ކައުންޓަރު މެމަރީގައި ހުރެއެވެ، އަދި އަލުން ފެށުމުން ރީސެޓްވެއެވެ.",
	"about.privacy_cookie":   "ތަރުޖީހުތައް ރައްކާނުކުރާ ނަމަ ކުކީއެއް ނުބެހެއެވެ، އަދި އެ ކުކީ ސިގްންކުރެވިފައިވެއެވެ.",
	"about.privacy_tracking": "ނަތީޖާގެ ލިންކުތަކުން ދައްކަން ކުރިން ޓްރެކިންގ ޕެރަމީޓަރުތައް ސާފުކުރެވެއެވެ.",
	"about.by_category":      "ބާވަތުން އިންޖީނުތައް",
	"about.col_category":     "ބާވަތް",
	"about.credits":          "ޝުކުރުތައް",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) އިން އުނގަންނައިގެން މިނިވަންކޮށް ބިނާކުރެވިފައިވާ Go އިމްޕްލިމެންޓޭޝަނެކެވެ. އިންޖީނުތަކުގެ ރިކުއެސްޓް އަދި ޕާރސްކުރުމުގެ ޢިލްމު އެތަނުން ނަގާފައިވެއެވެ؛ Go އިމްޕްލިމެންޓޭޝަނަކީ އަމިއްލަ އެއްޗެކެވެ. މި އިންސްޓަންސް ބަހައްޓާފައިވަނީ އެއް ލައިސަންސެއްގެ ދަށުންނެވެ.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "ތަރުޖީހުތައް",
	"footer.about":       "މިއާ ބެހޭ",
	"footer.config":      "ކޮންފިގް",
	"footer.stats":       "ސްޓެޓިސްޓިކްސް",
	"footer.search":      "ހޯދާ",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// esperantoCatalogue is the Esperanto UI text.
var esperantoCatalogue = catalogue{
	// Shared words.
	"common.search":      "Serĉi",
	"common.home":        "Hejmo",
	"common.preferences": "Preferoj",
	"common.categories":  "Kategorioj",
	"common.engines":     "Motoroj",

	// Home page.
	"index.placeholder":  "Serĉu la reton sen esti spurata",
	"index.tagline":      "Serĉu la reton.",
	"index.tagline_note": "Neniu profilo, neniu spurado, neniuj reklamoj.",
	"index.stats":        "%d motoroj · %d kategorioj · eligo en JSON, CSV kaj RSS",

	// Results.
	"results.count":             "%d rezultoj",
	"results.count_one":         "%d rezulto",
	"results.showing":           "montrataj %d el %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motoroj neatingeblaj",
	"results.unavailable_one":   "%d motoro neatingebla",
	"results.unavailable_title": "Ĉi tiuj motoroj ne respondis",
	"results.answer":            "Respondo",
	"results.none":              "Neniuj rezultoj.",
	"results.none_hint":         "Provu alian vortigon, alian kategorion aŭ malpli da filtriloj.",
	"results.did_you_mean":      "Ĉu vi celis %s?",
	"results.pagination":        "Paĝado",
	"results.previous":          "Antaŭa",
	"results.next":              "Sekva",
	"results.page":              "Paĝo %d",

	// Sidebar headings.
	"sidebar.time_range":  "Tempa intervalo",
	"sidebar.safe_search": "Sekura serĉado",
	"sidebar.language":    "Lingvo",
	"sidebar.engines":     "Motoroj (%d)",
	"sidebar.timings":     "Respondaj tempoj",

	// Time range filter.
	"time_range.any":   "Ajna tempo",
	"time_range.day":   "Pasinta tago",
	"time_range.week":  "Pasinta semajno",
	"time_range.month": "Pasinta monato",
	"time_range.year":  "Pasinta jaro",

	// Safe search filter.
	"safe_search.off":      "Malŝaltita",
	"safe_search.moderate": "Modera",
	"safe_search.strict":   "Strikta",

	// Language picker.
	"language.default":          "Defaŭlta",
	"language.any":              "Ajna lingvo",
	"language.instance_default": "Defaŭlto de la instanco",

	// Theme.
	"preferences.theme": "Etoso",
	"theme.auto":        "Sekvi la sistemon",
	"theme.light":       "Hela",
	"theme.dark":        "Malhela",

	// Preferences form.
	"preferences.intro":            "Konservata nur en ĉi tiu aparato, en subskribita kuketo. Nenio estas sendata al servilo, kiun ni regas, kaj ne ekzistas konto.",
	"preferences.saved":            "Preferoj konservitaj.",
	"preferences.save":             "Konservi preferojn",
	"preferences.reset":            "Restarigi al defaŭltoj",
	"preferences.back":             "Reen al serĉo",
	"preferences.default_category": "Defaŭlta kategorio",
	"preferences.form_method":      "Metodo de la serĉa formularo",
	"preferences.method_get":       "GET — kunhavigeblaj URL-oj",
	"preferences.method_post":      "POST — tenas serĉojn ekster URL-oj kaj protokoloj",
	"preferences.cookie_note":      "Kuketoj en ĉi tiu instanco: %s — la sola, kiun ni starigas. Ĝi estas subskribita per HMAC, do redakto ĝin malvalidigas anstataŭ ŝanĝi viajn agordojn.",

	// About page.
	"about.title":            "Pri",
	"about.intro":            "Metaserĉilo: unu serĉo, multaj motoroj, unu kunfandita kaj reordigita respondo. Neniu konto, neniu profilo, neniu reklamado.",
	"about.version":          "Versio",
	"about.build":            "Konstruo",
	"about.uptime":           "Funkciada tempo",
	"about.licence":          "Permesilo",
	"about.formats":          "Eligaj formatoj",
	"about.engines_summary":  "%d enkonstruitaj, %d aktivaj",
	"about.privacy_heading":  "Kion ĝi faras kun via serĉo",
	"about.privacy_routing":  "Ĝi estas sendata nur al la motoroj, kiuj servas la petitan kategorion — al nenio alia.",
	"about.privacy_memory":   "Nenio estas skribata al disko; la nombriloj po motoro restas en memoro kaj nuliĝas ĉe restarto.",
	"about.privacy_cookie":   "Neniu kuketo estas starigata, se vi ne konservas preferojn, kaj tiu kuketo estas subskribita.",
	"about.privacy_tracking": "La ligiloj de rezultoj estas purigataj de spurparametroj antaŭ ol montriĝi.",
	"about.by_category":      "Motoroj laŭ kategorio",
	"about.col_category":     "Kategorio",
	"about.credits":          "Dankoj",
	"about.credits_text":     "Sendependa Go-realigo inspirita de SearXNG (AGPL-3.0-or-later). Scio pri la petoj kaj analizado de la motoroj estas portita de tie; la Go-realigo estas propra. Ĉi tiu instanco estas distribuata sub la sama permesilo.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "preferoj",
	"footer.about":       "pri",
	"footer.config":      "agordoj",
	"footer.stats":       "statistiko",
	"footer.search":      "serĉi",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// estonianCatalogue is the Estonian UI text.
var estonianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Otsi",
	"common.home":        "Avaleht",
	"common.preferences": "Eelistused",
	"common.categories":  "Kategooriad",
	"common.engines":     "Otsingumootorid",

	// Home page.
	"index.placeholder":  "Otsi veebist jälitamata",
	"index.tagline":      "Otsi veebist.",
	"index.tagline_note": "Pole profiili, pole jälitamist, pole reklaame.",
	"index.stats":        "%d otsingumootorit · %d kategooriat · väljundina JSON, CSV ja RSS",

	// Results.
	"results.count":             "%d tulemust",
	"results.count_one":         "%d tulemus",
	"results.showing":           "kuvatakse %d / %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d otsingumootorit pole saadaval",
	"results.unavailable_one":   "%d otsingumootor pole saadaval",
	"results.unavailable_title": "Need otsingumootorid ei vastanud",
	"results.answer":            "Vastus",
	"results.none":              "Tulemusi pole.",
	"results.none_hint":         "Proovi teist sõnastust, teist kategooriat või vähem filtreid.",
	"results.did_you_mean":      "Kas sa mõtlesid %s?",
	"results.pagination":        "Lehekülgede navigeerimine",
	"results.previous":          "Eelmine",
	"results.next":              "Järgmine",
	"results.page":              "Leht %d",

	// Sidebar headings.
	"sidebar.time_range":  "Ajavahemik",
	"sidebar.safe_search": "Turvaline otsing",
	"sidebar.language":    "Keel",
	"sidebar.engines":     "Otsingumootorid (%d)",
	"sidebar.timings":     "Vastusajad",

	// Time range filter.
	"time_range.any":   "Mis ajast tahes",
	"time_range.day":   "Viimane päev",
	"time_range.week":  "Viimane nädal",
	"time_range.month": "Viimane kuu",
	"time_range.year":  "Viimane aasta",

	// Safe search filter.
	"safe_search.off":      "Väljas",
	"safe_search.moderate": "Mõõdukas",
	"safe_search.strict":   "Range",

	// Language picker.
	"language.default":          "Vaikeväärtus",
	"language.any":              "Mis tahes keel",
	"language.instance_default": "Instantsi vaikeväärtus",

	// Theme.
	"preferences.theme": "Teema",
	"theme.auto":        "Järgi süsteemi",
	"theme.light":       "Hele",
	"theme.dark":        "Tume",

	// Preferences form.
	"preferences.intro":            "Salvestatakse ainult sellesse seadmesse allkirjastatud küpsisesse. Meie hallatavale serverile ei saadeta midagi ja kontot ei ole.",
	"preferences.saved":            "Eelistused on salvestatud.",
	"preferences.save":             "Salvesta eelistused",
	"preferences.reset":            "Lähtesta vaikeväärtustele",
	"preferences.back":             "Tagasi otsingusse",
	"preferences.default_category": "Vaikekategooria",
	"preferences.form_method":      "Otsinguvormi meetod",
	"preferences.method_get":       "GET — jagatavad aadressid",
	"preferences.method_post":      "POST — hoiab päringud aadressidest ja logidest eemal",
	"preferences.cookie_note":      "Selle instantsi küpsised: %s — ainus, mille me määrame. See on HMAC-iga allkirjastatud, seega selle muutmine muudab selle kehtetuks, mitte ei muuda sinu seadeid.",

	// About page.
	"about.title":            "Teave",
	"about.intro":            "Metaotsingumootor: üks päring, palju mootoreid, üks ühendatud ja ümber järjestatud vastus. Kontot pole, profiili pole, reklaame pole.",
	"about.version":          "Versioon",
	"about.build":            "Ehitus",
	"about.uptime":           "Tööaeg",
	"about.licence":          "Litsents",
	"about.formats":          "Väljundvormingud",
	"about.engines_summary":  "%d sisse ehitatud, %d lubatud",
	"about.privacy_heading":  "Mida see sinu päringuga teeb",
	"about.privacy_routing":  "See saadetakse ainult neile mootoritele, mis teenindavad soovitud kategooriat — mitte kuhugi mujale.",
	"about.privacy_memory":   "Kettale ei kirjutata midagi; iga mootori loendurid on mälus ja lähtestatakse taaskäivitamisel.",
	"about.privacy_cookie":   "Küpsist ei määrata, kui sa eelistusi ei salvesta, ja see küpsis on allkirjastatud.",
	"about.privacy_tracking": "Tulemuste lingid puhastatakse jälgimisparameetritest enne kuvamist.",
	"about.by_category":      "Otsingumootorid kategooriate kaupa",
	"about.col_category":     "Kategooria",
	"about.credits":          "Tänusõnad",
	"about.credits_text":     "Sõltumatu Go-teostus, inspireeritud SearXNG-st (AGPL-3.0-or-later). Teadmised mootorite päringutest ja parsimisest on sealt üle võetud; Go-teostus on originaalne. See instants on levitatav sama litsentsi all.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "eelistused",
	"footer.about":       "teave",
	"footer.config":      "konfiguratsioon",
	"footer.stats":       "statistika",
	"footer.search":      "otsi",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}
