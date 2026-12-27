package i18n

// This file carries the eleven catalogues of the fourth set: sl, sr, szl, ta,
// te, th, tt, uk, vi, pt-BR and zh-Hant. It is data only, in the shape
// catalog.go describes, and it is deliberately not registered in localeNames or
// in catalogues: that registration lives in the file that owns those two lists.
//
// Translation policy is catalog.go's. Only user-visible UI text is translated;
// product names and output-format labels (JSON, CSV, RSS, OpenSearch, GET, POST,
// HMAC) stay as they are, the fmt verbs keep their number and order, and a
// wording that would have to be guessed was kept close to the English rather
// than invented.
//
// Three of these locales have no plural distinction to make: th, tt and vi use
// one form for every count, so results.count and results.count_one carry the
// same wording and the general form has to read correctly for 1 and for 12 —
// the same compromise the Chinese, Turkish and Japanese catalogues make.

// slovenianCatalogue is the Slovenian UI text.
//
// Slovenian has one/two/few/other; this catalogue keeps one/other, with the
// dual and the 3–4 form written as the general plural, which is what reads
// correctly for the result list's most common counts.
var slovenianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Išči",
	"common.home":        "Domov",
	"common.preferences": "Nastavitve",
	"common.categories":  "Kategorije",
	"common.engines":     "Iskalniki",

	// Home page.
	"index.placeholder":  "Iskanje po spletu brez sledenja",
	"index.tagline":      "Iskanje po spletu.",
	"index.tagline_note": "Brez profila, brez sledenja, brez oglasov.",
	"index.stats":        "%d iskalnikov · %d kategorij · izpis v JSON, CSV in RSS",

	// Results.
	"results.count":             "%d zadetkov",
	"results.count_one":         "%d zadetek",
	"results.showing":           "prikazanih %d od %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d iskalnikov ni dosegljivih",
	"results.unavailable_one":   "%d iskalnik ni dosegljiv",
	"results.unavailable_title": "Ti iskalniki niso odgovorili",
	"results.answer":            "Odgovor",
	"results.none":              "Ni zadetkov.",
	"results.none_hint":         "Poskusite z drugačnim izrazom, drugo kategorijo ali manj filtri.",
	"results.did_you_mean":      "Ste mislili %s?",
	"results.pagination":        "Strani",
	"results.previous":          "Prejšnja",
	"results.next":              "Naslednja",
	"results.page":              "Stran %d",

	// Sidebar headings.
	"sidebar.time_range":  "Časovno obdobje",
	"sidebar.safe_search": "Varno iskanje",
	"sidebar.language":    "Jezik",
	"sidebar.engines":     "Iskalniki (%d)",
	"sidebar.timings":     "Odzivni časi",

	// Time range filter.
	"time_range.any":   "Kadar koli",
	"time_range.day":   "Zadnji dan",
	"time_range.week":  "Zadnji teden",
	"time_range.month": "Zadnji mesec",
	"time_range.year":  "Zadnje leto",

	// Safe search filter.
	"safe_search.off":      "Izklopljeno",
	"safe_search.moderate": "Zmerno",
	"safe_search.strict":   "Strogo",

	// Language picker.
	"language.default":          "Privzeto",
	"language.any":              "Kateri koli jezik",
	"language.instance_default": "Privzeto za primerek",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Kot sistem",
	"theme.light":       "Svetla",
	"theme.dark":        "Temna",

	// Preferences form.
	"preferences.intro":            "Shranjeno samo v podpisanem piškotku na tej napravi. Nič se ne pošilja na strežnik, ki bi ga mi nadzorovali, in računa ni.",
	"preferences.saved":            "Nastavitve so shranjene.",
	"preferences.save":             "Shrani nastavitve",
	"preferences.reset":            "Ponastavi na privzeto",
	"preferences.back":             "Nazaj na iskanje",
	"preferences.default_category": "Privzeta kategorija",
	"preferences.form_method":      "Metoda iskalnega obrazca",
	"preferences.method_get":       "GET — povezave za deljenje",
	"preferences.method_post":      "POST — poizvedbe ne ostanejo v naslovih in dnevnikih",
	"preferences.cookie_note":      "Piškotki na tem primerku: %s — edini, ki ga nastavimo. Podpisan je s HMAC, zato ga urejanje razveljavi, namesto da bi spremenilo vaše nastavitve.",

	// About page.
	"about.title":            "O projektu",
	"about.intro":            "Metaiskalnik: ena poizvedba, veliko iskalnikov, en združen in na novo razvrščen odgovor. Brez računa, brez profila, brez oglaševanja.",
	"about.version":          "Različica",
	"about.build":            "Gradnja",
	"about.uptime":           "Čas delovanja",
	"about.licence":          "Licenca",
	"about.formats":          "Oblike izpisa",
	"about.engines_summary":  "%d vgrajenih, %d omogočenih",
	"about.privacy_heading":  "Kaj stori z vašo poizvedbo",
	"about.privacy_routing":  "Pošlje se samo iskalnikom, ki oskrbujejo zahtevano kategorijo — in nikamor drugam.",
	"about.privacy_memory":   "Na disk se ne zapiše nič; števci po iskalnikih so v pomnilniku in se ob ponovnem zagonu ponastavijo.",
	"about.privacy_cookie":   "Piškotek se ne nastavi, razen če shranite nastavitve, in ta piškotek je podpisan.",
	"about.privacy_tracking": "Povezave v zadetkih se pred prikazom očistijo sledilnih parametrov.",
	"about.by_category":      "Iskalniki po kategorijah",
	"about.col_category":     "Kategorija",
	"about.credits":          "Zasluge",
	"about.credits_text":     "Neodvisna implementacija v jeziku Go, navdihnjena s SearXNG (AGPL-3.0-or-later). Znanje o zahtevah in razčlenjevanju iskalnikov je bilo preneseno od tam; implementacija v jeziku Go je izvirna. Ta primerek se razširja pod isto licenco.",

	// Footer links.
	"footer.preferences": "nastavitve",
	"footer.about":       "o projektu",
	"footer.config":      "konfiguracija",
	"footer.stats":       "statistika",
	"footer.search":      "iskanje",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// serbianCatalogue is the Serbian UI text, in Cyrillic script.
//
// Serbian has one/few/other; one/other is kept here, with the 2–4 form written
// as the general plural, so every count reads acceptably even when the caller
// only offers two forms.
var serbianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Претражи",
	"common.home":        "Почетна",
	"common.preferences": "Подешавања",
	"common.categories":  "Категорије",
	"common.engines":     "Претраживачи",

	// Home page.
	"index.placeholder":  "Претражујте веб без праћења",
	"index.tagline":      "Претражите веб.",
	"index.tagline_note": "Без профила, без праћења, без реклама.",
	"index.stats":        "%d претраживача · %d категорија · излаз у JSON, CSV и RSS",

	// Results.
	"results.count":             "%d резултата",
	"results.count_one":         "%d резултат",
	"results.showing":           "приказано %d од %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d претраживача није доступно",
	"results.unavailable_one":   "%d претраживач није доступан",
	"results.unavailable_title": "Ови претраживачи нису одговорили",
	"results.answer":            "Одговор",
	"results.none":              "Нема резултата.",
	"results.none_hint":         "Пробајте другачију формулацију, другу категорију или мање филтера.",
	"results.did_you_mean":      "Да ли сте мислили %s?",
	"results.pagination":        "Страничење",
	"results.previous":          "Претходна",
	"results.next":              "Следећа",
	"results.page":              "Страница %d",

	// Sidebar headings.
	"sidebar.time_range":  "Временски опсег",
	"sidebar.safe_search": "Безбедна претрага",
	"sidebar.language":    "Језик",
	"sidebar.engines":     "Претраживачи (%d)",
	"sidebar.timings":     "Времена одговора",

	// Time range filter.
	"time_range.any":   "Било када",
	"time_range.day":   "Последњи дан",
	"time_range.week":  "Последња недеља",
	"time_range.month": "Последњи месец",
	"time_range.year":  "Последња година",

	// Safe search filter.
	"safe_search.off":      "Искључено",
	"safe_search.moderate": "Умерено",
	"safe_search.strict":   "Строго",

	// Language picker.
	"language.default":          "Подразумевано",
	"language.any":              "Било који језик",
	"language.instance_default": "Подразумевано за инстанцу",

	// Theme.
	"preferences.theme": "Тема",
	"theme.auto":        "Као систем",
	"theme.light":       "Светла",
	"theme.dark":        "Тамна",

	// Preferences form.
	"preferences.intro":            "Чува се само на овом уређају, у потписаном колачићу. Ништа се не шаље на сервер који контролишемо и налог не постоји.",
	"preferences.saved":            "Подешавања су сачувана.",
	"preferences.save":             "Сачувај подешавања",
	"preferences.reset":            "Врати на подразумевано",
	"preferences.back":             "Назад на претрагу",
	"preferences.default_category": "Подразумевана категорија",
	"preferences.form_method":      "Метод обрасца за претрагу",
	"preferences.method_get":       "GET — адресе које се могу делити",
	"preferences.method_post":      "POST — упити не остају у адресама и дневницима",
	"preferences.cookie_note":      "Колачићи на овој инстанци: %s — једини који постављамо. Потписан је HMAC-ом, па га измена поништава уместо да промени ваша подешавања.",

	// About page.
	"about.title":            "О пројекту",
	"about.intro":            "Метапретраживач: један упит, много претраживача, један обједињен и поново рангиран одговор. Без налога, без профила, без реклама.",
	"about.version":          "Верзија",
	"about.build":            "Билд",
	"about.uptime":           "Време рада",
	"about.licence":          "Лиценца",
	"about.formats":          "Излазни формати",
	"about.engines_summary":  "%d уграђено, %d омогућено",
	"about.privacy_heading":  "Шта ради са вашим упитом",
	"about.privacy_routing":  "Шаље се само претраживачима који опслужују тражену категорију — и никуда више.",
	"about.privacy_memory":   "Ништа се не уписује на диск; бројачи по претраживачу држе се у меморији и ресетују при поновном покретању.",
	"about.privacy_cookie":   "Колачић се не поставља осим ако сачувате подешавања, а тај колачић је потписан.",
	"about.privacy_tracking": "Везе у резултатима се пре приказа чисте од параметара праћења.",
	"about.by_category":      "Претраживачи по категоријама",
	"about.col_category":     "Категорија",
	"about.credits":          "Заслуге",
	"about.credits_text":     "Независна имплементација у језику Go, инспирисана SearXNG-ом (AGPL-3.0-or-later). Знање о захтевима и парсирању претраживача пренето је оданде; имплементација у језику Go је оригинална. Ова инстанца се дистрибуира под истом лиценцом.",

	// Footer links.
	"footer.preferences": "подешавања",
	"footer.about":       "о пројекту",
	"footer.config":      "конфигурација",
	"footer.stats":       "статистика",
	"footer.search":      "претрага",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// silesianCatalogue is the Silesian UI text.
//
// Silesian is written in the Latin script; the spelling here follows the
// ślabikŏrz convention (ō for the raised o, -iyń- in verbal nouns) and keeps the
// words short, the way the Polish and Czech catalogues do. Silesian has the same
// one/few/many split as Polish; one/other is kept, with "many" as the general
// form, so a two-form caller still reads correctly.
var silesianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Szukej",
	"common.home":        "Głōwno strōna",
	"common.preferences": "Ustawiynia",
	"common.categories":  "Kategoryje",
	"common.engines":     "Szukarki",

	// Home page.
	"index.placeholder":  "Szukej w internecie bez śledzynio",
	"index.tagline":      "Szukej w internecie.",
	"index.tagline_note": "Bez profilu, bez śledzynio, bez reklam.",
	"index.stats":        "%d szukarek · %d kategoryj · wynik we JSON, CSV i RSS",

	// Results.
	"results.count":             "%d wynikōw",
	"results.count_one":         "%d wynik",
	"results.showing":           "pokazane %d z %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d szukarek niydostympnych",
	"results.unavailable_one":   "%d szukarka niydostympno",
	"results.unavailable_title": "Te szukarki niy odpowiedziały",
	"results.answer":            "Ôdpowiydź",
	"results.none":              "Brak wynikōw.",
	"results.none_hint":         "Sprōbuj inkszyj formulacyje, inkszyj kategoryje abo myńszyj liczby filtrōw.",
	"results.did_you_mean":      "Miołeś na myśli %s?",
	"results.pagination":        "Nawigacyjo po strōnach",
	"results.previous":          "Poprzednio",
	"results.next":              "Nastympno",
	"results.page":              "Strōna %d",

	// Sidebar headings.
	"sidebar.time_range":  "Zokres czasu",
	"sidebar.safe_search": "Bezpieczne szukanie",
	"sidebar.language":    "Godka",
	"sidebar.engines":     "Szukarki (%d)",
	"sidebar.timings":     "Czasy odpowiedzi",

	// Time range filter.
	"time_range.any":   "Kedykolwiek",
	"time_range.day":   "Ôstatni dziyń",
	"time_range.week":  "Ôstatni tydziyń",
	"time_range.month": "Ôstatni miesiōnc",
	"time_range.year":  "Ôstatni rok",

	// Safe search filter.
	"safe_search.off":      "Wyłōnczōne",
	"safe_search.moderate": "Umiarkowane",
	"safe_search.strict":   "Ôstre",

	// Language picker.
	"language.default":          "Dōmylne",
	"language.any":              "Kożdo godka",
	"language.instance_default": "Dōmylne instancyje",

	// Theme.
	"preferences.theme": "Tymat",
	"theme.auto":        "Jak systym",
	"theme.light":       "Jasny",
	"theme.dark":        "Ciymny",

	// Preferences form.
	"preferences.intro":            "Trzimane ino na tym przōndzie, w podpisanym cookie. Nic niy idzie na serwer, kerymy rzōndzymy, i niy ma żodnego kōnta.",
	"preferences.saved":            "Ustawiynia zapisane.",
	"preferences.save":             "Zapisz ustawiynia",
	"preferences.reset":            "Prziwrōć dōmylne",
	"preferences.back":             "Wrōć do szukania",
	"preferences.default_category": "Dōmylno kategoryjo",
	"preferences.form_method":      "Metoda formularza szukania",
	"preferences.method_get":       "GET — linki do udostympnianio",
	"preferences.method_post":      "POST — zapytania niy trafiajōm do adresōw i logōw",
	"preferences.cookie_note":      "Cookies na tyj instancyje: %s — jedyne, kere stawimy. Je podpisane HMAC, tak że edycyjo je unieważnio, a niy zmieniō twojich ustawiyń.",

	// About page.
	"about.title":            "Ô projekcie",
	"about.intro":            "Szukarka metainformacyjno: jedno zapytanie, wiela szukarek, jedna scalōno i uporzōndkowano ôdpowiydź. Bez kōnta, bez profilu, bez reklam.",
	"about.version":          "Wersyjo",
	"about.build":            "Kōmpilacyjo",
	"about.uptime":           "Czas działołnio",
	"about.licence":          "Licyncyjo",
	"about.formats":          "Formaty wyjścio",
	"about.engines_summary":  "%d wbudowanych, %d załōnczōnych",
	"about.privacy_heading":  "Co robi z twojim zapytaniym",
	"about.privacy_routing":  "Idzie ino do tych szukarek, kere obsugujōm żōndano kategoryjo — i nigdziej indziej.",
	"about.privacy_memory":   "Nic niy je zapisowane na dysku; liczniki poszczegōlnych szukarek sōm w pamiyńci i zerujōm sie po resztarcie.",
	"about.privacy_cookie":   "Cookie niy je stawiane, chyba że zapiszesz ustawiynia, a to cookie je podpisane.",
	"about.privacy_tracking": "Linki we wynikach sōm czyszczone ze parametrōw śledzōncych przed pokazaniym.",
	"about.by_category":      "Szukarki podle kategoryjōw",
	"about.col_category":     "Kategoryjo",
	"about.credits":          "Podziynkowania",
	"about.credits_text":     "Nypodległo implementacyjo w Go, inspirowano SearXNG (AGPL-3.0-or-later). Wiedza ô zapytaniach i parsowaniu szukarek je stōnd przeniesiono; implementacyjo w Go je ôryginalno. Ta instancyjo je rozszyrzano na tyj samyj licyncyje.",

	// Footer links.
	"footer.preferences": "ustawiynia",
	"footer.about":       "ô projekcie",
	"footer.config":      "kōnfiguracyjo",
	"footer.stats":       "statystyki",
	"footer.search":      "szukej",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// tamilCatalogue is the Tamil UI text, in Tamil script.
//
// Tamil marks the plural on the noun, so results.count and results.count_one
// differ by the noun ending; the count itself stays in digits.
var tamilCatalogue = catalogue{
	// Shared words.
	"common.search":      "தேடு",
	"common.home":        "முகப்பு",
	"common.preferences": "விருப்பத்தேர்வுகள்",
	"common.categories":  "வகைகள்",
	"common.engines":     "தேடுபொறிகள்",

	// Home page.
	"index.placeholder":  "கண்காணிக்கப்படாமல் இணையத்தில் தேடுங்கள்",
	"index.tagline":      "இணையத்தில் தேடுங்கள்.",
	"index.tagline_note": "சுயவிவரம் இல்லை, கண்காணிப்பு இல்லை, விளம்பரங்கள் இல்லை.",
	"index.stats":        "%d தேடுபொறிகள் · %d வகைகள் · JSON, CSV, RSS வெளியீடு",

	// Results.
	"results.count":             "%d முடிவுகள்",
	"results.count_one":         "%d முடிவு",
	"results.showing":           "%d இல் %d காட்டப்படுகிறது",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d தேடுபொறிகள் கிடைக்கவில்லை",
	"results.unavailable_one":   "%d தேடுபொறி கிடைக்கவில்லை",
	"results.unavailable_title": "இந்தத் தேடுபொறிகள் பதிலளிக்கவில்லை",
	"results.answer":            "பதில்",
	"results.none":              "முடிவுகள் இல்லை.",
	"results.none_hint":         "வேறு சொற்கள், வேறு வகை அல்லது குறைவான வடிகட்டிகளை முயற்சிக்கவும்.",
	"results.did_you_mean":      "%s என்று தேட விரும்புகிறீர்களா?",
	"results.pagination":        "பக்க வழிசெலுத்தல்",
	"results.previous":          "முந்தைய",
	"results.next":              "அடுத்து",
	"results.page":              "பக்கம் %d",

	// Sidebar headings.
	"sidebar.time_range":  "கால வரம்பு",
	"sidebar.safe_search": "பாதுகாப்பான தேடல்",
	"sidebar.language":    "மொழி",
	"sidebar.engines":     "தேடுபொறிகள் (%d)",
	"sidebar.timings":     "பதிலளித்த நேரம்",

	// Time range filter.
	"time_range.any":   "எந்த நேரமும்",
	"time_range.day":   "கடந்த நாள்",
	"time_range.week":  "கடந்த வாரம்",
	"time_range.month": "கடந்த மாதம்",
	"time_range.year":  "கடந்த ஆண்டு",

	// Safe search filter.
	"safe_search.off":      "முடக்கப்பட்டது",
	"safe_search.moderate": "மிதமானது",
	"safe_search.strict":   "கடுமையானது",

	// Language picker.
	"language.default":          "இயல்புநிலை",
	"language.any":              "எந்த மொழியும்",
	"language.instance_default": "இன்ஸ்டன்ஸ் இயல்புநிலை",

	// Theme.
	"preferences.theme": "தோற்றம்",
	"theme.auto":        "கணினியைப் பின்பற்று",
	"theme.light":       "ஒளி",
	"theme.dark":        "இருள்",

	// Preferences form.
	"preferences.intro":            "இந்தச் சாதனத்தில் மட்டும் கையொப்பமிட்ட குக்கியில் சேமிக்கப்படுகிறது. நாங்கள் கட்டுப்படுத்தும் சேவையகத்திற்கு எதுவும் அனுப்பப்படுவதில்லை, கணக்கும் இல்லை.",
	"preferences.saved":            "விருப்பங்கள் சேமிக்கப்பட்டன.",
	"preferences.save":             "விருப்பங்களைச் சேமி",
	"preferences.reset":            "இயல்புநிலைக்குத் திரும்பு",
	"preferences.back":             "தேடலுக்குத் திரும்பு",
	"preferences.default_category": "இயல்புநிலை வகை",
	"preferences.form_method":      "தேடல் படிவ முறை",
	"preferences.method_get":       "GET — பகிரக்கூடிய URL",
	"preferences.method_post":      "POST — வினவல்களை URL மற்றும் பதிவுகளுக்கு வெளியே வைக்கும்",
	"preferences.cookie_note":      "இந்த இன்ஸ்டன்ஸில் உள்ள குக்கிகள்: %s — நாங்கள் அமைப்பது இது மட்டுமே. இது HMAC-ஆல் கையொப்பமிடப்பட்டுள்ளது, எனவே திருத்தினால் அது உங்கள் அமைப்புகளை மாற்றாமல் செல்லாததாகும்.",

	// About page.
	"about.title":            "பற்றி",
	"about.intro":            "ஒரு மீத்தேடல் பொறி: ஒரு வினவல், பல தேடுபொறிகள், ஒரே இணைக்கப்பட்டு மறுவரிசைப்படுத்தப்பட்ட பதில். கணக்கு இல்லை, சுயவிவரம் இல்லை, விளம்பரம் இல்லை.",
	"about.version":          "பதிப்பு",
	"about.build":            "கட்டமைப்பு",
	"about.uptime":           "இயங்கிய நேரம்",
	"about.licence":          "உரிமம்",
	"about.formats":          "வெளியீட்டு வடிவங்கள்",
	"about.engines_summary":  "%d உள்ளடக்கப்பட்டது, %d இயக்கத்தில்",
	"about.privacy_heading":  "உங்கள் வினவலுடன் இது என்ன செய்கிறது",
	"about.privacy_routing":  "கோரப்பட்ட வகையை வழங்கும் தேடுபொறிகளுக்கு மட்டுமே அனுப்பப்படும் — வேறு எங்கும் இல்லை.",
	"about.privacy_memory":   "வட்டில் எதுவும் எழுதப்படுவதில்லை; தேடுபொறி வாரியான எண்ணிகள் நினைவகத்தில் இருக்கின்றன, மறுதொடக்கத்தில் பூஜ்ஜியமாகின்றன.",
	"about.privacy_cookie":   "நீங்கள் விருப்பங்களைச் சேமித்தால் மட்டுமே குக்கி அமைக்கப்படும், அந்தக் குக்கி கையொப்பமிடப்பட்டுள்ளது.",
	"about.privacy_tracking": "முடிவுகளின் இணைப்புகள் காட்டப்படும் முன் கண்காணிப்பு அளவுருக்கள் நீக்கப்படுகின்றன.",
	"about.by_category":      "வகை வாரியாக தேடுபொறிகள்",
	"about.col_category":     "வகை",
	"about.credits":          "நன்றியுரைகள்",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) தூண்டுதலால் உருவான சுயாதீன Go செயலாக்கம். தேடுபொறிகளின் கோரிக்கை மற்றும் பாகுபடுத்தும் அறிவு அங்கிருந்து கொண்டுவரப்பட்டது; Go செயலாக்கம் அசலானது. இந்த இன்ஸ்டன்ஸ் அதே உரிமத்தின் கீழ் வழங்கப்படுகிறது.",

	// Footer links.
	"footer.preferences": "விருப்பங்கள்",
	"footer.about":       "பற்றி",
	"footer.config":      "அமைப்பு",
	"footer.stats":       "புள்ளிவிவரங்கள்",
	"footer.search":      "தேடு",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// teluguCatalogue is the Telugu UI text, in Telugu script.
//
// Telugu marks plural on the noun (ఫలితం / ఫలితాలు), so the two result-count
// keys differ there and nowhere else.
var teluguCatalogue = catalogue{
	// Shared words.
	"common.search":      "వెతకండి",
	"common.home":        "హోమ్",
	"common.preferences": "ప్రాధాన్యతలు",
	"common.categories":  "వర్గాలు",
	"common.engines":     "ఇంజిన్లు",

	// Home page.
	"index.placeholder":  "ట్రాక్ చేయబడకుండా వెబ్లో వెతకండి",
	"index.tagline":      "వెబ్లో వెతకండి.",
	"index.tagline_note": "ప్రొఫైల్ లేదు, ట్రాకింగ్ లేదు, ప్రకటనలు లేవు.",
	"index.stats":        "%d ఇంజిన్లు · %d వర్గాలు · JSON, CSV మరియు RSS అవుట్పుట్",

	// Results.
	"results.count":             "%d ఫలితాలు",
	"results.count_one":         "%d ఫలితం",
	"results.showing":           "%d / %d చూపిస్తోంది",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d ఇంజిన్లు అందుబాటులో లేవు",
	"results.unavailable_one":   "%d ఇంజిన్ అందుబాటులో లేదు",
	"results.unavailable_title": "ఈ ఇంజిన్లు సమాధానం ఇవ్వలేదు",
	"results.answer":            "సమాధానం",
	"results.none":              "ఫలితాలు లేవు.",
	"results.none_hint":         "వేరే పదాలు, వేరే వర్గం లేదా తక్కువ ఫిల్టర్లతో ప్రయత్నించండి.",
	"results.did_you_mean":      "మీరు %s అని అర్థం చేసుకున్నారా?",
	"results.pagination":        "పేజీ విభజన",
	"results.previous":          "మునుపటి",
	"results.next":              "తదుపరి",
	"results.page":              "పేజీ %d",

	// Sidebar headings.
	"sidebar.time_range":  "కాల పరిధి",
	"sidebar.safe_search": "సురక్షిత శోధన",
	"sidebar.language":    "భాష",
	"sidebar.engines":     "ఇంజిన్లు (%d)",
	"sidebar.timings":     "ప్రతిస్పందన సమయాలు",

	// Time range filter.
	"time_range.any":   "ఎప్పుడైనా",
	"time_range.day":   "గత రోజు",
	"time_range.week":  "గత వారం",
	"time_range.month": "గత నెల",
	"time_range.year":  "గత సంవత్సరం",

	// Safe search filter.
	"safe_search.off":      "ఆఫ్",
	"safe_search.moderate": "మధ్యస్థం",
	"safe_search.strict":   "కఠినం",

	// Language picker.
	"language.default":          "డిఫాల్ట్",
	"language.any":              "ఏ భాష అయినా",
	"language.instance_default": "ఇన్స్టాన్స్ డిఫాల్ట్",

	// Theme.
	"preferences.theme": "థీమ్",
	"theme.auto":        "సిస్టమ్ను అనుసరించు",
	"theme.light":       "లైట్",
	"theme.dark":        "డార్క్",

	// Preferences form.
	"preferences.intro":            "ఈ పరికరంలోని సంతకం చేసిన కుకీలో మాత్రమే నిల్వ చేయబడుతుంది. మేము నియంత్రించే సర్వర్కు ఏదీ పంపబడదు, ఖాతా కూడా లేదు.",
	"preferences.saved":            "ప్రాధాన్యతలు సేవ్ చేయబడ్డాయి.",
	"preferences.save":             "ప్రాధాన్యతలను సేవ్ చేయి",
	"preferences.reset":            "డిఫాల్ట్లకు తిరిగి సెట్ చేయి",
	"preferences.back":             "శోధనకు తిరిగి వెళ్లు",
	"preferences.default_category": "డిఫాల్ట్ వర్గం",
	"preferences.form_method":      "శోధన ఫారం పద్ధతి",
	"preferences.method_get":       "GET — పంచుకోగల URLలు",
	"preferences.method_post":      "POST — ప్రశ్నలను URLలు మరియు లాగ్ల నుండి దూరంగా ఉంచుతుంది",
	"preferences.cookie_note":      "ఈ ఇన్స్టాన్స్లో కుకీలు: %s — మేము సెట్ చేసేది ఇది ఒక్కటే. ఇది HMAC-తో సంతకం చేయబడింది, కాబట్టి దీన్ని మార్చడం మీ సెట్టింగ్లను మార్చకుండా దాన్ని చెల్లనిదిగా చేస్తుంది.",

	// About page.
	"about.title":            "గురించి",
	"about.intro":            "మెటాసెర్చ్ ఇంజిన్: ఒక ప్రశ్న, అనేక ఇంజిన్లు, ఒకే విలీనం చేసి మళ్లీ క్రమబద్ధీకరించిన సమాధానం. ఖాతా లేదు, ప్రొఫైల్ లేదు, ప్రకటనలు లేవు.",
	"about.version":          "వెర్షన్",
	"about.build":            "బిల్డ్",
	"about.uptime":           "నడుస్తున్న సమయం",
	"about.licence":          "లైసెన్స్",
	"about.formats":          "అవుట్పుట్ ఫార్మాట్లు",
	"about.engines_summary":  "%d కంపైల్ చేయబడ్డాయి, %d ప్రారంభించబడ్డాయి",
	"about.privacy_heading":  "మీ ప్రశ్నతో ఇది ఏమి చేస్తుంది",
	"about.privacy_routing":  "అభ్యర్థించిన వర్గాన్ని అందించే ఇంజిన్లకు మాత్రమే పంపబడుతుంది — మరెక్కడికీ లేదు.",
	"about.privacy_memory":   "డిస్క్కు ఏదీ రాయబడదు; ఇంజిన్ వారీగా కౌంటర్లు మెమరీలో ఉంటాయి, పునఃప్రారంభంలో రీసెట్ అవుతాయి.",
	"about.privacy_cookie":   "మీరు ప్రాధాన్యతలు సేవ్ చేయకపోతే కుకీ సెట్ చేయబడదు, మరియు ఆ కుకీ సంతకం చేయబడి ఉంటుంది.",
	"about.privacy_tracking": "ఫలితాల లింక్లు చూపించే ముందు ట్రాకింగ్ పారామీటర్లు తొలగించబడతాయి.",
	"about.by_category":      "వర్గం వారీగా ఇంజిన్లు",
	"about.col_category":     "వర్గం",
	"about.credits":          "కృతజ్ఞతలు",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) ప్రేరణతో రూపొందిన స్వతంత్ర Go అమలు. ఇంజిన్ అభ్యర్థన మరియు పార్సింగ్ జ్ఞానం అక్కడి నుండి తీసుకోబడింది; Go అమలు అసలైనది. ఈ ఇన్స్టాన్స్ అదే లైసెన్స్ కింద పంపిణీ చేయబడుతుంది.",

	// Footer links.
	"footer.preferences": "ప్రాధాన్యతలు",
	"footer.about":       "గురించి",
	"footer.config":      "కాన్ఫిగ్",
	"footer.stats":       "గణాంకాలు",
	"footer.search":      "వెతకండి",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// thaiCatalogue is the Thai UI text, in Thai script.
//
// Thai has no plural inflection and no spaces between words, so the text is
// kept to short phrases: a button or heading that wraps is the one thing this
// UI cannot afford. Both result-count keys therefore carry the same wording.
var thaiCatalogue = catalogue{
	// Shared words.
	"common.search":      "ค้นหา",
	"common.home":        "หน้าแรก",
	"common.preferences": "การตั้งค่า",
	"common.categories":  "หมวดหมู่",
	"common.engines":     "เครื่องมือค้นหา",

	// Home page.
	"index.placeholder":  "ค้นหาเว็บโดยไม่ถูกติดตาม",
	"index.tagline":      "ค้นหาเว็บ",
	"index.tagline_note": "ไม่มีโปรไฟล์ ไม่มีการติดตาม ไม่มีโฆษณา",
	"index.stats":        "เครื่องมือค้นหา %d ราย · หมวดหมู่ %d หมวด · เอาต์พุต JSON, CSV และ RSS",

	// Results.
	"results.count":             "%d ผลลัพธ์",
	"results.count_one":         "%d ผลลัพธ์",
	"results.showing":           "แสดง %d จาก %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "เครื่องมือค้นหา %d รายใช้งานไม่ได้",
	"results.unavailable_one":   "เครื่องมือค้นหา %d รายใช้งานไม่ได้",
	"results.unavailable_title": "เครื่องมือค้นหาเหล่านี้ไม่ตอบสนอง",
	"results.answer":            "คำตอบ",
	"results.none":              "ไม่พบผลลัพธ์",
	"results.none_hint":         "ลองใช้คำอื่น หมวดหมู่อื่น หรือลดตัวกรองลง",
	"results.did_you_mean":      "คุณหมายถึง %s หรือไม่",
	"results.pagination":        "การแบ่งหน้า",
	"results.previous":          "ก่อนหน้า",
	"results.next":              "ถัดไป",
	"results.page":              "หน้า %d",

	// Sidebar headings.
	"sidebar.time_range":  "ช่วงเวลา",
	"sidebar.safe_search": "การค้นหาที่ปลอดภัย",
	"sidebar.language":    "ภาษา",
	"sidebar.engines":     "เครื่องมือค้นหา (%d)",
	"sidebar.timings":     "เวลาตอบสนอง",

	// Time range filter.
	"time_range.any":   "ทุกช่วงเวลา",
	"time_range.day":   "วันล่าสุด",
	"time_range.week":  "สัปดาห์ล่าสุด",
	"time_range.month": "เดือนล่าสุด",
	"time_range.year":  "ปีล่าสุด",

	// Safe search filter.
	"safe_search.off":      "ปิด",
	"safe_search.moderate": "ปานกลาง",
	"safe_search.strict":   "เข้มงวด",

	// Language picker.
	"language.default":          "ค่าเริ่มต้น",
	"language.any":              "ทุกภาษา",
	"language.instance_default": "ค่าเริ่มต้นของอินสแตนซ์",

	// Theme.
	"preferences.theme": "ธีม",
	"theme.auto":        "ตามระบบ",
	"theme.light":       "สว่าง",
	"theme.dark":        "มืด",

	// Preferences form.
	"preferences.intro":            "จัดเก็บไว้ในคุกกี้ที่ลงลายเซ็นแล้วบนอุปกรณ์นี้เท่านั้น ไม่มีข้อมูลใดถูกส่งไปยังเซิร์ฟเวอร์ที่เราควบคุม และไม่มีบัญชีผู้ใช้",
	"preferences.saved":            "บันทึกการตั้งค่าแล้ว",
	"preferences.save":             "บันทึกการตั้งค่า",
	"preferences.reset":            "รีเซ็ตเป็นค่าเริ่มต้น",
	"preferences.back":             "กลับไปค้นหา",
	"preferences.default_category": "หมวดหมู่เริ่มต้น",
	"preferences.form_method":      "วิธีส่งแบบฟอร์มค้นหา",
	"preferences.method_get":       "GET — แชร์ URL ได้",
	"preferences.method_post":      "POST — เก็บคำค้นไม่ให้อยู่ใน URL และบันทึกเหตุการณ์",
	"preferences.cookie_note":      "คุกกี้บนอินสแตนซ์นี้: %s — เป็นคุกกี้เดียวที่เราตั้ง ลงลายเซ็นด้วย HMAC ดังนั้นการแก้ไขจะทำให้ใช้ไม่ได้ แทนที่จะเปลี่ยนการตั้งค่าของคุณ",

	// About page.
	"about.title":            "เกี่ยวกับ",
	"about.intro":            "เมต้าเสิร์ชเอนจิน: คำค้นเดียว เครื่องมือค้นหาหลายแหล่ง และคำตอบเดียวที่รวมและจัดอันดับใหม่แล้ว ไม่มีบัญชี ไม่มีโปรไฟล์ ไม่มีโฆษณา",
	"about.version":          "เวอร์ชัน",
	"about.build":            "บิลด์",
	"about.uptime":           "ระยะเวลาทำงาน",
	"about.licence":          "สัญญาอนุญาต",
	"about.formats":          "รูปแบบเอาต์พุต",
	"about.engines_summary":  "คอมไพล์มา %d ราย เปิดใช้ %d ราย",
	"about.privacy_heading":  "ระบบทำอะไรกับคำค้นของคุณ",
	"about.privacy_routing":  "ส่งไปยังเครื่องมือค้นหาที่ให้บริการหมวดหมู่ที่ขอเท่านั้น — ไม่ส่งที่อื่น",
	"about.privacy_memory":   "ไม่มีการเขียนลงดิสก์ ตัวนับแยกตามเครื่องมือค้นหาอยู่ในหน่วยความจำและรีเซ็ตเมื่อเริ่มระบบใหม่",
	"about.privacy_cookie":   "จะไม่มีการตั้งคุกกี้เว้นแต่คุณบันทึกการตั้งค่า และคุกกี้นั้นลงลายเซ็นไว้",
	"about.privacy_tracking": "ลิงก์ผลลัพธ์จะถูกตัดพารามิเตอร์ติดตามก่อนแสดง",
	"about.by_category":      "เครื่องมือค้นหาแยกตามหมวดหมู่",
	"about.col_category":     "หมวดหมู่",
	"about.credits":          "เครดิต",
	"about.credits_text":     "การใช้งานภาษา Go ที่เป็นอิสระ ได้แรงบันดาลใจจาก SearXNG (AGPL-3.0-or-later) องค์ความรู้เรื่องการร้องขอและการแยกวิเคราะห์ของเครื่องมือค้นหาพอร์ตมาจากโครงการนั้น ส่วนการใช้งานภาษา Go เป็นผลงานของผู้พัฒนาเอง อินสแตนซ์นี้เผยแพร่ภายใต้สัญญาอนุญาตเดียวกัน",

	// Footer links.
	"footer.preferences": "การตั้งค่า",
	"footer.about":       "เกี่ยวกับ",
	"footer.config":      "การกำหนดค่า",
	"footer.stats":       "สถิติ",
	"footer.search":      "ค้นหา",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// tatarCatalogue is the Tatar UI text, in Cyrillic script.
//
// Tatar has a single plural form for counted nouns when the count is in digits,
// so both result-count keys carry the same wording — the compromise the Turkish
// catalogue already makes.
var tatarCatalogue = catalogue{
	// Shared words.
	"common.search":      "Эзләү",
	"common.home":        "Баш бит",
	"common.preferences": "Көйләүләр",
	"common.categories":  "Төркемнәр",
	"common.engines":     "Эзләү системалары",

	// Home page.
	"index.placeholder":  "Күзәтелмичә интернеттан эзләү",
	"index.tagline":      "Интернеттан эзләү.",
	"index.tagline_note": "Профиль юк, күзәтү юк, реклама юк.",
	"index.stats":        "%d эзләү системасы · %d төркем · JSON, CSV һәм RSS чыгарылышы",

	// Results.
	"results.count":             "%d нәтиҗә",
	"results.count_one":         "%d нәтиҗә",
	"results.showing":           "%d / %d күрсәтелә",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d эзләү системасы эшләми",
	"results.unavailable_one":   "%d эзләү системасы эшләми",
	"results.unavailable_title": "Бу системалар җавап бирмәде",
	"results.answer":            "Җавап",
	"results.none":              "Нәтиҗәләр юк.",
	"results.none_hint":         "Башка сүзләр, башка төркем яки азрак фильтр белән эзләп карагыз.",
	"results.did_you_mean":      "Сез %s дип эзләдегезме?",
	"results.pagination":        "Битләргә бүлү",
	"results.previous":          "Алдагы",
	"results.next":              "Киләсе",
	"results.page":              "%d бит",

	// Sidebar headings.
	"sidebar.time_range":  "Вакыт аралыгы",
	"sidebar.safe_search": "Хәвефсез эзләү",
	"sidebar.language":    "Тел",
	"sidebar.engines":     "Эзләү системалары (%d)",
	"sidebar.timings":     "Җавап вакытлары",

	// Time range filter.
	"time_range.any":   "Теләсә кайсы вакыт",
	"time_range.day":   "Соңгы көн",
	"time_range.week":  "Соңгы атна",
	"time_range.month": "Соңгы ай",
	"time_range.year":  "Соңгы ел",

	// Safe search filter.
	"safe_search.off":      "Сүнгән",
	"safe_search.moderate": "Уртача",
	"safe_search.strict":   "Каты",

	// Language picker.
	"language.default":          "Килешү буенча",
	"language.any":              "Теләсә кайсы тел",
	"language.instance_default": "Бу өлгедә килешү буенча",

	// Theme.
	"preferences.theme": "Тема",
	"theme.auto":        "Системага туры килсен",
	"theme.light":       "Якты",
	"theme.dark":        "Караңгы",

	// Preferences form.
	"preferences.intro":            "Фәкать бу җайланмада гына имзаланган cookie-да саклана. Без контрольдә тоткан серверга бернәрсә дә җибәрелми, хисап язмасы да юк.",
	"preferences.saved":            "Көйләүләр сакланды.",
	"preferences.save":             "Көйләүләрне саклау",
	"preferences.reset":            "Килешү буенча кире кайтару",
	"preferences.back":             "Эзләүгә кире кайту",
	"preferences.default_category": "Килешү буенча төркем",
	"preferences.form_method":      "Эзләү формасы ысулы",
	"preferences.method_get":       "GET — уртаклашырга мөмкин булган URL",
	"preferences.method_post":      "POST — сорауларны URL һәм журналлардан читтә тота",
	"preferences.cookie_note":      "Бу өлгедә cookie-лар: %s — без куя торган бердәнбер cookie. Ул HMAC белән имзаланган, шуңа күрә аны үзгәртү көйләүләрегезне үзгәртмичә, аны яраксыз итә.",

	// About page.
	"about.title":            "Проект турында",
	"about.intro":            "Метаэзләү системасы: бер сорау, күп системалар, берләштерелгән һәм яңадан тәртипкә салынган бер җавап. Хисап язмасы юк, профиль юк, реклама юк.",
	"about.version":          "Юрама",
	"about.build":            "Җыю",
	"about.uptime":           "Эшләү вакыты",
	"about.licence":          "Лицензия",
	"about.formats":          "Чыгару форматлары",
	"about.engines_summary":  "%d кертелгән, %d кабызылган",
	"about.privacy_heading":  "Сезнең сорау белән нәрсә эшләнә",
	"about.privacy_routing":  "Ул соралган төркемне хезмәтләндерүче системаларга гына җибәрелә — башка беркая да.",
	"about.privacy_memory":   "Дискка бернәрсә дә язылмый; һәр система буенча счетчиклар хәтердә тора һәм яңадан эшләткәндә нульгә китә.",
	"about.privacy_cookie":   "Көйләүләрне сакламасагыз, cookie куелмый, ә сакланганда куелган cookie имзаланган.",
	"about.privacy_tracking": "Нәтиҗәләрнең сылтамалары күрсәтелгәнче күзәтү параметрларыннан чистартыла.",
	"about.by_category":      "Төркемнәр буенча эзләү системалары",
	"about.col_category":     "Төркем",
	"about.credits":          "Рәхмәтләр",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) белән рухландырылган бәйсез Go гамәлгә кую. Системаларга сорау җибәрү һәм аларны анализлау белеме шуннан күчерелгән; Go гамәлгә куюы оригиналь. Бу өлге шул ук лицензия белән таратыла.",

	// Footer links.
	"footer.preferences": "көйләүләр",
	"footer.about":       "проект турында",
	"footer.config":      "конфигурация",
	"footer.stats":       "статистика",
	"footer.search":      "эзләү",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// ukrainianCatalogue is the Ukrainian UI text, in Cyrillic script.
//
// Ukrainian has one/few/many and differs from Russian at 2–4; the general plural
// is used for both count keys' non-singular form, which reads correctly for the
// counts a result list usually shows.
var ukrainianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Пошук",
	"common.home":        "Головна",
	"common.preferences": "Налаштування",
	"common.categories":  "Категорії",
	"common.engines":     "Пошукові системи",

	// Home page.
	"index.placeholder":  "Шукайте в інтернеті без стеження",
	"index.tagline":      "Пошук в інтернеті.",
	"index.tagline_note": "Без профілю, без стеження, без реклами.",
	"index.stats":        "%d пошукових систем · %d категорій · вивід у JSON, CSV і RSS",

	// Results.
	"results.count":             "%d результатів",
	"results.count_one":         "%d результат",
	"results.showing":           "показано %d з %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d пошукових систем недоступні",
	"results.unavailable_one":   "%d пошукова система недоступна",
	"results.unavailable_title": "Ці системи не відповіли",
	"results.answer":            "Відповідь",
	"results.none":              "Результатів немає.",
	"results.none_hint":         "Спробуйте інше формулювання, іншу категорію або менше фільтрів.",
	"results.did_you_mean":      "Можливо, ви шукали %s?",
	"results.pagination":        "Посторінкова навігація",
	"results.previous":          "Назад",
	"results.next":              "Далі",
	"results.page":              "Сторінка %d",

	// Sidebar headings.
	"sidebar.time_range":  "Проміжок часу",
	"sidebar.safe_search": "Безпечний пошук",
	"sidebar.language":    "Мова",
	"sidebar.engines":     "Пошукові системи (%d)",
	"sidebar.timings":     "Час відповіді",

	// Time range filter.
	"time_range.any":   "За весь час",
	"time_range.day":   "За добу",
	"time_range.week":  "За тиждень",
	"time_range.month": "За місяць",
	"time_range.year":  "За рік",

	// Safe search filter.
	"safe_search.off":      "Вимкнено",
	"safe_search.moderate": "Помірний",
	"safe_search.strict":   "Суворий",

	// Language picker.
	"language.default":          "За замовчуванням",
	"language.any":              "Будь-яка мова",
	"language.instance_default": "Типове для екземпляра",

	// Theme.
	"preferences.theme": "Тема",
	"theme.auto":        "Як у системі",
	"theme.light":       "Світла",
	"theme.dark":        "Темна",

	// Preferences form.
	"preferences.intro":            "Зберігається лише на цьому пристрої, у підписаній cookie. Нічого не надсилається на сервер, який ми контролюємо, і облікового запису немає.",
	"preferences.saved":            "Налаштування збережено.",
	"preferences.save":             "Зберегти налаштування",
	"preferences.reset":            "Скинути до типових",
	"preferences.back":             "Повернутися до пошуку",
	"preferences.default_category": "Категорія за замовчуванням",
	"preferences.form_method":      "Метод форми пошуку",
	"preferences.method_get":       "GET — посиланнями можна ділитися",
	"preferences.method_post":      "POST — запити не потрапляють в адреси та журнали",
	"preferences.cookie_note":      "Cookie на цьому екземплярі: %s — єдина, яку ми встановлюємо. Вона підписана HMAC, тому редагування робить її недійсною, а не змінює ваші налаштування.",

	// About page.
	"about.title":            "Про проєкт",
	"about.intro":            "Метапошуковик: один запит, багато систем, одна об'єднана й пересортована відповідь. Без облікового запису, без профілю, без реклами.",
	"about.version":          "Версія",
	"about.build":            "Збірка",
	"about.uptime":           "Час роботи",
	"about.licence":          "Ліцензія",
	"about.formats":          "Формати виводу",
	"about.engines_summary":  "%d вбудовано, %d увімкнено",
	"about.privacy_heading":  "Що робить із вашим запитом",
	"about.privacy_routing":  "Він надсилається лише тим системам, які обслуговують запитану категорію, — і більше нікуди.",
	"about.privacy_memory":   "На диск нічого не записується; лічильники за системами живуть у пам'яті й скидаються під час перезапуску.",
	"about.privacy_cookie":   "Cookie не встановлюється, якщо ви не збережете налаштування, і ця cookie підписана.",
	"about.privacy_tracking": "Посилання в результатах очищуються від параметрів відстеження перед показом.",
	"about.by_category":      "Пошукові системи за категоріями",
	"about.col_category":     "Категорія",
	"about.credits":          "Подяки",
	"about.credits_text":     "Незалежна реалізація мовою Go, натхненна SearXNG (AGPL-3.0-or-later). Знання про запити й розбір відповідей пошукових систем перенесено звідти; реалізація мовою Go оригінальна. Цей екземпляр розповсюджується за тією ж ліцензією.",

	// Footer links.
	"footer.preferences": "налаштування",
	"footer.about":       "про проєкт",
	"footer.config":      "конфігурація",
	"footer.stats":       "статистика",
	"footer.search":      "пошук",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// vietnameseCatalogue is the Vietnamese UI text.
//
// Vietnamese does not inflect nouns for number, so both result-count keys carry
// the same wording and the count in digits carries the plurality.
var vietnameseCatalogue = catalogue{
	// Shared words.
	"common.search":      "Tìm kiếm",
	"common.home":        "Trang chủ",
	"common.preferences": "Tùy chọn",
	"common.categories":  "Danh mục",
	"common.engines":     "Công cụ tìm kiếm",

	// Home page.
	"index.placeholder":  "Tìm kiếm web mà không bị theo dõi",
	"index.tagline":      "Tìm kiếm trên web.",
	"index.tagline_note": "Không hồ sơ, không theo dõi, không quảng cáo.",
	"index.stats":        "%d công cụ tìm kiếm · %d danh mục · đầu ra JSON, CSV và RSS",

	// Results.
	"results.count":             "%d kết quả",
	"results.count_one":         "%d kết quả",
	"results.showing":           "đang hiển thị %d trong %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d công cụ tìm kiếm không khả dụng",
	"results.unavailable_one":   "%d công cụ tìm kiếm không khả dụng",
	"results.unavailable_title": "Các công cụ tìm kiếm này không phản hồi",
	"results.answer":            "Trả lời",
	"results.none":              "Không có kết quả.",
	"results.none_hint":         "Hãy thử cách diễn đạt khác, danh mục khác hoặc ít bộ lọc hơn.",
	"results.did_you_mean":      "Có phải bạn muốn tìm %s?",
	"results.pagination":        "Phân trang",
	"results.previous":          "Trước",
	"results.next":              "Tiếp",
	"results.page":              "Trang %d",

	// Sidebar headings.
	"sidebar.time_range":  "Khoảng thời gian",
	"sidebar.safe_search": "Tìm kiếm an toàn",
	"sidebar.language":    "Ngôn ngữ",
	"sidebar.engines":     "Công cụ tìm kiếm (%d)",
	"sidebar.timings":     "Thời gian phản hồi",

	// Time range filter.
	"time_range.any":   "Mọi lúc",
	"time_range.day":   "1 ngày qua",
	"time_range.week":  "1 tuần qua",
	"time_range.month": "1 tháng qua",
	"time_range.year":  "1 năm qua",

	// Safe search filter.
	"safe_search.off":      "Tắt",
	"safe_search.moderate": "Vừa phải",
	"safe_search.strict":   "Nghiêm ngặt",

	// Language picker.
	"language.default":          "Mặc định",
	"language.any":              "Mọi ngôn ngữ",
	"language.instance_default": "Mặc định của máy chủ",

	// Theme.
	"preferences.theme": "Giao diện",
	"theme.auto":        "Theo hệ thống",
	"theme.light":       "Sáng",
	"theme.dark":        "Tối",

	// Preferences form.
	"preferences.intro":            "Chỉ lưu trên thiết bị này trong một cookie có chữ ký. Không có gì được gửi đến máy chủ do chúng tôi kiểm soát và không có tài khoản.",
	"preferences.saved":            "Đã lưu tùy chọn.",
	"preferences.save":             "Lưu tùy chọn",
	"preferences.reset":            "Đặt lại về mặc định",
	"preferences.back":             "Quay lại tìm kiếm",
	"preferences.default_category": "Danh mục mặc định",
	"preferences.form_method":      "Phương thức biểu mẫu tìm kiếm",
	"preferences.method_get":       "GET — URL chia sẻ được",
	"preferences.method_post":      "POST — giữ truy vấn ngoài URL và nhật ký",
	"preferences.cookie_note":      "Cookie trên máy chủ này: %s — cookie duy nhất chúng tôi đặt. Nó được ký bằng HMAC, nên sửa nó sẽ làm nó không hợp lệ thay vì thay đổi cài đặt của bạn.",

	// About page.
	"about.title":            "Giới thiệu",
	"about.intro":            "Một công cụ siêu tìm kiếm: một truy vấn, nhiều công cụ, một câu trả lời đã hợp nhất và xếp hạng lại. Không tài khoản, không hồ sơ, không quảng cáo.",
	"about.version":          "Phiên bản",
	"about.build":            "Bản dựng",
	"about.uptime":           "Thời gian hoạt động",
	"about.licence":          "Giấy phép",
	"about.formats":          "Định dạng đầu ra",
	"about.engines_summary":  "%d được biên dịch, %d được bật",
	"about.privacy_heading":  "Điều gì xảy ra với truy vấn của bạn",
	"about.privacy_routing":  "Nó chỉ được gửi đến các công cụ phục vụ danh mục được yêu cầu — không gửi đi đâu khác.",
	"about.privacy_memory":   "Không có gì được ghi lên đĩa; bộ đếm theo từng công cụ nằm trong bộ nhớ và được đặt lại khi khởi động lại.",
	"about.privacy_cookie":   "Không có cookie nào được đặt trừ khi bạn lưu tùy chọn, và cookie đó có chữ ký.",
	"about.privacy_tracking": "Các liên kết kết quả được loại bỏ tham số theo dõi trước khi hiển thị.",
	"about.by_category":      "Công cụ tìm kiếm theo danh mục",
	"about.col_category":     "Danh mục",
	"about.credits":          "Ghi công",
	"about.credits_text":     "Một bản triển khai độc lập bằng Go, lấy cảm hứng từ SearXNG (AGPL-3.0-or-later). Kiến thức về yêu cầu và phân tích của các công cụ tìm kiếm được chuyển từ đó; phần triển khai bằng Go là nguyên bản. Máy chủ này được phân phối theo cùng giấy phép.",

	// Footer links.
	"footer.preferences": "tùy chọn",
	"footer.about":       "giới thiệu",
	"footer.config":      "cấu hình",
	"footer.stats":       "thống kê",
	"footer.search":      "tìm kiếm",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// portugueseBRCatalogue is the Brazilian Portuguese UI text.
//
// It is a separate catalogue from pt on purpose: Brazilian usage differs in the
// words, not only in the spelling — "mecanismos de busca" rather than "motores",
// "rastreamento" rather than "rastreio". The European catalogue stays as it is.
var portugueseBRCatalogue = catalogue{
	// Shared words.
	"common.search":      "Pesquisar",
	"common.home":        "Início",
	"common.preferences": "Preferências",
	"common.categories":  "Categorias",
	"common.engines":     "Mecanismos de busca",

	// Home page.
	"index.placeholder":  "Pesquise na web sem ser rastreado",
	"index.tagline":      "Pesquise na web.",
	"index.tagline_note": "Sem perfil, sem rastreamento, sem anúncios.",
	"index.stats":        "%d mecanismos de busca · %d categorias · saída em JSON, CSV e RSS",

	// Results.
	"results.count":             "%d resultados",
	"results.count_one":         "%d resultado",
	"results.showing":           "mostrando %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d mecanismos de busca indisponíveis",
	"results.unavailable_one":   "%d mecanismo de busca indisponível",
	"results.unavailable_title": "Estes mecanismos de busca não responderam",
	"results.answer":            "Resposta",
	"results.none":              "Nenhum resultado.",
	"results.none_hint":         "Tente outra formulação, outra categoria ou menos filtros.",
	"results.did_you_mean":      "Você quis dizer %s?",
	"results.pagination":        "Paginação",
	"results.previous":          "Anterior",
	"results.next":              "Próxima",
	"results.page":              "Página %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervalo de tempo",
	"sidebar.safe_search": "Pesquisa segura",
	"sidebar.language":    "Idioma",
	"sidebar.engines":     "Mecanismos de busca (%d)",
	"sidebar.timings":     "Tempos de resposta",

	// Time range filter.
	"time_range.any":   "Qualquer período",
	"time_range.day":   "Último dia",
	"time_range.week":  "Última semana",
	"time_range.month": "Último mês",
	"time_range.year":  "Último ano",

	// Safe search filter.
	"safe_search.off":      "Desativada",
	"safe_search.moderate": "Moderada",
	"safe_search.strict":   "Estrita",

	// Language picker.
	"language.default":          "Padrão",
	"language.any":              "Qualquer idioma",
	"language.instance_default": "Padrão da instância",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Seguir o sistema",
	"theme.light":       "Claro",
	"theme.dark":        "Escuro",

	// Preferences form.
	"preferences.intro":            "Armazenado apenas neste dispositivo, em um cookie assinado. Nada é enviado a um servidor que controlamos e não existe conta.",
	"preferences.saved":            "Preferências salvas.",
	"preferences.save":             "Salvar preferências",
	"preferences.reset":            "Restaurar padrões",
	"preferences.back":             "Voltar à pesquisa",
	"preferences.default_category": "Categoria padrão",
	"preferences.form_method":      "Método do formulário de pesquisa",
	"preferences.method_get":       "GET — URLs compartilháveis",
	"preferences.method_post":      "POST — mantém as consultas fora das URLs e dos logs",
	"preferences.cookie_note":      "Cookies nesta instância: %s — o único que definimos. Ele é assinado com HMAC, então editá-lo o invalida em vez de alterar suas configurações.",

	// About page.
	"about.title":            "Sobre",
	"about.intro":            "Um metabuscador: uma consulta, muitos mecanismos, uma resposta combinada e reordenada. Sem conta, sem perfil, sem publicidade.",
	"about.version":          "Versão",
	"about.build":            "Compilação",
	"about.uptime":           "Tempo em execução",
	"about.licence":          "Licença",
	"about.formats":          "Formatos de saída",
	"about.engines_summary":  "%d compilados, %d ativos",
	"about.privacy_heading":  "O que ele faz com a sua consulta",
	"about.privacy_routing":  "Ela é enviada aos mecanismos que atendem a categoria solicitada — e a mais nada.",
	"about.privacy_memory":   "Nada é gravado no disco; os contadores por mecanismo ficam na memória e são zerados na reinicialização.",
	"about.privacy_cookie":   "Nenhum cookie é definido, a menos que você salve preferências, e esse cookie é assinado.",
	"about.privacy_tracking": "Os links dos resultados são limpos de parâmetros de rastreamento antes de serem exibidos.",
	"about.by_category":      "Mecanismos por categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Créditos",
	"about.credits_text":     "Uma implementação independente em Go inspirada no SearXNG (AGPL-3.0-or-later). O conhecimento sobre requisições e análise dos mecanismos foi portado de lá; a implementação em Go é original. Esta instância é distribuída sob a mesma licença.",

	// Footer links.
	"footer.preferences": "preferências",
	"footer.about":       "sobre",
	"footer.config":      "configuração",
	"footer.stats":       "estatísticas",
	"footer.search":      "pesquisar",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// chineseTraditionalCatalogue is the Traditional Chinese UI text used in Taiwan
// and Hong Kong.
//
// The wording is not a character-by-character conversion of the Simplified
// catalogue: Taiwan usage says 搜尋 rather than 搜索, 網路 rather than 網絡, 預設
// rather than 默認, 執行個體 for "instance", and the counter is 筆 rather than 條.
// Both count keys carry the same wording because Chinese has no plural
// inflection.
var chineseTraditionalCatalogue = catalogue{
	// Shared words.
	"common.search":      "搜尋",
	"common.home":        "首頁",
	"common.preferences": "偏好設定",
	"common.categories":  "分類",
	"common.engines":     "引擎",

	// Home page.
	"index.placeholder":  "不被追蹤地搜尋網路",
	"index.tagline":      "搜尋網路。",
	"index.tagline_note": "沒有個人檔案，沒有追蹤，沒有廣告。",
	"index.stats":        "%d 個引擎 · %d 個分類 · JSON、CSV 與 RSS 輸出",

	// Results.
	"results.count":             "%d 筆結果",
	"results.count_one":         "%d 筆結果",
	"results.showing":           "顯示 %d / 共 %d 筆",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d 個引擎沒有回應",
	"results.unavailable_one":   "%d 個引擎沒有回應",
	"results.unavailable_title": "這些引擎沒有回應",
	"results.answer":            "答案",
	"results.none":              "沒有結果。",
	"results.none_hint":         "請試試別的說法、別的分類，或減少篩選條件。",
	"results.did_you_mean":      "您是不是要搜尋 %s？",
	"results.pagination":        "分頁",
	"results.previous":          "上一頁",
	"results.next":              "下一頁",
	"results.page":              "第 %d 頁",

	// Sidebar headings.
	"sidebar.time_range":  "時間範圍",
	"sidebar.safe_search": "安全搜尋",
	"sidebar.language":    "語言",
	"sidebar.engines":     "引擎 (%d)",
	"sidebar.timings":     "耗時",

	// Time range filter.
	"time_range.any":   "不限時間",
	"time_range.day":   "過去一天",
	"time_range.week":  "過去一週",
	"time_range.month": "過去一個月",
	"time_range.year":  "過去一年",

	// Safe search filter.
	"safe_search.off":      "關閉",
	"safe_search.moderate": "適中",
	"safe_search.strict":   "嚴格",

	// Language picker.
	"language.default":          "預設",
	"language.any":              "任何語言",
	"language.instance_default": "執行個體預設值",

	// Theme.
	"preferences.theme": "主題",
	"theme.auto":        "跟隨系統",
	"theme.light":       "淺色",
	"theme.dark":        "深色",

	// Preferences form.
	"preferences.intro":            "僅儲存在這台裝置上經過簽章的 Cookie 中。不會傳送任何資訊到我們控制的伺服器，也沒有帳號。",
	"preferences.saved":            "偏好設定已儲存。",
	"preferences.save":             "儲存偏好設定",
	"preferences.reset":            "還原預設值",
	"preferences.back":             "返回搜尋",
	"preferences.default_category": "預設分類",
	"preferences.form_method":      "搜尋表單方法",
	"preferences.method_get":       "GET — 可分享的網址",
	"preferences.method_post":      "POST — 讓查詢不出現在網址與日誌中",
	"preferences.cookie_note":      "此執行個體上的 Cookie：%s —— 我們只設定這一個。它經過 HMAC 簽章，因此修改它只會使其失效，而不會變更您的設定。",

	// About page.
	"about.title":            "關於",
	"about.intro":            "一個後設搜尋引擎：一次查詢，多個引擎，一份合併並重新排序的答案。沒有帳號，沒有個人檔案，沒有廣告。",
	"about.version":          "版本",
	"about.build":            "建置",
	"about.uptime":           "運作時間",
	"about.licence":          "授權條款",
	"about.formats":          "輸出格式",
	"about.engines_summary":  "已內建 %d 個，已啟用 %d 個",
	"about.privacy_heading":  "它如何處理您的查詢",
	"about.privacy_routing":  "只會傳送給提供所要求分類的引擎——不會傳到其他地方。",
	"about.privacy_memory":   "不會寫入磁碟；每個引擎的計數器保存在記憶體中，重新啟動後歸零。",
	"about.privacy_cookie":   "除非您儲存偏好設定，否則不會設定任何 Cookie，而該 Cookie 經過簽章。",
	"about.privacy_tracking": "結果連結在顯示前會清除追蹤參數。",
	"about.by_category":      "依分類列出的引擎",
	"about.col_category":     "分類",
	"about.credits":          "致謝",
	"about.credits_text":     "一個受 SearXNG（AGPL-3.0-or-later）啟發的獨立 Go 實作。引擎的請求與解析知識移植自該專案；Go 實作則為原創。此執行個體以相同授權條款散布。",

	// Footer links.
	"footer.preferences": "偏好設定",
	"footer.about":       "關於",
	"footer.config":      "設定",
	"footer.stats":       "統計",
	"footer.search":      "搜尋",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}
