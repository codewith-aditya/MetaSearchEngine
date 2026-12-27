package i18n

// This file is data only: a third set of UI catalogues (lv, ml, ms, nb, oc, pa,
// pap, ro, si, sk). None of them is in localeNames yet, so registering one
// means adding its code there and its plural, number and date entry wherever
// the other locales declare theirs.
//
// Every catalogue below carries the same 79 keys as englishCatalogue, in the
// same order, and translates the value only: fmt verbs, product names and the
// output-format labels (JSON, CSV, RSS, opensearch) stay as they are.

var latvianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Meklēt",
	"common.home":        "Sākums",
	"common.preferences": "Iestatījumi",
	"common.categories":  "Kategorijas",
	"common.engines":     "Meklētāji",

	// Home page.
	"index.placeholder":  "Meklējiet tīmeklī bez izsekošanas",
	"index.tagline":      "Meklējiet tīmeklī.",
	"index.tagline_note": "Bez profila, bez izsekošanas, bez reklāmām.",
	"index.stats":        "%d meklētāji · %d kategorijas · izvade JSON, CSV un RSS",

	// Results.
	"results.count":             "%d rezultāti",
	"results.count_one":         "%d rezultāts",
	"results.showing":           "rāda %d no %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d meklētāji nav pieejami",
	"results.unavailable_one":   "%d meklētājs nav pieejams",
	"results.unavailable_title": "Šie meklētāji neatbildēja",
	"results.answer":            "Atbilde",
	"results.none":              "Nav rezultātu.",
	"results.none_hint":         "Izmēģiniet citu formulējumu, citu kategoriju vai mazāk filtru.",
	"results.did_you_mean":      "Vai domājāt %s?",
	"results.pagination":        "Lappušu navigācija",
	"results.previous":          "Iepriekšējā",
	"results.next":              "Nākamā",
	"results.page":              "Lapa %d",

	// Sidebar headings.
	"sidebar.time_range":  "Laika posms",
	"sidebar.safe_search": "Drošā meklēšana",
	"sidebar.language":    "Valoda",
	"sidebar.engines":     "Meklētāji (%d)",
	"sidebar.timings":     "Atbildes laiki",

	// Time range filter.
	"time_range.any":   "Jebkurš laiks",
	"time_range.day":   "Pēdējā diena",
	"time_range.week":  "Pēdējā nedēļa",
	"time_range.month": "Pēdējais mēnesis",
	"time_range.year":  "Pēdējais gads",

	// Safe search filter.
	"safe_search.off":      "Izslēgta",
	"safe_search.moderate": "Mērena",
	"safe_search.strict":   "Stingra",

	// Language picker.
	"language.default":          "Noklusējums",
	"language.any":              "Jebkura valoda",
	"language.instance_default": "Instances noklusējums",

	// Theme.
	"preferences.theme": "Tēma",
	"theme.auto":        "Kā sistēmā",
	"theme.light":       "Gaišs",
	"theme.dark":        "Tumšs",

	// Preferences form.
	"preferences.intro":            "Glabājas tikai šajā ierīcē, parakstītā sīkdatnē. Nekas netiek sūtīts uz mūsu kontrolētu serveri, un konta nav.",
	"preferences.saved":            "Iestatījumi saglabāti.",
	"preferences.save":             "Saglabāt iestatījumus",
	"preferences.reset":            "Atjaunot noklusējuma vērtības",
	"preferences.back":             "Atpakaļ uz meklēšanu",
	"preferences.default_category": "Noklusējuma kategorija",
	"preferences.form_method":      "Meklēšanas veidlapas metode",
	"preferences.method_get":       "GET — koplietojami URL",
	"preferences.method_post":      "POST — patur vaicājumus ārpus URL un žurnāliem",
	"preferences.cookie_note":      "Sīkdatnes šajā instancē: %s — vienīgā, ko iestatām. Tā ir parakstīta ar HMAC, tāpēc tās labošana to anulē, nevis maina jūsu iestatījumus.",

	// About page.
	"about.title":            "Par projektu",
	"about.intro":            "Metameklētājs: viens vaicājums, daudzi meklētāji, viena apvienota un pārkārtota atbilde. Bez konta, bez profila, bez reklāmām.",
	"about.version":          "Versija",
	"about.build":            "Būvējums",
	"about.uptime":           "Darbības laiks",
	"about.licence":          "Licence",
	"about.formats":          "Izvades formāti",
	"about.engines_summary":  "%d iekļauti, %d iespējoti",
	"about.privacy_heading":  "Ko tas dara ar jūsu vaicājumu",
	"about.privacy_routing":  "Tas tiek nosūtīts tikai tiem meklētājiem, kas apkalpo pieprasīto kategoriju — nekur citur.",
	"about.privacy_memory":   "Nekas netiek rakstīts diskā; katra meklētāja skaitītāji glabājas atmiņā un tiek atiestatīti pēc pārstartēšanas.",
	"about.privacy_cookie":   "Sīkdatne netiek iestatīta, ja vien jūs nesaglabājat iestatījumus, un šī sīkdatne ir parakstīta.",
	"about.privacy_tracking": "Rezultātu saites pirms rādīšanas tiek attīrītas no izsekošanas parametriem.",
	"about.by_category":      "Meklētāji pēc kategorijas",
	"about.col_category":     "Kategorija",
	"about.credits":          "Pateicības",
	"about.credits_text":     "Neatkarīga Go implementācija, iedvesmota no SearXNG (AGPL-3.0-or-later). Zināšanas par meklētāju pieprasījumiem un parsēšanu pārņemtas no tās; Go implementācija ir oriģināla. Šī instance tiek izplatīta ar to pašu licenci.",

	// Footer links.
	"footer.preferences": "iestatījumi",
	"footer.about":       "par",
	"footer.config":      "konfigurācija",
	"footer.stats":       "statistika",
	"footer.search":      "meklēt",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var malayalamCatalogue = catalogue{
	// Shared words.
	"common.search":      "തിരയുക",
	"common.home":        "ഹോം",
	"common.preferences": "മുൻഗണനകൾ",
	"common.categories":  "വിഭാഗങ്ങൾ",
	"common.engines":     "എൻജിനുകൾ",

	// Home page.
	"index.placeholder":  "ട്രാക്ക് ചെയ്യപ്പെടാതെ വെബിൽ തിരയുക",
	"index.tagline":      "വെബിൽ തിരയുക.",
	"index.tagline_note": "പ്രൊഫൈൽ ഇല്ല, ട്രാക്കിംഗ് ഇല്ല, പരസ്യങ്ങൾ ഇല്ല.",
	"index.stats":        "%d എൻജിനുകൾ · %d വിഭാഗങ്ങൾ · JSON, CSV, RSS ഔട്ട്പുട്ട്",

	// Results.
	"results.count":             "%d ഫലങ്ങൾ",
	"results.count_one":         "%d ഫലം",
	"results.showing":           "%d-ൽ %d കാണിക്കുന്നു",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d എൻജിനുകൾ ലഭ്യമല്ല",
	"results.unavailable_one":   "%d എൻജിൻ ലഭ്യമല്ല",
	"results.unavailable_title": "ഈ എൻജിനുകൾ മറുപടി നൽകിയില്ല",
	"results.answer":            "ഉത്തരം",
	"results.none":              "ഫലങ്ങളില്ല.",
	"results.none_hint":         "മറ്റൊരു പദപ്രയോഗം, മറ്റൊരു വിഭാഗം അല്ലെങ്കിൽ കുറച്ച് ഫിൽട്ടറുകൾ പരീക്ഷിക്കുക.",
	"results.did_you_mean":      "നിങ്ങൾ %s എന്നാണോ ഉദ്ദേശിച്ചത്?",
	"results.pagination":        "പേജിനേഷൻ",
	"results.previous":          "മുൻപത്തെ",
	"results.next":              "അടുത്തത്",
	"results.page":              "പേജ് %d",

	// Sidebar headings.
	"sidebar.time_range":  "സമയ പരിധി",
	"sidebar.safe_search": "സുരക്ഷിത തിരയൽ",
	"sidebar.language":    "ഭാഷ",
	"sidebar.engines":     "എൻജിനുകൾ (%d)",
	"sidebar.timings":     "സമയങ്ങൾ",

	// Time range filter.
	"time_range.any":   "ഏത് സമയവും",
	"time_range.day":   "കഴിഞ്ഞ ദിവസം",
	"time_range.week":  "കഴിഞ്ഞ ആഴ്ച",
	"time_range.month": "കഴിഞ്ഞ മാസം",
	"time_range.year":  "കഴിഞ്ഞ വർഷം",

	// Safe search filter.
	"safe_search.off":      "ഓഫ്",
	"safe_search.moderate": "മിതം",
	"safe_search.strict":   "കർശനം",

	// Language picker.
	"language.default":          "സ്ഥിരസ്ഥിതി",
	"language.any":              "ഏത് ഭാഷയും",
	"language.instance_default": "ഇൻസ്റ്റൻസ് സ്ഥിരസ്ഥിതി",

	// Theme.
	"preferences.theme": "തീം",
	"theme.auto":        "സിസ്റ്റത്തിന് അനുസരിച്ച്",
	"theme.light":       "ലൈറ്റ്",
	"theme.dark":        "ഡാർക്ക്",

	// Preferences form.
	"preferences.intro":            "ഈ ഉപകരണത്തിൽ മാത്രം, ഒപ്പിട്ട ഒരു കുക്കിയിൽ സൂക്ഷിക്കുന്നു. ഞങ്ങൾ നിയന്ത്രിക്കുന്ന സെർവറിലേക്ക് ഒന്നും അയക്കുന്നില്ല, അക്കൗണ്ട് ഇല്ല.",
	"preferences.saved":            "മുൻഗണനകൾ സംരക്ഷിച്ചു.",
	"preferences.save":             "മുൻഗണനകൾ സംരക്ഷിക്കുക",
	"preferences.reset":            "സ്ഥിരസ്ഥിതിയിലേക്ക് പുനഃസജ്ജമാക്കുക",
	"preferences.back":             "തിരയലിലേക്ക് മടങ്ങുക",
	"preferences.default_category": "സ്ഥിരസ്ഥിതി വിഭാഗം",
	"preferences.form_method":      "തിരയൽ ഫോം രീതി",
	"preferences.method_get":       "GET — പങ്കിടാവുന്ന URL",
	"preferences.method_post":      "POST — അന്വേഷണങ്ങൾ URL-കളിലും ലോഗുകളിലും എത്തുന്നില്ല",
	"preferences.cookie_note":      "ഈ ഇൻസ്റ്റൻസിലെ കുക്കികൾ: %s — ഞങ്ങൾ സജ്ജീകരിക്കുന്ന ഒന്നേയുള്ളൂ. ഇത് HMAC ഉപയോഗിച്ച് ഒപ്പിട്ടതാണ്, അതിനാൽ ഇത് തിരുത്തുന്നത് ക്രമീകരണങ്ങൾ മാറ്റാതെ അസാധുവാക്കും.",

	// About page.
	"about.title":            "കുറിച്ച്",
	"about.intro":            "ഒരു മെറ്റാസെർച്ച് എൻജിൻ: ഒരു അന്വേഷണം, പല എൻജിനുകൾ, ഒരു ലയിപ്പിച്ച് പുനഃക്രമീകരിച്ച മറുപടി. അക്കൗണ്ട് ഇല്ല, പ്രൊഫൈൽ ഇല്ല, പരസ്യങ്ങൾ ഇല്ല.",
	"about.version":          "പതിപ്പ്",
	"about.build":            "ബിൽഡ്",
	"about.uptime":           "പ്രവർത്തന സമയം",
	"about.licence":          "ലൈസൻസ്",
	"about.formats":          "ഔട്ട്പുട്ട് ഫോർമാറ്റുകൾ",
	"about.engines_summary":  "%d ഉൾപ്പെടുത്തിയവ, %d പ്രവർത്തനക്ഷമമായവ",
	"about.privacy_heading":  "നിങ്ങളുടെ അന്വേഷണത്തിൽ ഇത് എന്ത് ചെയ്യുന്നു",
	"about.privacy_routing":  "അഭ്യർത്ഥിച്ച വിഭാഗം നൽകുന്ന എൻജിനുകൾക്ക് മാത്രമാണ് ഇത് അയക്കുന്നത് — മറ്റൊന്നില്ല.",
	"about.privacy_memory":   "ഡിസ്കിൽ ഒന്നും എഴുതുന്നില്ല; ഓരോ എൻജിനിന്റെയും കൗണ്ടറുകൾ മെമ്മറിയിൽ നിൽക്കുന്നു, പുനരാരംഭിക്കുമ്പോൾ പൂജ്യമാകും.",
	"about.privacy_cookie":   "നിങ്ങൾ മുൻഗണനകൾ സംരക്ഷിച്ചില്ലെങ്കിൽ കുക്കി സജ്ജീകരിക്കുന്നില്ല, ആ കുക്കി ഒപ്പിട്ടതാണ്.",
	"about.privacy_tracking": "ഫലങ്ങളിലെ ലിങ്കുകൾ കാണിക്കുന്നതിന് മുൻപ് ട്രാക്കിംഗ് പാരാമീറ്ററുകൾ നീക്കം ചെയ്യുന്നു.",
	"about.by_category":      "വിഭാഗം അനുസരിച്ച് എൻജിനുകൾ",
	"about.col_category":     "വിഭാഗം",
	"about.credits":          "കടപ്പാടുകൾ",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) പ്രചോദനമായ ഒരു സ്വതന്ത്ര Go നിർവഹണം. എൻജിൻ അഭ്യർത്ഥനയും പാഴ്സിംഗ് അറിവും അതിൽ നിന്ന് പോർട്ട് ചെയ്തതാണ്; Go നിർവഹണം സ്വതന്ത്രമാണ്. ഈ ഇൻസ്റ്റൻസ് അതേ അനുമതിയിൽ വിതരണം ചെയ്യുന്നു.",

	// Footer links.
	"footer.preferences": "മുൻഗണനകൾ",
	"footer.about":       "കുറിച്ച്",
	"footer.config":      "കോൺഫിഗ്",
	"footer.stats":       "സ്ഥിതിവിവരം",
	"footer.search":      "തിരയൽ",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var malayCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cari",
	"common.home":        "Laman utama",
	"common.preferences": "Keutamaan",
	"common.categories":  "Kategori",
	"common.engines":     "Enjin",

	// Home page.
	"index.placeholder":  "Cari di web tanpa dipantau",
	"index.tagline":      "Cari di web.",
	"index.tagline_note": "Tiada profil, tiada penjejakan, tiada iklan.",
	"index.stats":        "%d enjin · %d kategori · output JSON, CSV dan RSS",

	// Results.
	"results.count":             "%d hasil",
	"results.count_one":         "%d hasil",
	"results.showing":           "menunjukkan %d daripada %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d enjin tidak tersedia",
	"results.unavailable_one":   "%d enjin tidak tersedia",
	"results.unavailable_title": "Enjin ini tidak menjawab",
	"results.answer":            "Jawapan",
	"results.none":              "Tiada hasil.",
	"results.none_hint":         "Cuba perkataan lain, kategori lain atau lebih sedikit penapis.",
	"results.did_you_mean":      "Adakah anda maksudkan %s?",
	"results.pagination":        "Penomboran halaman",
	"results.previous":          "Sebelum",
	"results.next":              "Seterusnya",
	"results.page":              "Halaman %d",

	// Sidebar headings.
	"sidebar.time_range":  "Julat masa",
	"sidebar.safe_search": "Carian selamat",
	"sidebar.language":    "Bahasa",
	"sidebar.engines":     "Enjin (%d)",
	"sidebar.timings":     "Masa tindak balas",

	// Time range filter.
	"time_range.any":   "Bila-bila masa",
	"time_range.day":   "Hari lalu",
	"time_range.week":  "Minggu lalu",
	"time_range.month": "Bulan lalu",
	"time_range.year":  "Tahun lalu",

	// Safe search filter.
	"safe_search.off":      "Mati",
	"safe_search.moderate": "Sederhana",
	"safe_search.strict":   "Ketat",

	// Language picker.
	"language.default":          "Lalai",
	"language.any":              "Mana-mana bahasa",
	"language.instance_default": "Lalai instans",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Ikut sistem",
	"theme.light":       "Cerah",
	"theme.dark":        "Gelap",

	// Preferences form.
	"preferences.intro":            "Hanya disimpan pada peranti ini, dalam kuki bertandatangan. Tiada apa dihantar ke pelayan yang kami kawal, dan tiada akaun.",
	"preferences.saved":            "Keutamaan disimpan.",
	"preferences.save":             "Simpan keutamaan",
	"preferences.reset":            "Set semula kepada lalai",
	"preferences.back":             "Kembali ke carian",
	"preferences.default_category": "Kategori lalai",
	"preferences.form_method":      "Kaedah borang carian",
	"preferences.method_get":       "GET — URL boleh dikongsi",
	"preferences.method_post":      "POST — menyimpan pertanyaan daripada URL dan log",
	"preferences.cookie_note":      "Kuki pada instans ini: %s — satu-satunya yang kami tetapkan. Ia ditandatangani HMAC, jadi mengeditnya membatalkannya dan bukan menukar tetapan anda.",

	// About page.
	"about.title":            "Perihal",
	"about.intro":            "Enjin carian meta: satu pertanyaan, banyak enjin, satu jawapan yang digabung dan disusun semula. Tiada akaun, tiada profil, tiada iklan.",
	"about.version":          "Versi",
	"about.build":            "Binaan",
	"about.uptime":           "Masa aktif",
	"about.licence":          "Lesen",
	"about.formats":          "Format output",
	"about.engines_summary":  "%d disertakan, %d diaktifkan",
	"about.privacy_heading":  "Apa yang dilakukannya dengan pertanyaan anda",
	"about.privacy_routing":  "Ia dihantar kepada enjin yang menyediakan kategori yang diminta — tiada tempat lain.",
	"about.privacy_memory":   "Tiada apa ditulis ke cakera; pembilang setiap enjin berada dalam memori dan ditetap semula apabila dimulakan semula.",
	"about.privacy_cookie":   "Tiada kuki ditetapkan melainkan anda menyimpan keutamaan, dan kuki itu ditandatangani.",
	"about.privacy_tracking": "Pautan hasil dibersihkan daripada parameter penjejakan sebelum dipaparkan.",
	"about.by_category":      "Enjin mengikut kategori",
	"about.col_category":     "Kategori",
	"about.credits":          "Penghargaan",
	"about.credits_text":     "Pelaksanaan Go bebas yang diilhamkan oleh SearXNG (AGPL-3.0-or-later). Pengetahuan permintaan dan penghuraian enjin telah dipindahkan dari situ; pelaksanaan Go ini asli. Instans ini diedarkan di bawah lesen yang sama.",

	// Footer links.
	"footer.preferences": "keutamaan",
	"footer.about":       "perihal",
	"footer.config":      "konfigurasi",
	"footer.stats":       "statistik",
	"footer.search":      "carian",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var norwegianBokmalCatalogue = catalogue{
	// Shared words.
	"common.search":      "Søk",
	"common.home":        "Hjem",
	"common.preferences": "Innstillinger",
	"common.categories":  "Kategorier",
	"common.engines":     "Motorer",

	// Home page.
	"index.placeholder":  "Søk på nettet uten å bli sporet",
	"index.tagline":      "Søk på nettet.",
	"index.tagline_note": "Ingen profil, ingen sporing, ingen annonser.",
	"index.stats":        "%d motorer · %d kategorier · utdata i JSON, CSV og RSS",

	// Results.
	"results.count":             "%d resultater",
	"results.count_one":         "%d resultat",
	"results.showing":           "viser %d av %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motorer utilgjengelige",
	"results.unavailable_one":   "%d motor utilgjengelig",
	"results.unavailable_title": "Disse motorene svarte ikke",
	"results.answer":            "Svar",
	"results.none":              "Ingen resultater.",
	"results.none_hint":         "Prøv en annen formulering, en annen kategori eller færre filtre.",
	"results.did_you_mean":      "Mente du %s?",
	"results.pagination":        "Sidenavigering",
	"results.previous":          "Forrige",
	"results.next":              "Neste",
	"results.page":              "Side %d",

	// Sidebar headings.
	"sidebar.time_range":  "Tidsrom",
	"sidebar.safe_search": "Trygt søk",
	"sidebar.language":    "Språk",
	"sidebar.engines":     "Motorer (%d)",
	"sidebar.timings":     "Svartider",

	// Time range filter.
	"time_range.any":   "Når som helst",
	"time_range.day":   "Siste døgn",
	"time_range.week":  "Siste uke",
	"time_range.month": "Siste måned",
	"time_range.year":  "Siste år",

	// Safe search filter.
	"safe_search.off":      "Av",
	"safe_search.moderate": "Moderat",
	"safe_search.strict":   "Strengt",

	// Language picker.
	"language.default":          "Standard",
	"language.any":              "Alle språk",
	"language.instance_default": "Forekomstens standard",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Følg systemet",
	"theme.light":       "Lyst",
	"theme.dark":        "Mørkt",

	// Preferences form.
	"preferences.intro":            "Lagres bare på denne enheten, i en signert informasjonskapsel. Ingenting sendes til en server vi kontrollerer, og det finnes ingen konto.",
	"preferences.saved":            "Innstillingene er lagret.",
	"preferences.save":             "Lagre innstillinger",
	"preferences.reset":            "Tilbakestill til standard",
	"preferences.back":             "Tilbake til søk",
	"preferences.default_category": "Standardkategori",
	"preferences.form_method":      "Metode for søkeskjemaet",
	"preferences.method_get":       "GET — delbare URL-er",
	"preferences.method_post":      "POST — holder søk unna URL-er og logger",
	"preferences.cookie_note":      "Informasjonskapsler på denne forekomsten: %s — den eneste vi setter. Den er HMAC-signert, så redigering gjør den ugyldig i stedet for å endre innstillingene dine.",

	// About page.
	"about.title":            "Om",
	"about.intro":            "En mettasøkemotor: én forespørsel, mange motorer, ett sammenslått og nyvurdert svar. Ingen konto, ingen profil, ingen reklame.",
	"about.version":          "Versjon",
	"about.build":            "Bygg",
	"about.uptime":           "Oppetid",
	"about.licence":          "Lisens",
	"about.formats":          "Utdataformater",
	"about.engines_summary":  "%d innebygd, %d aktivert",
	"about.privacy_heading":  "Hva den gjør med forespørselen din",
	"about.privacy_routing":  "Den sendes bare til motorene som betjener den forespurte kategorien — ingenting annet.",
	"about.privacy_memory":   "Ingenting skrives til disk; tellere per motor ligger i minnet og nullstilles ved omstart.",
	"about.privacy_cookie":   "Ingen informasjonskapsel settes med mindre du lagrer innstillinger, og den kapselen er signert.",
	"about.privacy_tracking": "Resultatlenker renses for sporingsparametere før de vises.",
	"about.by_category":      "Motorer etter kategori",
	"about.col_category":     "Kategori",
	"about.credits":          "Kreditering",
	"about.credits_text":     "En uavhengig Go-implementasjon inspirert av SearXNG (AGPL-3.0-or-later). Kunnskap om motorenes forespørsler og parsing er portert derfra; Go-implementasjonen er original. Denne forekomsten distribueres under samme lisens.",

	// Footer links.
	"footer.preferences": "innstillinger",
	"footer.about":       "om",
	"footer.config":      "konfigurasjon",
	"footer.stats":       "statistikk",
	"footer.search":      "søk",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var occitanCatalogue = catalogue{
	// Shared words.
	"common.search":      "Recercar",
	"common.home":        "Acuèlh",
	"common.preferences": "Preferéncias",
	"common.categories":  "Categorias",
	"common.engines":     "Motors",

	// Home page.
	"index.placeholder":  "Recercatz sul web sens èsser seguit",
	"index.tagline":      "Recercatz sul web.",
	"index.tagline_note": "Cap de perfil, cap de seguiment, cap de publicitat.",
	"index.stats":        "%d motors · %d categorias · sortida JSON, CSV e RSS",

	// Results.
	"results.count":             "%d resultats",
	"results.count_one":         "%d resultat",
	"results.showing":           "afichats %d sus %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motors indisponibles",
	"results.unavailable_one":   "%d motor indisponible",
	"results.unavailable_title": "Aquestes motors an pas respondut",
	"results.answer":            "Responsa",
	"results.none":              "Cap de resultat.",
	"results.none_hint":         "Ensajatz una autra formulacion, una autra categoria o mens de filtres.",
	"results.did_you_mean":      "Voliatz dire %s ?",
	"results.pagination":        "Paginacion",
	"results.previous":          "Precedent",
	"results.next":              "Seguent",
	"results.page":              "Pagina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Periòde",
	"sidebar.safe_search": "Recèrca segura",
	"sidebar.language":    "Lenga",
	"sidebar.engines":     "Motors (%d)",
	"sidebar.timings":     "Temps de responsa",

	// Time range filter.
	"time_range.any":   "A tot moment",
	"time_range.day":   "Darrièr jorn",
	"time_range.week":  "Darrièra setmana",
	"time_range.month": "Darrièr mes",
	"time_range.year":  "Darrièra annada",

	// Safe search filter.
	"safe_search.off":      "Desactivada",
	"safe_search.moderate": "Moderada",
	"safe_search.strict":   "Estricta",

	// Language picker.
	"language.default":          "Per defaut",
	"language.any":              "Tota lenga",
	"language.instance_default": "Valor per defaut de l'instància",

	// Theme.
	"preferences.theme": "Tèma",
	"theme.auto":        "Seguir lo sistèma",
	"theme.light":       "Clar",
	"theme.dark":        "Escur",

	// Preferences form.
	"preferences.intro":            "Servat sonque sus aqueste aparelh, dins un cookie signat. Ren es mandat a un servidor que contraròtlam, e i a pas de compte.",
	"preferences.saved":            "Preferéncias enregistradas.",
	"preferences.save":             "Enregistrar las preferéncias",
	"preferences.reset":            "Restablir los valors per defaut",
	"preferences.back":             "Tornar a la recèrca",
	"preferences.default_category": "Categoria per defaut",
	"preferences.form_method":      "Metòde del formulari de recèrca",
	"preferences.method_get":       "GET — URLs partejables",
	"preferences.method_post":      "POST — garda las requèstas fòra de las URLs e dels jornals",
	"preferences.cookie_note":      "Cookies sus aquesta instància : %s — lo sol que definissèm. Es signat amb HMAC, doncas lo modificar l'invalida en luòc de cambiar vòstres paramètres.",

	// About page.
	"about.title":            "A prepaus",
	"about.intro":            "Un metamotor de recèrca : una requèsta, fòrça motors, una sola responsa fusionada e reclassada. Pas de compte, pas de perfil, pas de publicitat.",
	"about.version":          "Version",
	"about.build":            "Compilacion",
	"about.uptime":           "Durada de foncionament",
	"about.licence":          "Licéncia",
	"about.formats":          "Formats de sortida",
	"about.engines_summary":  "%d integrats, %d activats",
	"about.privacy_heading":  "Çò que fa de vòstra requèsta",
	"about.privacy_routing":  "Es mandada als motors que servisson la categoria demandada — a ren mai.",
	"about.privacy_memory":   "Ren es escrich sul disc ; los comptadors per motor demòran en memòria e son remeses a zèro al reavi.",
	"about.privacy_cookie":   "Cap de cookie es definit levat que enregistretz de preferéncias, e aqueste cookie es signat.",
	"about.privacy_tracking": "Los ligams dels resultats son netejats dels paramètres de seguiment abans d'èsser afichats.",
	"about.by_category":      "Motors per categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Crèdits",
	"about.credits_text":     "Una implementacion independenta en Go, inspirada per SearXNG (AGPL-3.0-or-later). La coneissença de las requèstas e de l'analisi dels motors es estada portada d'aqui ; l'implementacion en Go es originala. Aquesta instància es distribuïda jos la meteissa licéncia.",

	// Footer links.
	"footer.preferences": "preferéncias",
	"footer.about":       "a prepaus",
	"footer.config":      "configuracion",
	"footer.stats":       "estadisticas",
	"footer.search":      "recèrca",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var punjabiCatalogue = catalogue{
	// Shared words.
	"common.search":      "ਖੋਜੋ",
	"common.home":        "ਮੁੱਖ ਪੰਨਾ",
	"common.preferences": "ਤਰਜੀਹਾਂ",
	"common.categories":  "ਸ਼੍ਰੇਣੀਆਂ",
	"common.engines":     "ਇੰਜਣ",

	// Home page.
	"index.placeholder":  "ਬਿਨਾਂ ਟਰੈਕ ਹੋਏ ਵੈੱਬ 'ਤੇ ਖੋਜੋ",
	"index.tagline":      "ਵੈੱਬ 'ਤੇ ਖੋਜੋ।",
	"index.tagline_note": "ਕੋਈ ਪ੍ਰੋਫ਼ਾਈਲ ਨਹੀਂ, ਕੋਈ ਟਰੈਕਿੰਗ ਨਹੀਂ, ਕੋਈ ਇਸ਼ਤਿਹਾਰ ਨਹੀਂ।",
	"index.stats":        "%d ਇੰਜਣ · %d ਸ਼੍ਰੇਣੀਆਂ · JSON, CSV ਅਤੇ RSS ਆਉਟਪੁੱਟ",

	// Results.
	"results.count":             "%d ਨਤੀਜੇ",
	"results.count_one":         "%d ਨਤੀਜਾ",
	"results.showing":           "%d ਵਿੱਚੋਂ %d ਦਿਖਾ ਰਹੇ ਹਾਂ",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d ਇੰਜਣ ਉਪਲਬਧ ਨਹੀਂ",
	"results.unavailable_one":   "%d ਇੰਜਣ ਉਪਲਬਧ ਨਹੀਂ",
	"results.unavailable_title": "ਇਹ ਇੰਜਣਾਂ ਨੇ ਜਵਾਬ ਨਹੀਂ ਦਿੱਤਾ",
	"results.answer":            "ਜਵਾਬ",
	"results.none":              "ਕੋਈ ਨਤੀਜਾ ਨਹੀਂ।",
	"results.none_hint":         "ਕੋਈ ਹੋਰ ਸ਼ਬਦ, ਹੋਰ ਸ਼੍ਰੇਣੀ ਜਾਂ ਘੱਟ ਫ਼ਿਲਟਰ ਅਜ਼ਮਾਓ।",
	"results.did_you_mean":      "ਕੀ ਤੁਸੀਂ %s ਦੀ ਭਾਲ ਕਰ ਰਹੇ ਸੀ?",
	"results.pagination":        "ਪੰਨਾ ਨੈਵੀਗੇਸ਼ਨ",
	"results.previous":          "ਪਿਛਲਾ",
	"results.next":              "ਅਗਲਾ",
	"results.page":              "ਪੰਨਾ %d",

	// Sidebar headings.
	"sidebar.time_range":  "ਸਮਾਂ ਰੇਂਜ",
	"sidebar.safe_search": "ਸੁਰੱਖਿਅਤ ਖੋਜ",
	"sidebar.language":    "ਭਾਸ਼ਾ",
	"sidebar.engines":     "ਇੰਜਣ (%d)",
	"sidebar.timings":     "ਸਮੇਂ",

	// Time range filter.
	"time_range.any":   "ਕੋਈ ਵੀ ਸਮਾਂ",
	"time_range.day":   "ਪਿਛਲਾ ਦਿਨ",
	"time_range.week":  "ਪਿਛਲਾ ਹਫ਼ਤਾ",
	"time_range.month": "ਪਿਛਲਾ ਮਹੀਨਾ",
	"time_range.year":  "ਪਿਛਲਾ ਸਾਲ",

	// Safe search filter.
	"safe_search.off":      "ਬੰਦ",
	"safe_search.moderate": "ਦਰਮਿਆਨਾ",
	"safe_search.strict":   "ਸਖ਼ਤ",

	// Language picker.
	"language.default":          "ਡਿਫ਼ਾਲਟ",
	"language.any":              "ਕੋਈ ਵੀ ਭਾਸ਼ਾ",
	"language.instance_default": "ਇੰਸਟੈਂਸ ਡਿਫ਼ਾਲਟ",

	// Theme.
	"preferences.theme": "ਥੀਮ",
	"theme.auto":        "ਸਿਸਟਮ ਅਨੁਸਾਰ",
	"theme.light":       "ਹਲਕਾ",
	"theme.dark":        "ਗੂੜ੍ਹਾ",

	// Preferences form.
	"preferences.intro":            "ਸਿਰਫ਼ ਇਸ ਡਿਵਾਈਸ 'ਤੇ, ਇੱਕ ਸਾਈਨ ਕੀਤੀ ਕੂਕੀ ਵਿੱਚ ਸੰਭਾਲਿਆ ਜਾਂਦਾ ਹੈ। ਸਾਡੇ ਕੰਟਰੋਲ ਵਾਲੇ ਸਰਵਰ 'ਤੇ ਕੁਝ ਨਹੀਂ ਭੇਜਿਆ ਜਾਂਦਾ, ਅਤੇ ਕੋਈ ਖਾਤਾ ਨਹੀਂ।",
	"preferences.saved":            "ਤਰਜੀਹਾਂ ਸੰਭਾਲੀਆਂ ਗਈਆਂ।",
	"preferences.save":             "ਤਰਜੀਹਾਂ ਸੰਭਾਲੋ",
	"preferences.reset":            "ਡਿਫ਼ਾਲਟ 'ਤੇ ਮੁੜ ਸੈੱਟ ਕਰੋ",
	"preferences.back":             "ਖੋਜ 'ਤੇ ਵਾਪਸ ਜਾਓ",
	"preferences.default_category": "ਡਿਫ਼ਾਲਟ ਸ਼੍ਰੇਣੀ",
	"preferences.form_method":      "ਖੋਜ ਫ਼ਾਰਮ ਢੰਗ",
	"preferences.method_get":       "GET — ਸਾਂਝੇ ਕਰਨ ਯੋਗ URL",
	"preferences.method_post":      "POST — ਕਿਊਰੀਆਂ URL ਅਤੇ ਲੌਗਾਂ ਤੋਂ ਬਾਹਰ ਰੱਖਦਾ ਹੈ",
	"preferences.cookie_note":      "ਇਸ ਇੰਸਟੈਂਸ 'ਤੇ ਕੂਕੀਆਂ: %s — ਸਿਰਫ਼ ਇਹੀ, ਜੋ ਅਸੀਂ ਸੈੱਟ ਕਰਦੇ ਹਾਂ। ਇਹ HMAC ਨਾਲ ਸਾਈਨ ਕੀਤੀ ਹੈ, ਇਸ ਲਈ ਇਸ ਨੂੰ ਸੰਪਾਦਿਤ ਕਰਨ ਨਾਲ ਤੁਹਾਡੀਆਂ ਸੈਟਿੰਗਾਂ ਬਦਲਣ ਦੀ ਥਾਂ ਇਹ ਅਮਾਨਯ ਹੋ ਜਾਂਦੀ ਹੈ।",

	// About page.
	"about.title":            "ਬਾਰੇ",
	"about.intro":            "ਇੱਕ ਮੈਟਾਸਰਚ ਇੰਜਣ: ਇੱਕ ਕਿਊਰੀ, ਕਈ ਇੰਜਣ, ਇੱਕ ਮਿਲਾਇਆ ਅਤੇ ਮੁੜ-ਕ੍ਰਮਬੱਧ ਜਵਾਬ। ਕੋਈ ਖਾਤਾ ਨਹੀਂ, ਕੋਈ ਪ੍ਰੋਫ਼ਾਈਲ ਨਹੀਂ, ਕੋਈ ਇਸ਼ਤਿਹਾਰ ਨਹੀਂ।",
	"about.version":          "ਸੰਸਕਰਣ",
	"about.build":            "ਬਿਲਡ",
	"about.uptime":           "ਚੱਲਣ ਦਾ ਸਮਾਂ",
	"about.licence":          "ਲਾਇਸੈਂਸ",
	"about.formats":          "ਆਉਟਪੁੱਟ ਫ਼ਾਰਮੈਟ",
	"about.engines_summary":  "%d ਸ਼ਾਮਲ, %d ਸਮਰੱਥ",
	"about.privacy_heading":  "ਇਹ ਤੁਹਾਡੀ ਕਿਊਰੀ ਨਾਲ ਕੀ ਕਰਦਾ ਹੈ",
	"about.privacy_routing":  "ਇਹ ਸਿਰਫ਼ ਉਹਨਾਂ ਇੰਜਣਾਂ ਨੂੰ ਭੇਜੀ ਜਾਂਦੀ ਹੈ ਜੋ ਬੇਨਤੀ ਕੀਤੀ ਸ਼੍ਰੇਣੀ ਪੇਸ਼ ਕਰਦੇ ਹਨ — ਹੋਰ ਕਿਤੇ ਨਹੀਂ।",
	"about.privacy_memory":   "ਡਿਸਕ 'ਤੇ ਕੁਝ ਨਹੀਂ ਲਿਖਿਆ ਜਾਂਦਾ; ਪ੍ਰਤੀ-ਇੰਜਣ ਗਿਣਤੀਆਂ ਮੈਮੋਰੀ ਵਿੱਚ ਰਹਿੰਦੀਆਂ ਹਨ ਅਤੇ ਦੁਬਾਰਾ ਸ਼ੁਰੂ ਹੋਣ 'ਤੇ ਰੀਸੈੱਟ ਹੁੰਦੀਆਂ ਹਨ।",
	"about.privacy_cookie":   "ਜਦੋਂ ਤੱਕ ਤੁਸੀਂ ਤਰਜੀਹਾਂ ਸੰਭਾਲਦੇ ਨਹੀਂ, ਕੋਈ ਕੂਕੀ ਸੈੱਟ ਨਹੀਂ ਹੁੰਦੀ, ਅਤੇ ਉਹ ਕੂਕੀ ਸਾਈਨ ਕੀਤੀ ਹੁੰਦੀ ਹੈ।",
	"about.privacy_tracking": "ਨਤੀਜਿਆਂ ਦੇ ਲਿੰਕ ਦਿਖਾਉਣ ਤੋਂ ਪਹਿਲਾਂ ਟਰੈਕਿੰਗ ਪੈਰਾਮੀਟਰਾਂ ਤੋਂ ਸਾਫ਼ ਕੀਤੇ ਜਾਂਦੇ ਹਨ।",
	"about.by_category":      "ਸ਼੍ਰੇਣੀ ਅਨੁਸਾਰ ਇੰਜਣ",
	"about.col_category":     "ਸ਼੍ਰੇਣੀ",
	"about.credits":          "ਸਿਹਰਾ",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) ਤੋਂ ਪ੍ਰੇਰਿਤ ਇੱਕ ਸੁਤੰਤਰ Go ਲਾਗੂਕਰਨ। ਇੰਜਣ ਬੇਨਤੀ ਅਤੇ ਪਾਰਸਿੰਗ ਦਾ ਗਿਆਨ ਉੱਥੋਂ ਲਿਆ ਗਿਆ ਹੈ; Go ਲਾਗੂਕਰਨ ਮੌਲਿਕ ਹੈ। ਇਹ ਇੰਸਟੈਂਸ ਉਸੇ ਲਾਇਸੈਂਸ ਹੇਠ ਵੰਡਿਆ ਜਾਂਦਾ ਹੈ।",

	// Footer links.
	"footer.preferences": "ਤਰਜੀਹਾਂ",
	"footer.about":       "ਬਾਰੇ",
	"footer.config":      "ਕੌਂਫਿਗ",
	"footer.stats":       "ਅੰਕੜੇ",
	"footer.search":      "ਖੋਜ",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var papiamentoCatalogue = catalogue{
	// Shared words.
	"common.search":      "Buska",
	"common.home":        "Inisio",
	"common.preferences": "Preferensia",
	"common.categories":  "Kategoria",
	"common.engines":     "Motornan",

	// Home page.
	"index.placeholder":  "Buska riba web sin wòrdu rastriá",
	"index.tagline":      "Buska riba web.",
	"index.tagline_note": "Sin perfil, sin rastriamentu, sin anunsio.",
	"index.stats":        "%d motornan · %d kategoria · salida JSON, CSV i RSS",

	// Results.
	"results.count":             "%d resultado",
	"results.count_one":         "%d resultado",
	"results.showing":           "mustrando %d di %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motornan no disponibel",
	"results.unavailable_one":   "%d motor no disponibel",
	"results.unavailable_title": "E motornan aki no a kontestá",
	"results.answer":            "Respuesta",
	"results.none":              "No tin resultado.",
	"results.none_hint":         "Purba otro palabra, otro kategoria of ménos filtrá.",
	"results.did_you_mean":      "Bo a ke men %s?",
	"results.pagination":        "Paginashon",
	"results.previous":          "Anterior",
	"results.next":              "Siguiente",
	"results.page":              "Página %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervalo di tempu",
	"sidebar.safe_search": "Buskeda sigur",
	"sidebar.language":    "Idioma",
	"sidebar.engines":     "Motornan (%d)",
	"sidebar.timings":     "Tempunan di kontesta",

	// Time range filter.
	"time_range.any":   "Kualke tempu",
	"time_range.day":   "Último dia",
	"time_range.week":  "Último siman",
	"time_range.month": "Último luna",
	"time_range.year":  "Último aña",

	// Safe search filter.
	"safe_search.off":      "Desaktivá",
	"safe_search.moderate": "Moderá",
	"safe_search.strict":   "Estrikto",

	// Language picker.
	"language.default":          "Predefiní",
	"language.any":              "Kualke idioma",
	"language.instance_default": "Predefiní di instansha",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Sigué sistema",
	"theme.light":       "Kla",
	"theme.dark":        "Skon",

	// Preferences form.
	"preferences.intro":            "Ta wòrdu wardá solamente riba e aparato aki, den un cookie firmá. Nada ta wòrdu mandá na un servidor ku nos ta kontrolá, i no tin kuenta.",
	"preferences.saved":            "Preferensia wardá.",
	"preferences.save":             "Wardá preferensia",
	"preferences.reset":            "Restablé default",
	"preferences.back":             "Bèk na buskeda",
	"preferences.default_category": "Kategoria predefiní",
	"preferences.form_method":      "Método di formulario di buskeda",
	"preferences.method_get":       "GET — URL kompartibel",
	"preferences.method_post":      "POST — ta tene konsultanan pafó di URL i log",
	"preferences.cookie_note":      "Cookies riba e instansha aki: %s — esun so ku nos ta pone. E ta firmá ku HMAC, p'esei si bo edit'é e ta bira inválido en bes di kambia bo ahustenan.",

	// About page.
	"about.title":            "Tokante",
	"about.intro":            "Un motor di metabuskeda: un konsulta, hopi motor, un kontesta mesklá i reordená. Sin kuenta, sin perfil, sin anunsio.",
	"about.version":          "Vershon",
	"about.build":            "Kompilashon",
	"about.uptime":           "Tempu aktivo",
	"about.licence":          "Lisensia",
	"about.formats":          "Formato di salida",
	"about.engines_summary":  "%d inkluí, %d aktivá",
	"about.privacy_heading":  "Kiko e ta hasi ku bo konsulta",
	"about.privacy_routing":  "Ta wòrdu mandá solamente na e motornan ku ta sirbi e kategoria pidi — i nada mas.",
	"about.privacy_memory":   "Nada ta wòrdu skirbí riba disk; e kontadónan pa motor ta keda na memoria i ta reset ora e sistema restarta.",
	"about.privacy_cookie":   "No ta pone ningun cookie a ménos ku bo warda preferensia, i e cookie ei ta firmá.",
	"about.privacy_tracking": "E ligaman di resultado ta wòrdu limpiá di parameternan di rastreo promé ku nan ta wòrdu mustrá.",
	"about.by_category":      "Motornan pa kategoria",
	"about.col_category":     "Kategoria",
	"about.credits":          "Kredito",
	"about.credits_text":     "Un implementashon independiente na Go, inspirá pa SearXNG (AGPL-3.0-or-later). Konosementu di e petishonan i e parsers di e motornan a wordo porta for di einan; e implementashon na Go ta original. E instansha aki ta wordo distribuí bou di e mesun lisensia.",

	// Footer links.
	"footer.preferences": "preferensia",
	"footer.about":       "tokante",
	"footer.config":      "konfigurashon",
	"footer.stats":       "estadístika",
	"footer.search":      "buskeda",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var romanianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Caută",
	"common.home":        "Acasă",
	"common.preferences": "Preferințe",
	"common.categories":  "Categorii",
	"common.engines":     "Motoare",

	// Home page.
	"index.placeholder":  "Caută pe web fără a fi urmărit",
	"index.tagline":      "Caută pe web.",
	"index.tagline_note": "Fără profil, fără urmărire, fără reclame.",
	"index.stats":        "%d motoare · %d categorii · ieșire JSON, CSV și RSS",

	// Results.
	"results.count":             "%d rezultate",
	"results.count_one":         "%d rezultat",
	"results.showing":           "se afișează %d din %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motoare indisponibile",
	"results.unavailable_one":   "%d motor indisponibil",
	"results.unavailable_title": "Aceste motoare nu au răspuns",
	"results.answer":            "Răspuns",
	"results.none":              "Niciun rezultat.",
	"results.none_hint":         "Încearcă altă formulare, altă categorie sau mai puține filtre.",
	"results.did_you_mean":      "Ai vrut să spui %s?",
	"results.pagination":        "Paginare",
	"results.previous":          "Anterior",
	"results.next":              "Următor",
	"results.page":              "Pagina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Interval de timp",
	"sidebar.safe_search": "Căutare sigură",
	"sidebar.language":    "Limbă",
	"sidebar.engines":     "Motoare (%d)",
	"sidebar.timings":     "Timp de răspuns",

	// Time range filter.
	"time_range.any":   "Oricând",
	"time_range.day":   "Ultima zi",
	"time_range.week":  "Ultima săptămână",
	"time_range.month": "Ultima lună",
	"time_range.year":  "Ultimul an",

	// Safe search filter.
	"safe_search.off":      "Oprit",
	"safe_search.moderate": "Moderat",
	"safe_search.strict":   "Strict",

	// Language picker.
	"language.default":          "Implicit",
	"language.any":              "Orice limbă",
	"language.instance_default": "Implicitul instanței",

	// Theme.
	"preferences.theme": "Temă",
	"theme.auto":        "Urmează sistemul",
	"theme.light":       "Luminoasă",
	"theme.dark":        "Întunecată",

	// Preferences form.
	"preferences.intro":            "Se păstrează doar pe acest dispozitiv, într-un cookie semnat. Nimic nu este trimis către un server pe care îl controlăm și nu există cont.",
	"preferences.saved":            "Preferințe salvate.",
	"preferences.save":             "Salvează preferințele",
	"preferences.reset":            "Revino la valorile implicite",
	"preferences.back":             "Înapoi la căutare",
	"preferences.default_category": "Categorie implicită",
	"preferences.form_method":      "Metoda formularului de căutare",
	"preferences.method_get":       "GET — URL-uri partajabile",
	"preferences.method_post":      "POST — ține interogările în afara URL-urilor și a jurnalelor",
	"preferences.cookie_note":      "Cookie-uri pe această instanță: %s — singurul pe care îl setăm. Este semnat cu HMAC, așa că editarea lui îl invalidează în loc să îți schimbe setările.",

	// About page.
	"about.title":            "Despre",
	"about.intro":            "Un metamotor de căutare: o interogare, multe motoare, un singur răspuns unificat și reordonat. Fără cont, fără profil, fără publicitate.",
	"about.version":          "Versiune",
	"about.build":            "Compilare",
	"about.uptime":           "Timp de funcționare",
	"about.licence":          "Licență",
	"about.formats":          "Formate de ieșire",
	"about.engines_summary":  "%d incluse, %d activate",
	"about.privacy_heading":  "Ce face cu interogarea ta",
	"about.privacy_routing":  "Este trimisă doar motoarelor care deservesc categoria cerută — nimic altceva.",
	"about.privacy_memory":   "Nimic nu este scris pe disc; contoarele pe motor stau în memorie și se resetează la repornire.",
	"about.privacy_cookie":   "Nu se setează niciun cookie decât dacă salvezi preferințe, iar acel cookie este semnat.",
	"about.privacy_tracking": "Linkurile rezultatelor sunt curățate de parametrii de urmărire înainte de a fi afișate.",
	"about.by_category":      "Motoare pe categorii",
	"about.col_category":     "Categorie",
	"about.credits":          "Credite",
	"about.credits_text":     "O implementare independentă în Go, inspirată de SearXNG (AGPL-3.0-or-later). Cunoștințele despre cererile și parsarea motoarelor au fost preluate de acolo; implementarea în Go este originală. Această instanță este distribuită sub aceeași licență.",

	// Footer links.
	"footer.preferences": "preferințe",
	"footer.about":       "despre",
	"footer.config":      "configurare",
	"footer.stats":       "statistici",
	"footer.search":      "căutare",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var sinhalaCatalogue = catalogue{
	// Shared words.
	"common.search":      "සොයන්න",
	"common.home":        "මුල් පිටුව",
	"common.preferences": "මනාප",
	"common.categories":  "වර්ග",
	"common.engines":     "එන්ජින්",

	// Home page.
	"index.placeholder":  "හඹා යාමකින් තොරව වෙබය සොයන්න",
	"index.tagline":      "වෙබය සොයන්න.",
	"index.tagline_note": "පැතිකඩක් නැත, හඹා යාමක් නැත, දැන්වීම් නැත.",
	"index.stats":        "එන්ජින් %dක් · වර්ග %dක් · JSON, CSV සහ RSS ප්‍රතිදානය",

	// Results.
	"results.count":             "ප්‍රතිඵල %dක්",
	"results.count_one":         "ප්‍රතිඵල %dක්",
	"results.showing":           "%dන් %d පෙන්වමින්",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "එන්ජින් %dක් නොමැත",
	"results.unavailable_one":   "එන්ජින් %dක් නොමැත",
	"results.unavailable_title": "මෙම එන්ජින් පිළිතුරු දුන්නේ නැත",
	"results.answer":            "පිළිතුර",
	"results.none":              "ප්‍රතිඵල නැත.",
	"results.none_hint":         "වෙනත් වචන, වෙනත් වර්ගයක් හෝ අඩු පෙරහන් උත්සාහ කරන්න.",
	"results.did_you_mean":      "ඔබ අදහස් කළේ %s ද?",
	"results.pagination":        "පිටු බෙදීම",
	"results.previous":          "පෙර",
	"results.next":              "ඊළඟ",
	"results.page":              "පිටුව %d",

	// Sidebar headings.
	"sidebar.time_range":  "කාල පරාසය",
	"sidebar.safe_search": "ආරක්ෂිත සෙවීම",
	"sidebar.language":    "භාෂාව",
	"sidebar.engines":     "එන්ජින් (%d)",
	"sidebar.timings":     "කාලයන්",

	// Time range filter.
	"time_range.any":   "ඕනෑම වේලාවක",
	"time_range.day":   "පසුගිය දිනය",
	"time_range.week":  "පසුගිය සතිය",
	"time_range.month": "පසුගිය මාසය",
	"time_range.year":  "පසුගිය වසර",

	// Safe search filter.
	"safe_search.off":      "ක්‍රියා විරහිත",
	"safe_search.moderate": "මධ්‍යස්ථ",
	"safe_search.strict":   "දැඩි",

	// Language picker.
	"language.default":          "පෙරනිමි",
	"language.any":              "ඕනෑම භාෂාවක්",
	"language.instance_default": "පිටපතේ පෙරනිමිය",

	// Theme.
	"preferences.theme": "තේමාව",
	"theme.auto":        "පද්ධතියට අනුව",
	"theme.light":       "දීප්තිමත්",
	"theme.dark":        "අඳුරු",

	// Preferences form.
	"preferences.intro":            "මෙම උපාංගයේ පමණක්, අත්සන් කළ කුකියක ගබඩා වේ. අප පාලනය කරන සේවාදායකයකට කිසිවක් යවනු නොලැබේ, ගිණුමක් ද නැත.",
	"preferences.saved":            "මනාප සුරකින ලදී.",
	"preferences.save":             "මනාප සුරකින්න",
	"preferences.reset":            "පෙරනිමි වලට යළි සකසන්න",
	"preferences.back":             "සෙවීමට ආපසු",
	"preferences.default_category": "පෙරනිමි වර්ගය",
	"preferences.form_method":      "සෙවුම් පෝරම ක්‍රමය",
	"preferences.method_get":       "GET — බෙදාගත හැකි URL",
	"preferences.method_post":      "POST — විමසුම් URL සහ ලොග් වලින් බැහැරව තබයි",
	"preferences.cookie_note":      "මෙම පිටපතේ කුකි: %s — අප සකසන එකම කුකිය. එය HMAC අත්සන් කර ඇති බැවින්, එය සංස්කරණය කිරීම ඔබේ සැකසුම් නොවෙනස්ව එය අවලංගු කරයි.",

	// About page.
	"about.title":            "ගැන",
	"about.intro":            "මෙටා සෙවුම් එන්ජිමක්: එක් විමසුමක්, බොහෝ එන්ජින්, එක් ඒකාබද්ධ කර නැවත ඇණ ගැසූ පිළිතුරක්. ගිණුමක් නැත, පැතිකඩක් නැත, දැන්වීම් නැත.",
	"about.version":          "අනුවාදය",
	"about.build":            "නිර්මාණය",
	"about.uptime":           "ක්‍රියාකාරී කාලය",
	"about.licence":          "බලපත්‍රය",
	"about.formats":          "ප්‍රතිදාන ආකෘති",
	"about.engines_summary":  "%d ඇතුළත්, %d සක්‍රීය",
	"about.privacy_heading":  "ඔබේ විමසුම සමඟ එය කරන්නේ කුමක්ද",
	"about.privacy_routing":  "ඉල්ලා ඇති වර්ගය සපයන එන්ජින් වෙත පමණක් එය යවනු ලැබේ — වෙන කිසිවකට නොවේ.",
	"about.privacy_memory":   "තැටියට කිසිවක් ලියැවෙන්නේ නැත; එන්ජිමකට අදාළ කවුන්ටර මතකයේ රැඳී, නැවත ආරම්භ කිරීමේදී යළි සැකසෙයි.",
	"about.privacy_cookie":   "ඔබ මනාප සුරකින්නේ නම් මිස කුකියක් සකසන්නේ නැත, එම කුකිය අත්සන් කර ඇත.",
	"about.privacy_tracking": "ප්‍රතිඵල සබැඳි පෙන්වීමට පෙර හඹා යාමේ පරාමිතීන් ඉවත් කරයි.",
	"about.by_category":      "වර්ග අනුව එන්ජින්",
	"about.col_category":     "වර්ගය",
	"about.credits":          "ස්තුතිය",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) විසින් ආවේශ වූ ස්වාධීන Go ක්‍රියාත්මක කිරීමක්. එන්ජින් ඉල්ලීම් සහ විග්‍රහ දැනුම එතැනින් ගෙන එන ලදී; Go ක්‍රියාත්මක කිරීම මූලිකයි. මෙම පිටපත එම බලපත්‍රය යටතේ බෙදාහරිනු ලැබේ.",

	// Footer links.
	"footer.preferences": "මනාප",
	"footer.about":       "ගැන",
	"footer.config":      "වින්‍යාසය",
	"footer.stats":       "සංඛ්‍යාලේඛන",
	"footer.search":      "සොයන්න",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var slovakCatalogue = catalogue{
	// Shared words.
	"common.search":      "Hľadať",
	"common.home":        "Domov",
	"common.preferences": "Predvoľby",
	"common.categories":  "Kategórie",
	"common.engines":     "Vyhľadávače",

	// Home page.
	"index.placeholder":  "Hľadajte na webe bez sledovania",
	"index.tagline":      "Hľadajte na webe.",
	"index.tagline_note": "Žiadny profil, žiadne sledovanie, žiadne reklamy.",
	"index.stats":        "%d vyhľadávačov · %d kategórií · výstup JSON, CSV a RSS",

	// Results.
	"results.count":             "%d výsledkov",
	"results.count_one":         "%d výsledok",
	"results.showing":           "zobrazených %d z %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d vyhľadávačov nedostupných",
	"results.unavailable_one":   "%d vyhľadávač nedostupný",
	"results.unavailable_title": "Tieto vyhľadávače neodpovedali",
	"results.answer":            "Odpoveď",
	"results.none":              "Žiadne výsledky.",
	"results.none_hint":         "Skúste inú formuláciu, inú kategóriu alebo menej filtrov.",
	"results.did_you_mean":      "Mysleli ste %s?",
	"results.pagination":        "Stránkovanie",
	"results.previous":          "Predchádzajúca",
	"results.next":              "Nasledujúca",
	"results.page":              "Strana %d",

	// Sidebar headings.
	"sidebar.time_range":  "Časové rozpätie",
	"sidebar.safe_search": "Bezpečné vyhľadávanie",
	"sidebar.language":    "Jazyk",
	"sidebar.engines":     "Vyhľadávače (%d)",
	"sidebar.timings":     "Časy odpovedí",

	// Time range filter.
	"time_range.any":   "Kedykoľvek",
	"time_range.day":   "Posledný deň",
	"time_range.week":  "Posledný týždeň",
	"time_range.month": "Posledný mesiac",
	"time_range.year":  "Posledný rok",

	// Safe search filter.
	"safe_search.off":      "Vypnuté",
	"safe_search.moderate": "Mierne",
	"safe_search.strict":   "Prísne",

	// Language picker.
	"language.default":          "Predvolené",
	"language.any":              "Akýkoľvek jazyk",
	"language.instance_default": "Predvolené inštancie",

	// Theme.
	"preferences.theme": "Téma",
	"theme.auto":        "Podľa systému",
	"theme.light":       "Svetlá",
	"theme.dark":        "Tmavá",

	// Preferences form.
	"preferences.intro":            "Uložené len v tomto zariadení, v podpísanej cookie. Nič sa neposiela na server, ktorý ovládame, a neexistuje účet.",
	"preferences.saved":            "Predvoľby uložené.",
	"preferences.save":             "Uložiť predvoľby",
	"preferences.reset":            "Obnoviť predvolené hodnoty",
	"preferences.back":             "Späť na hľadanie",
	"preferences.default_category": "Predvolená kategória",
	"preferences.form_method":      "Metóda vyhľadávacieho formulára",
	"preferences.method_get":       "GET — zdieľateľné URL",
	"preferences.method_post":      "POST — udržiava dopyty mimo URL a záznamov",
	"preferences.cookie_note":      "Cookies na tejto inštancii: %s — jediná, ktorú nastavujeme. Je podpísaná HMAC, takže jej úprava ju zneplatní namiesto toho, aby zmenila vaše nastavenia.",

	// About page.
	"about.title":            "O projekte",
	"about.intro":            "Metavyhľadávač: jeden dopyt, veľa vyhľadávačov, jedna zlúčená a preusporiadaná odpoveď. Žiadny účet, žiadny profil, žiadna reklama.",
	"about.version":          "Verzia",
	"about.build":            "Zostavenie",
	"about.uptime":           "Doba behu",
	"about.licence":          "Licencia",
	"about.formats":          "Výstupné formáty",
	"about.engines_summary":  "%d zabudovaných, %d povolených",
	"about.privacy_heading":  "Čo robí s vaším dopytom",
	"about.privacy_routing":  "Odosiela sa len vyhľadávačom, ktoré obsluhujú požadovanú kategóriu — nikam inam.",
	"about.privacy_memory":   "Na disk sa nič nezapisuje; počítadlá pre jednotlivé vyhľadávače žijú v pamäti a pri reštarte sa vynulujú.",
	"about.privacy_cookie":   "Cookie sa nenastaví, ak neuložíte predvoľby, a tá cookie je podpísaná.",
	"about.privacy_tracking": "Odkazy vo výsledkoch sa pred zobrazením čistia od parametrov sledovania.",
	"about.by_category":      "Vyhľadávače podľa kategórie",
	"about.col_category":     "Kategória",
	"about.credits":          "Poďakovanie",
	"about.credits_text":     "Nezávislá implementácia v Go inšpirovaná SearXNG (AGPL-3.0-or-later). Poznatky o požiadavkách a parsovaní vyhľadávačov boli prenesené odtiaľ; implementácia v Go je pôvodná. Táto inštancia sa distribuuje pod rovnakou licenciou.",

	// Footer links.
	"footer.preferences": "predvoľby",
	"footer.about":       "o projekte",
	"footer.config":      "konfigurácia",
	"footer.stats":       "štatistiky",
	"footer.search":      "hľadať",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}
