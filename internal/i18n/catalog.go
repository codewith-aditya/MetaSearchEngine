package i18n

// This file is data only: the message catalogues. The logic lives in i18n.go.
//
// Keys are grouped by the part of the UI that uses them:
//
//	common.*       words shared by several pages
//	index.*        the home page
//	results.*      the result list, pagination, "no results"
//	sidebar.*      the filter column headings
//	time_range.*   the time range filter
//	safe_search.*  the safe search filter
//	language.*     the language picker
//	theme.*        the colour scheme radio buttons
//	preferences.*  the preferences form
//	about.*        the about page
//	footer.*       the footer links
//
// English is the source of truth. Every other catalogue carries exactly the
// same key set (the tests enforce it) and a missing key falls back to English
// at run time.

// DefaultLocale is the language every lookup falls back to. English is the
// source of truth: a key that exists in no other catalogue exists here.
const DefaultLocale = "en"

// localeNames lists the supported UI locales in the order Locales returns
// them. Adding a locale means adding an entry here and a catalogue below; the
// tests fail on one without the other.
//
// The first twelve are the original set; the last eight (ja, ko, ar, fa, pl,
// sv, cs, el) live in catalog_extra.go together with their plural, number and
// date registration, and are appended here so the language picker keeps its
// existing order.
var localeNames = []string{
	"en", "de", "fr", "es", "hi", "zh", "pt", "it", "ru", "tr",
	"id", "nl", "ja", "ko", "ar", "fa", "pl", "sv", "cs", "el",
	// The rest of SearXNG's catalogue set. Appended rather than interleaved so
	// the existing pickers keep their order.
	"af", "bg", "bn", "bo", "ca", "cy", "da", "dv", "eo", "et",
	"eu", "fi", "fil", "ga", "gl", "he", "hr", "hu", "ia", "lt",
	"lv", "ml", "ms", "nb", "oc", "pa", "pap", "ro", "si", "sk",
	"sl", "sr", "szl", "ta", "te", "th", "tt", "uk", "vi",
	"pt-br", "zh-hant",
}

// catalogue maps a message key to its template for one locale. A template is
// plain text with fmt verbs (%s, %d), formatted by T.
type catalogue map[string]string

// catalogues holds every UI translation, keyed by locale.
//
// Translation policy: only user-visible UI text lives here. Engine names,
// result snippets, technical output labels (JSON, RSS, OpenSearch) and unit
// symbols (ms) stay as they are — those are product names or SI symbols, not
// prose. Nothing below is a machine translation of a string we did not
// understand: where a term is genuinely ambiguous the English wording was
// kept rather than guessed. German and French share a few spellings with
// English ("Version") because the words are the same, not because the entry
// was left untranslated.
var catalogues = map[string]catalogue{
	"en": englishCatalogue,
	"de": germanCatalogue,
	"fr": frenchCatalogue,
	"es": spanishCatalogue,
	"hi": hindiCatalogue,
	"zh": chineseCatalogue,
	"pt": portugueseCatalogue,
	"it": italianCatalogue,
	"ru": russianCatalogue,
	"tr": turkishCatalogue,
	"id": indonesianCatalogue,
	"nl": dutchCatalogue,

	// The eight catalogues added after the first twelve. They are declared in
	// catalog_extra.go; registering them here keeps Locales() and the lookup in
	// i18n.go reading from one list.
	"ja": japaneseCatalogue,
	"ko": koreanCatalogue,
	"ar": arabicCatalogue,
	"fa": persianCatalogue,
	"pl": polishCatalogue,
	"sv": swedishCatalogue,
	"cs": czechCatalogue,
	"el": greekCatalogue,
	// The SearXNG catalogue set, added in one pass: 40 locales whose message
	// keys are enforced by the same tests as the original twenty.
	"af":      afrikaansCatalogue,
	"bg":      bulgarianCatalogue,
	"bn":      bengaliCatalogue,
	"bo":      tibetanCatalogue,
	"ca":      catalanCatalogue,
	"cy":      welshCatalogue,
	"da":      danishCatalogue,
	"dv":      divehiCatalogue,
	"eo":      esperantoCatalogue,
	"et":      estonianCatalogue,
	"eu":      basqueCatalogue,
	"fi":      finnishCatalogue,
	"fil":     filipinoCatalogue,
	"ga":      irishCatalogue,
	"gl":      galicianCatalogue,
	"he":      hebrewCatalogue,
	"hr":      croatianCatalogue,
	"hu":      hungarianCatalogue,
	"ia":      interlinguaCatalogue,
	"lt":      lithuanianCatalogue,
	"lv":      latvianCatalogue,
	"ml":      malayalamCatalogue,
	"ms":      malayCatalogue,
	"nb":      norwegianBokmalCatalogue,
	"oc":      occitanCatalogue,
	"pa":      punjabiCatalogue,
	"pap":     papiamentoCatalogue,
	"ro":      romanianCatalogue,
	"si":      sinhalaCatalogue,
	"sk":      slovakCatalogue,
	"sl":      slovenianCatalogue,
	"sr":      serbianCatalogue,
	"szl":     silesianCatalogue,
	"ta":      tamilCatalogue,
	"te":      teluguCatalogue,
	"th":      thaiCatalogue,
	"tt":      tatarCatalogue,
	"uk":      ukrainianCatalogue,
	"vi":      vietnameseCatalogue,
	"pt-br":   portugueseBRCatalogue,
	"zh-hant": chineseTraditionalCatalogue,
}

// englishCatalogue is the reference: the other locales must match its keys.
var englishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Search",
	"common.home":        "Home",
	"common.preferences": "Preferences",
	"common.categories":  "Categories",
	"common.engines":     "Engines",

	// Home page.
	"index.placeholder":  "Search the web without being tracked",
	"index.tagline":      "Search the web.",
	"index.tagline_note": "No profile, no tracking, no ads.",
	"index.stats":        "%d engines · %d categories · JSON, CSV and RSS output",

	// Results.
	"results.count":             "%d results",
	"results.count_one":         "%d result",
	"results.showing":           "showing %d of %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d engines unavailable",
	"results.unavailable_one":   "%d engine unavailable",
	"results.unavailable_title": "These engines did not answer",
	"results.answer":            "Answer",
	"results.none":              "No results.",
	"results.none_hint":         "Try a different wording, another category or fewer filters.",
	"results.did_you_mean":      "Did you mean %s?",
	"results.pagination":        "Pagination",
	"results.previous":          "Previous",
	"results.next":              "Next",
	"results.page":              "Page %d",

	// Sidebar headings.
	"sidebar.time_range":  "Time range",
	"sidebar.safe_search": "Safe search",
	"sidebar.language":    "Language",
	"sidebar.engines":     "Engines (%d)",
	"sidebar.timings":     "Timings",

	// Time range filter.
	"time_range.any":   "Any time",
	"time_range.day":   "Past day",
	"time_range.week":  "Past week",
	"time_range.month": "Past month",
	"time_range.year":  "Past year",

	// Safe search filter.
	"safe_search.off":      "Off",
	"safe_search.moderate": "Moderate",
	"safe_search.strict":   "Strict",

	// Language picker.
	"language.default":          "Default",
	"language.any":              "Any language",
	"language.instance_default": "Instance default",

	// Theme.
	"preferences.theme": "Theme",
	"theme.auto":        "Match the system",
	"theme.light":       "Light",
	"theme.dark":        "Dark",

	// Preferences form.
	"preferences.intro":            "Stored in a signed cookie on this device only. Nothing is sent to a server we control, and there is no account.",
	"preferences.saved":            "Preferences saved.",
	"preferences.save":             "Save preferences",
	"preferences.reset":            "Reset to defaults",
	"preferences.back":             "Back to search",
	"preferences.default_category": "Default category",
	"preferences.form_method":      "Search form method",
	"preferences.method_get":       "GET — shareable URLs",
	"preferences.method_post":      "POST — keeps queries out of URLs and logs",
	"preferences.cookie_note":      "Cookies on this instance: %s — the only one we set. It is HMAC-signed, so editing it invalidates it instead of changing your settings.",

	// About page.
	"about.title":            "About",
	"about.intro":            "A metasearch engine: one query, many engines, one merged and re-ranked answer. No account, no profile, no advertising.",
	"about.version":          "Version",
	"about.build":            "Build",
	"about.uptime":           "Uptime",
	"about.licence":          "Licence",
	"about.formats":          "Output formats",
	"about.engines_summary":  "%d compiled in, %d enabled",
	"about.privacy_heading":  "What it does with your query",
	"about.privacy_routing":  "It is sent to the engines that serve the requested category — nothing else.",
	"about.privacy_memory":   "Nothing is written to disk; per-engine counters live in memory and reset on restart.",
	"about.privacy_cookie":   "No cookie is set unless you save preferences, and that cookie is signed.",
	"about.privacy_tracking": "Result links are cleaned of tracking parameters before they are shown.",
	"about.by_category":      "Engines by category",
	"about.col_category":     "Category",
	"about.credits":          "Credits",
	"about.credits_text":     "An independent Go implementation inspired by SearXNG (AGPL-3.0-or-later). Engine request and parse knowledge was ported from it; the Go implementation is original. This instance is distributed under the same licence.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "preferences",
	"footer.about":       "about",
	"footer.config":      "config",
	"footer.stats":       "stats",
	"footer.search":      "search",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var germanCatalogue = catalogue{
	// Shared words.
	"common.search":      "Suchen",
	"common.home":        "Startseite",
	"common.preferences": "Einstellungen",
	"common.categories":  "Kategorien",
	"common.engines":     "Suchmaschinen",

	// Home page.
	"index.placeholder":  "Im Web suchen, ohne verfolgt zu werden",
	"index.tagline":      "Im Web suchen.",
	"index.tagline_note": "Kein Profil, kein Tracking, keine Werbung.",
	"index.stats":        "%d Suchmaschinen · %d Kategorien · Ausgabe als JSON, CSV und RSS",

	// Results.
	"results.count":             "%d Ergebnisse",
	"results.count_one":         "%d Ergebnis",
	"results.showing":           "%d von %d angezeigt",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d Suchmaschinen nicht verfügbar",
	"results.unavailable_one":   "%d Suchmaschine nicht verfügbar",
	"results.unavailable_title": "Diese Suchmaschinen haben nicht geantwortet",
	"results.answer":            "Antwort",
	"results.none":              "Keine Ergebnisse.",
	"results.none_hint":         "Versuche eine andere Formulierung, eine andere Kategorie oder weniger Filter.",
	"results.did_you_mean":      "Meintest du %s?",
	"results.pagination":        "Seitennavigation",
	"results.previous":          "Zurück",
	"results.next":              "Weiter",
	"results.page":              "Seite %d",

	// Sidebar headings.
	"sidebar.time_range":  "Zeitraum",
	"sidebar.safe_search": "Sichere Suche",
	"sidebar.language":    "Sprache",
	"sidebar.engines":     "Suchmaschinen (%d)",
	"sidebar.timings":     "Antwortzeiten",

	// Time range filter.
	"time_range.any":   "Beliebiger Zeitraum",
	"time_range.day":   "Letzter Tag",
	"time_range.week":  "Letzte Woche",
	"time_range.month": "Letzter Monat",
	"time_range.year":  "Letztes Jahr",

	// Safe search filter.
	"safe_search.off":      "Aus",
	"safe_search.moderate": "Mittel",
	"safe_search.strict":   "Streng",

	// Language picker.
	"language.default":          "Standard",
	"language.any":              "Beliebige Sprache",
	"language.instance_default": "Standard der Instanz",

	// Theme.
	"preferences.theme": "Farbschema",
	"theme.auto":        "Dem System folgen",
	"theme.light":       "Hell",
	"theme.dark":        "Dunkel",

	// Preferences form.
	"preferences.intro":            "Wird nur auf diesem Gerät in einem signierten Cookie gespeichert. Nichts wird an einen von uns betriebenen Server gesendet, und es gibt kein Benutzerkonto.",
	"preferences.saved":            "Einstellungen gespeichert.",
	"preferences.save":             "Einstellungen speichern",
	"preferences.reset":            "Auf Standard zurücksetzen",
	"preferences.back":             "Zurück zur Suche",
	"preferences.default_category": "Standardkategorie",
	"preferences.form_method":      "Methode des Suchformulars",
	"preferences.method_get":       "GET — teilbare URLs",
	"preferences.method_post":      "POST — hält Suchanfragen aus URLs und Logs heraus",
	"preferences.cookie_note":      "Cookies auf dieser Instanz: %s — der einzige, den wir setzen. Er ist HMAC-signiert; eine Änderung macht ihn ungültig, statt deine Einstellungen zu ändern.",

	// About page.
	"about.title":            "Über",
	"about.intro":            "Eine Metasuchmaschine: eine Anfrage, viele Suchmaschinen, eine zusammengeführte und neu sortierte Antwort. Kein Konto, kein Profil, keine Werbung.",
	"about.version":          "Version",
	"about.build":            "Build",
	"about.uptime":           "Laufzeit",
	"about.licence":          "Lizenz",
	"about.formats":          "Ausgabeformate",
	"about.engines_summary":  "%d eingebaut, %d aktiviert",
	"about.privacy_heading":  "Was mit deiner Suchanfrage passiert",
	"about.privacy_routing":  "Sie wird an die Suchmaschinen gesendet, die die angeforderte Kategorie bedienen — an sonst nichts.",
	"about.privacy_memory":   "Nichts wird auf die Festplatte geschrieben; die Zähler pro Suchmaschine liegen im Speicher und werden beim Neustart zurückgesetzt.",
	"about.privacy_cookie":   "Es wird kein Cookie gesetzt, außer du speicherst Einstellungen — und dieses Cookie ist signiert.",
	"about.privacy_tracking": "Links in Ergebnissen werden vor der Anzeige von Tracking-Parametern befreit.",
	"about.by_category":      "Suchmaschinen nach Kategorie",
	"about.col_category":     "Kategorie",
	"about.credits":          "Danksagung",
	"about.credits_text":     "Eine unabhängige Go-Implementierung, inspiriert von SearXNG (AGPL-3.0-or-later). Das Wissen zu Anfragen und Parsern der Suchmaschinen wurde daraus übernommen; die Go-Implementierung ist eigenständig. Diese Instanz steht unter derselben Lizenz.",

	// Footer links.
	"footer.preferences": "Einstellungen",
	"footer.about":       "über",
	"footer.config":      "Konfiguration",
	"footer.stats":       "Statistik",
	"footer.search":      "Suche",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var frenchCatalogue = catalogue{
	// Shared words.
	"common.search":      "Rechercher",
	"common.home":        "Accueil",
	"common.preferences": "Préférences",
	"common.categories":  "Catégories",
	"common.engines":     "Moteurs",

	// Home page.
	"index.placeholder":  "Recherchez sur le Web sans être suivi",
	"index.tagline":      "Recherchez sur le Web.",
	"index.tagline_note": "Aucun profil, aucun suivi, aucune publicité.",
	"index.stats":        "%d moteurs · %d catégories · sortie JSON, CSV et RSS",

	// Results.
	"results.count":             "%d résultats",
	"results.count_one":         "%d résultat",
	"results.showing":           "%d sur %d affichés",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d moteurs indisponibles",
	"results.unavailable_one":   "%d moteur indisponible",
	"results.unavailable_title": "Ces moteurs n'ont pas répondu",
	"results.answer":            "Réponse",
	"results.none":              "Aucun résultat.",
	"results.none_hint":         "Essayez une autre formulation, une autre catégorie ou moins de filtres.",
	"results.did_you_mean":      "Vouliez-vous dire %s ?",
	"results.pagination":        "Pagination",
	"results.previous":          "Précédent",
	"results.next":              "Suivant",
	"results.page":              "Page %d",

	// Sidebar headings.
	"sidebar.time_range":  "Période",
	"sidebar.safe_search": "Recherche sécurisée",
	"sidebar.language":    "Langue",
	"sidebar.engines":     "Moteurs (%d)",
	"sidebar.timings":     "Temps de réponse",

	// Time range filter.
	"time_range.any":   "À tout moment",
	"time_range.day":   "Dernier jour",
	"time_range.week":  "Dernière semaine",
	"time_range.month": "Dernier mois",
	"time_range.year":  "Dernière année",

	// Safe search filter.
	"safe_search.off":      "Désactivée",
	"safe_search.moderate": "Modérée",
	"safe_search.strict":   "Stricte",

	// Language picker.
	"language.default":          "Par défaut",
	"language.any":              "Toutes les langues",
	"language.instance_default": "Valeur par défaut de l'instance",

	// Theme.
	"preferences.theme": "Thème",
	"theme.auto":        "Suivre le système",
	"theme.light":       "Clair",
	"theme.dark":        "Sombre",

	// Preferences form.
	"preferences.intro":            "Stocké uniquement sur cet appareil, dans un cookie signé. Rien n'est envoyé à un serveur que nous contrôlons, et il n'y a pas de compte.",
	"preferences.saved":            "Préférences enregistrées.",
	"preferences.save":             "Enregistrer les préférences",
	"preferences.reset":            "Rétablir les valeurs par défaut",
	"preferences.back":             "Retour à la recherche",
	"preferences.default_category": "Catégorie par défaut",
	"preferences.form_method":      "Méthode du formulaire de recherche",
	"preferences.method_get":       "GET — URL partageables",
	"preferences.method_post":      "POST — garde les requêtes hors des URL et des journaux",
	"preferences.cookie_note":      "Cookies sur cette instance : %s — le seul que nous définissons. Il est signé par HMAC : le modifier l'invalide au lieu de changer vos réglages.",

	// About page.
	"about.title":            "À propos",
	"about.intro":            "Un métamoteur : une requête, de nombreux moteurs, une seule réponse fusionnée et reclassée. Pas de compte, pas de profil, pas de publicité.",
	"about.version":          "Version",
	"about.build":            "Compilation",
	"about.uptime":           "Durée de fonctionnement",
	"about.licence":          "Licence",
	"about.formats":          "Formats de sortie",
	"about.engines_summary":  "%d intégrés, %d activés",
	"about.privacy_heading":  "Ce qu'il fait de votre requête",
	"about.privacy_routing":  "Elle est envoyée aux moteurs qui servent la catégorie demandée — rien d'autre.",
	"about.privacy_memory":   "Rien n'est écrit sur le disque ; les compteurs par moteur vivent en mémoire et sont remis à zéro au redémarrage.",
	"about.privacy_cookie":   "Aucun cookie n'est défini, sauf si vous enregistrez des préférences — et ce cookie est signé.",
	"about.privacy_tracking": "Les liens des résultats sont nettoyés de leurs paramètres de suivi avant d'être affichés.",
	"about.by_category":      "Moteurs par catégorie",
	"about.col_category":     "Catégorie",
	"about.credits":          "Crédits",
	"about.credits_text":     "Une implémentation indépendante en Go, inspirée de SearXNG (AGPL-3.0-or-later). Les connaissances sur les requêtes et l'analyse des moteurs en proviennent ; l'implémentation Go est originale. Cette instance est distribuée sous la même licence.",

	// Footer links.
	"footer.preferences": "préférences",
	"footer.about":       "à propos",
	"footer.config":      "configuration",
	"footer.stats":       "statistiques",
	"footer.search":      "recherche",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var spanishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Buscar",
	"common.home":        "Inicio",
	"common.preferences": "Preferencias",
	"common.categories":  "Categorías",
	"common.engines":     "Motores",

	// Home page.
	"index.placeholder":  "Busca en la web sin que te rastreen",
	"index.tagline":      "Busca en la web.",
	"index.tagline_note": "Sin perfil, sin rastreo, sin anuncios.",
	"index.stats":        "%d motores · %d categorías · salida JSON, CSV y RSS",

	// Results.
	"results.count":             "%d resultados",
	"results.count_one":         "%d resultado",
	"results.showing":           "mostrando %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motores no disponibles",
	"results.unavailable_one":   "%d motor no disponible",
	"results.unavailable_title": "Estos motores no respondieron",
	"results.answer":            "Respuesta",
	"results.none":              "Sin resultados.",
	"results.none_hint":         "Prueba con otras palabras, otra categoría o menos filtros.",
	"results.did_you_mean":      "¿Quisiste decir %s?",
	"results.pagination":        "Paginación",
	"results.previous":          "Anterior",
	"results.next":              "Siguiente",
	"results.page":              "Página %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervalo de tiempo",
	"sidebar.safe_search": "Búsqueda segura",
	"sidebar.language":    "Idioma",
	"sidebar.engines":     "Motores (%d)",
	"sidebar.timings":     "Tiempos",

	// Time range filter.
	"time_range.any":   "En cualquier momento",
	"time_range.day":   "Último día",
	"time_range.week":  "Última semana",
	"time_range.month": "Último mes",
	"time_range.year":  "Último año",

	// Safe search filter.
	"safe_search.off":      "Desactivada",
	"safe_search.moderate": "Moderada",
	"safe_search.strict":   "Estricta",

	// Language picker.
	"language.default":          "Predeterminado",
	"language.any":              "Cualquier idioma",
	"language.instance_default": "Valor predeterminado de la instancia",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Igual que el sistema",
	"theme.light":       "Claro",
	"theme.dark":        "Oscuro",

	// Preferences form.
	"preferences.intro":            "Se guarda solo en este dispositivo, en una cookie firmada. No se envía nada a un servidor que controlemos y no hay cuenta.",
	"preferences.saved":            "Preferencias guardadas.",
	"preferences.save":             "Guardar preferencias",
	"preferences.reset":            "Restablecer valores predeterminados",
	"preferences.back":             "Volver a la búsqueda",
	"preferences.default_category": "Categoría predeterminada",
	"preferences.form_method":      "Método del formulario de búsqueda",
	"preferences.method_get":       "GET — URL compartibles",
	"preferences.method_post":      "POST — mantiene las consultas fuera de las URL y los registros",
	"preferences.cookie_note":      "Cookies en esta instancia: %s — la única que establecemos. Está firmada con HMAC, así que editarla la invalida en lugar de cambiar tus ajustes.",

	// About page.
	"about.title":            "Acerca de",
	"about.intro":            "Un metabuscador: una consulta, muchos motores, una respuesta combinada y reordenada. Sin cuenta, sin perfil, sin publicidad.",
	"about.version":          "Versión",
	"about.build":            "Compilación",
	"about.uptime":           "Tiempo activo",
	"about.licence":          "Licencia",
	"about.formats":          "Formatos de salida",
	"about.engines_summary":  "%d integrados, %d habilitados",
	"about.privacy_heading":  "Qué hace con tu consulta",
	"about.privacy_routing":  "Se envía a los motores que sirven la categoría solicitada, y nada más.",
	"about.privacy_memory":   "No se escribe nada en disco; los contadores por motor viven en memoria y se reinician al arrancar.",
	"about.privacy_cookie":   "No se establece ninguna cookie a menos que guardes preferencias, y esa cookie está firmada.",
	"about.privacy_tracking": "Los enlaces de resultados se limpian de parámetros de seguimiento antes de mostrarse.",
	"about.by_category":      "Motores por categoría",
	"about.col_category":     "Categoría",
	"about.credits":          "Créditos",
	"about.credits_text":     "Una implementación independiente en Go inspirada en SearXNG (AGPL-3.0-or-later). El conocimiento sobre las peticiones y el análisis de los motores se portó de allí; la implementación en Go es original. Esta instancia se distribuye bajo la misma licencia.",

	// Footer links.
	"footer.preferences": "preferencias",
	"footer.about":       "acerca de",
	"footer.config":      "configuración",
	"footer.stats":       "estadísticas",
	"footer.search":      "buscar",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var hindiCatalogue = catalogue{
	// Shared words.
	"common.search":      "खोजें",
	"common.home":        "मुख्य पृष्ठ",
	"common.preferences": "प्राथमिकताएँ",
	"common.categories":  "श्रेणियाँ",
	"common.engines":     "इंजन",

	// Home page.
	"index.placeholder":  "ट्रैक किए बिना वेब पर खोजें",
	"index.tagline":      "वेब पर खोजें।",
	"index.tagline_note": "कोई प्रोफ़ाइल नहीं, कोई ट्रैकिंग नहीं, कोई विज्ञापन नहीं।",
	"index.stats":        "%d इंजन · %d श्रेणियाँ · JSON, CSV और RSS आउटपुट",

	// Results.
	"results.count":             "%d परिणाम",
	"results.count_one":         "%d परिणाम",
	"results.showing":           "%d में से %d दिखा रहे हैं",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d इंजन उपलब्ध नहीं",
	"results.unavailable_one":   "%d इंजन उपलब्ध नहीं",
	"results.unavailable_title": "इन इंजनों ने जवाब नहीं दिया",
	"results.answer":            "उत्तर",
	"results.none":              "कोई परिणाम नहीं।",
	"results.none_hint":         "कोई दूसरा शब्द, दूसरी श्रेणी या कम फ़िल्टर आज़माएँ।",
	"results.did_you_mean":      "क्या आपका मतलब %s था?",
	"results.pagination":        "पृष्ठ नेविगेशन",
	"results.previous":          "पिछला",
	"results.next":              "अगला",
	"results.page":              "पृष्ठ %d",

	// Sidebar headings.
	"sidebar.time_range":  "समय सीमा",
	"sidebar.safe_search": "सुरक्षित खोज",
	"sidebar.language":    "भाषा",
	"sidebar.engines":     "इंजन (%d)",
	"sidebar.timings":     "लिया गया समय",

	// Time range filter.
	"time_range.any":   "कोई भी समय",
	"time_range.day":   "पिछला दिन",
	"time_range.week":  "पिछला सप्ताह",
	"time_range.month": "पिछला महीना",
	"time_range.year":  "पिछला वर्ष",

	// Safe search filter.
	"safe_search.off":      "बंद",
	"safe_search.moderate": "मध्यम",
	"safe_search.strict":   "सख्त",

	// Language picker.
	"language.default":          "डिफ़ॉल्ट",
	"language.any":              "कोई भी भाषा",
	"language.instance_default": "इंस्टेंस डिफ़ॉल्ट",

	// Theme.
	"preferences.theme": "थीम",
	"theme.auto":        "सिस्टम के अनुसार",
	"theme.light":       "हल्का",
	"theme.dark":        "गहरा",

	// Preferences form.
	"preferences.intro":            "केवल इस डिवाइस पर एक हस्ताक्षरित कुकी में संग्रहीत। हमारे नियंत्रण वाले किसी सर्वर पर कुछ नहीं भेजा जाता, और कोई खाता नहीं है।",
	"preferences.saved":            "प्राथमिकताएँ सहेजी गईं।",
	"preferences.save":             "प्राथमिकताएँ सहेजें",
	"preferences.reset":            "डिफ़ॉल्ट पर लौटाएँ",
	"preferences.back":             "खोज पर वापस जाएँ",
	"preferences.default_category": "डिफ़ॉल्ट श्रेणी",
	"preferences.form_method":      "खोज फ़ॉर्म की विधि",
	"preferences.method_get":       "GET — साझा करने योग्य URL",
	"preferences.method_post":      "POST — क्वेरी को URL और लॉग से बाहर रखता है",
	"preferences.cookie_note":      "इस इंस्टेंस पर कुकी: %s — केवल यही हम सेट करते हैं। यह HMAC-हस्ताक्षरित है, इसलिए इसे संपादित करने से आपकी सेटिंग्स नहीं बदलेंगी, बल्कि यह अमान्य हो जाएगी।",

	// About page.
	"about.title":            "परिचय",
	"about.intro":            "एक मेटासर्च इंजन: एक क्वेरी, कई इंजन, एक मिलाकर पुनः क्रमित किया गया उत्तर। कोई खाता नहीं, कोई प्रोफ़ाइल नहीं, कोई विज्ञापन नहीं।",
	"about.version":          "संस्करण",
	"about.build":            "बिल्ड",
	"about.uptime":           "चालू अवधि",
	"about.licence":          "लाइसेंस",
	"about.formats":          "आउटपुट फ़ॉर्मैट",
	"about.engines_summary":  "%d बाइनरी में शामिल, %d सक्षम",
	"about.privacy_heading":  "आपकी क्वेरी के साथ क्या होता है",
	"about.privacy_routing":  "यह केवल उन इंजनों को भेजी जाती है जो अनुरोधित श्रेणी प्रदान करते हैं — और कुछ नहीं।",
	"about.privacy_memory":   "डिस्क पर कुछ नहीं लिखा जाता; प्रति-इंजन काउंटर मेमोरी में रहते हैं और पुनः आरंभ पर रीसेट हो जाते हैं।",
	"about.privacy_cookie":   "जब तक आप प्राथमिकताएँ सहेजते नहीं, कोई कुकी सेट नहीं होती, और वह कुकी हस्ताक्षरित होती है।",
	"about.privacy_tracking": "परिणामों के लिंक दिखाने से पहले ट्रैकिंग पैरामीटर हटा दिए जाते हैं।",
	"about.by_category":      "श्रेणी के अनुसार इंजन",
	"about.col_category":     "श्रेणी",
	"about.credits":          "श्रेय",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) से प्रेरित एक स्वतंत्र Go कार्यान्वयन। इंजन अनुरोध और पार्सिंग का ज्ञान वहीं से लिया गया है; Go कार्यान्वयन मौलिक है। यह इंस्टेंस उसी लाइसेंस के अंतर्गत वितरित है।",

	// Footer links.
	"footer.preferences": "प्राथमिकताएँ",
	"footer.about":       "परिचय",
	"footer.config":      "कॉन्फ़िग",
	"footer.stats":       "आँकड़े",
	"footer.search":      "खोज",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var chineseCatalogue = catalogue{
	// Shared words.
	"common.search":      "搜索",
	"common.home":        "首页",
	"common.preferences": "偏好设置",
	"common.categories":  "分类",
	"common.engines":     "引擎",

	// Home page.
	"index.placeholder":  "不被追踪地搜索网络",
	"index.tagline":      "搜索网络。",
	"index.tagline_note": "没有用户画像，没有追踪，没有广告。",
	"index.stats":        "%d 个引擎 · %d 个分类 · JSON、CSV 和 RSS 输出",

	// Results.
	"results.count":             "%d 条结果",
	"results.count_one":         "%d 条结果",
	"results.showing":           "显示 %d / 共 %d 条",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d 个引擎无响应",
	"results.unavailable_one":   "%d 个引擎无响应",
	"results.unavailable_title": "这些引擎没有响应",
	"results.answer":            "答案",
	"results.none":              "没有结果。",
	"results.none_hint":         "请尝试换个说法、换个分类，或减少筛选条件。",
	"results.did_you_mean":      "你是不是要搜索 %s？",
	"results.pagination":        "分页",
	"results.previous":          "上一页",
	"results.next":              "下一页",
	"results.page":              "第 %d 页",

	// Sidebar headings.
	"sidebar.time_range":  "时间范围",
	"sidebar.safe_search": "安全搜索",
	"sidebar.language":    "语言",
	"sidebar.engines":     "引擎 (%d)",
	"sidebar.timings":     "耗时",

	// Time range filter.
	"time_range.any":   "不限时间",
	"time_range.day":   "过去一天",
	"time_range.week":  "过去一周",
	"time_range.month": "过去一个月",
	"time_range.year":  "过去一年",

	// Safe search filter.
	"safe_search.off":      "关闭",
	"safe_search.moderate": "适中",
	"safe_search.strict":   "严格",

	// Language picker.
	"language.default":          "默认",
	"language.any":              "任何语言",
	"language.instance_default": "实例默认值",

	// Theme.
	"preferences.theme": "主题",
	"theme.auto":        "跟随系统",
	"theme.light":       "浅色",
	"theme.dark":        "深色",

	// Preferences form.
	"preferences.intro":            "只保存在此设备上经过签名的 Cookie 中。不会向我们控制的服务器发送任何信息，也没有账户。",
	"preferences.saved":            "偏好设置已保存。",
	"preferences.save":             "保存偏好设置",
	"preferences.reset":            "恢复默认设置",
	"preferences.back":             "返回搜索",
	"preferences.default_category": "默认分类",
	"preferences.form_method":      "搜索表单方法",
	"preferences.method_get":       "GET — 可分享的网址",
	"preferences.method_post":      "POST — 查询不会出现在网址和日志中",
	"preferences.cookie_note":      "此实例上的 Cookie：%s —— 我们只设置这一个。它经过 HMAC 签名，因此修改它只会使其失效，而不会更改你的设置。",

	// About page.
	"about.title":            "关于",
	"about.intro":            "元搜索引擎：一次查询，多个引擎，一份合并并重新排序的结果。没有账户，没有用户画像，没有广告。",
	"about.version":          "版本",
	"about.build":            "构建",
	"about.uptime":           "运行时间",
	"about.licence":          "许可证",
	"about.formats":          "输出格式",
	"about.engines_summary":  "已内置 %d 个，已启用 %d 个",
	"about.privacy_heading":  "它如何处理你的查询",
	"about.privacy_routing":  "它只发送给提供所请求分类的引擎——不发送给其他任何地方。",
	"about.privacy_memory":   "不会写入磁盘；每个引擎的计数器保存在内存中，重启后清零。",
	"about.privacy_cookie":   "除非你保存偏好设置，否则不会设置 Cookie；而且该 Cookie 经过签名。",
	"about.privacy_tracking": "结果链接在显示前会清除追踪参数。",
	"about.by_category":      "按分类列出的引擎",
	"about.col_category":     "分类",
	"about.credits":          "致谢",
	"about.credits_text":     "一个受 SearXNG（AGPL-3.0-or-later）启发的独立 Go 实现。引擎的请求与解析知识移植自该项目；Go 实现是原创的。此实例以相同许可证分发。",

	// Footer links.
	"footer.preferences": "偏好设置",
	"footer.about":       "关于",
	"footer.config":      "配置",
	"footer.stats":       "统计",
	"footer.search":      "搜索",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var portugueseCatalogue = catalogue{
	// Shared words.
	"common.search":      "Pesquisar",
	"common.home":        "Início",
	"common.preferences": "Preferências",
	"common.categories":  "Categorias",
	"common.engines":     "Motores",

	// Home page.
	"index.placeholder":  "Pesquise na web sem ser rastreado",
	"index.tagline":      "Pesquise na web.",
	"index.tagline_note": "Sem perfil, sem rastreio, sem anúncios.",
	"index.stats":        "%d motores · %d categorias · saída JSON, CSV e RSS",

	// Results.
	"results.count":             "%d resultados",
	"results.count_one":         "%d resultado",
	"results.showing":           "mostrando %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motores indisponíveis",
	"results.unavailable_one":   "%d motor indisponível",
	"results.unavailable_title": "Estes motores não responderam",
	"results.answer":            "Resposta",
	"results.none":              "Sem resultados.",
	"results.none_hint":         "Experimente outra formulação, outra categoria ou menos filtros.",
	"results.did_you_mean":      "Queria dizer %s?",
	"results.pagination":        "Paginação",
	"results.previous":          "Anterior",
	"results.next":              "Seguinte",
	"results.page":              "Página %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervalo de tempo",
	"sidebar.safe_search": "Pesquisa segura",
	"sidebar.language":    "Idioma",
	"sidebar.engines":     "Motores (%d)",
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
	"language.default":          "Predefinido",
	"language.any":              "Qualquer idioma",
	"language.instance_default": "Predefinição da instância",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Seguir o sistema",
	"theme.light":       "Claro",
	"theme.dark":        "Escuro",

	// Preferences form.
	"preferences.intro":            "Guardado apenas neste dispositivo, num cookie assinado. Nada é enviado para um servidor que controlemos e não existe conta.",
	"preferences.saved":            "Preferências guardadas.",
	"preferences.save":             "Guardar preferências",
	"preferences.reset":            "Repor predefinições",
	"preferences.back":             "Voltar à pesquisa",
	"preferences.default_category": "Categoria predefinida",
	"preferences.form_method":      "Método do formulário de pesquisa",
	"preferences.method_get":       "GET — URL partilháveis",
	"preferences.method_post":      "POST — mantém as consultas fora dos URL e dos registos",
	"preferences.cookie_note":      "Cookies nesta instância: %s — o único que definimos. Está assinado com HMAC, por isso editá-lo invalida-o em vez de alterar as suas definições.",

	// About page.
	"about.title":            "Acerca",
	"about.intro":            "Um metamotor de pesquisa: uma consulta, muitos motores, uma resposta combinada e reordenada. Sem conta, sem perfil, sem publicidade.",
	"about.version":          "Versão",
	"about.build":            "Compilação",
	"about.uptime":           "Tempo de atividade",
	"about.licence":          "Licença",
	"about.formats":          "Formatos de saída",
	"about.engines_summary":  "%d integrados, %d ativos",
	"about.privacy_heading":  "O que faz com a sua consulta",
	"about.privacy_routing":  "É enviada aos motores que servem a categoria pedida — e a mais nada.",
	"about.privacy_memory":   "Nada é escrito em disco; os contadores por motor ficam em memória e são repostos ao reiniciar.",
	"about.privacy_cookie":   "Não é definido nenhum cookie, a menos que guarde preferências, e esse cookie está assinado.",
	"about.privacy_tracking": "Os links dos resultados são limpos de parâmetros de rastreio antes de serem mostrados.",
	"about.by_category":      "Motores por categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Créditos",
	"about.credits_text":     "Uma implementação independente em Go inspirada no SearXNG (AGPL-3.0-or-later). O conhecimento sobre pedidos e análise dos motores foi portado de lá; a implementação em Go é original. Esta instância é distribuída sob a mesma licença.",

	// Footer links.
	"footer.preferences": "preferências",
	"footer.about":       "acerca",
	"footer.config":      "configuração",
	"footer.stats":       "estatísticas",
	"footer.search":      "pesquisar",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var italianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cerca",
	"common.home":        "Pagina iniziale",
	"common.preferences": "Preferenze",
	"common.categories":  "Categorie",
	"common.engines":     "Motori",

	// Home page.
	"index.placeholder":  "Cerca sul web senza essere tracciato",
	"index.tagline":      "Cerca sul web.",
	"index.tagline_note": "Nessun profilo, nessun tracciamento, nessuna pubblicità.",
	"index.stats":        "%d motori · %d categorie · output JSON, CSV e RSS",

	// Results.
	"results.count":             "%d risultati",
	"results.count_one":         "%d risultato",
	"results.showing":           "mostrati %d di %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motori non disponibili",
	"results.unavailable_one":   "%d motore non disponibile",
	"results.unavailable_title": "Questi motori non hanno risposto",
	"results.answer":            "Risposta",
	"results.none":              "Nessun risultato.",
	"results.none_hint":         "Prova una formulazione diversa, un'altra categoria o meno filtri.",
	"results.did_you_mean":      "Intendevi %s?",
	"results.pagination":        "Paginazione",
	"results.previous":          "Precedente",
	"results.next":              "Successivo",
	"results.page":              "Pagina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervallo di tempo",
	"sidebar.safe_search": "Ricerca sicura",
	"sidebar.language":    "Lingua",
	"sidebar.engines":     "Motori (%d)",
	"sidebar.timings":     "Tempi di risposta",

	// Time range filter.
	"time_range.any":   "Qualsiasi periodo",
	"time_range.day":   "Ultimo giorno",
	"time_range.week":  "Ultima settimana",
	"time_range.month": "Ultimo mese",
	"time_range.year":  "Ultimo anno",

	// Safe search filter.
	"safe_search.off":      "Disattivata",
	"safe_search.moderate": "Moderata",
	"safe_search.strict":   "Stretta",

	// Language picker.
	"language.default":          "Predefinita",
	"language.any":              "Qualsiasi lingua",
	"language.instance_default": "Predefinita dell'istanza",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Segui il sistema",
	"theme.light":       "Chiaro",
	"theme.dark":        "Scuro",

	// Preferences form.
	"preferences.intro":            "Salvate solo su questo dispositivo, in un cookie firmato. Nulla viene inviato a un server che controlliamo e non esiste un account.",
	"preferences.saved":            "Preferenze salvate.",
	"preferences.save":             "Salva preferenze",
	"preferences.reset":            "Ripristina i valori predefiniti",
	"preferences.back":             "Torna alla ricerca",
	"preferences.default_category": "Categoria predefinita",
	"preferences.form_method":      "Metodo del modulo di ricerca",
	"preferences.method_get":       "GET — URL condivisibili",
	"preferences.method_post":      "POST — tiene le query fuori dagli URL e dai log",
	"preferences.cookie_note":      "Cookie su questa istanza: %s — l'unico che impostiamo. È firmato con HMAC: modificarlo lo invalida invece di cambiare le tue impostazioni.",

	// About page.
	"about.title":            "Informazioni",
	"about.intro":            "Un metamotore di ricerca: una query, molti motori, una sola risposta unita e riordinata. Nessun account, nessun profilo, nessuna pubblicità.",
	"about.version":          "Versione",
	"about.build":            "Compilazione",
	"about.uptime":           "Tempo di attività",
	"about.licence":          "Licenza",
	"about.formats":          "Formati di output",
	"about.engines_summary":  "%d inclusi, %d attivi",
	"about.privacy_heading":  "Cosa fa con la tua query",
	"about.privacy_routing":  "Viene inviata ai motori che servono la categoria richiesta — a nient'altro.",
	"about.privacy_memory":   "Niente viene scritto su disco; i contatori per motore vivono in memoria e si azzerano al riavvio.",
	"about.privacy_cookie":   "Nessun cookie viene impostato, a meno che tu non salvi le preferenze, e quel cookie è firmato.",
	"about.privacy_tracking": "I link dei risultati vengono ripuliti dai parametri di tracciamento prima di essere mostrati.",
	"about.by_category":      "Motori per categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Crediti",
	"about.credits_text":     "Un'implementazione indipendente in Go ispirata a SearXNG (AGPL-3.0-or-later). La conoscenza delle richieste e dell'analisi dei motori è stata portata da lì; l'implementazione in Go è originale. Questa istanza è distribuita con la stessa licenza.",

	// Footer links.
	"footer.preferences": "preferenze",
	"footer.about":       "informazioni",
	"footer.config":      "configurazione",
	"footer.stats":       "statistiche",
	"footer.search":      "cerca",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var russianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Найти",
	"common.home":        "Главная",
	"common.preferences": "Настройки",
	"common.categories":  "Категории",
	"common.engines":     "Поисковые системы",

	// Home page.
	"index.placeholder":  "Ищите в интернете без слежки",
	"index.tagline":      "Поиск в интернете.",
	"index.tagline_note": "Ни профиля, ни отслеживания, ни рекламы.",
	"index.stats":        "%d поисковых систем · %d категорий · вывод в JSON, CSV и RSS",

	// Results. The count keys carry the general (many) form: a caller that only
	// knows two forms must still read correctly for every count. The few and
	// many forms are in pluralOverrides at the end of this file.
	"results.count":             "%d результатов",
	"results.count_one":         "%d результат",
	"results.showing":           "показано %d из %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d поисковых систем недоступно",
	"results.unavailable_one":   "%d поисковая система недоступна",
	"results.unavailable_title": "Эти системы не ответили",
	"results.answer":            "Ответ",
	"results.none":              "Результатов нет.",
	"results.none_hint":         "Попробуйте другую формулировку, другую категорию или меньше фильтров.",
	"results.did_you_mean":      "Возможно, вы искали %s?",
	"results.pagination":        "Постраничная навигация",
	"results.previous":          "Назад",
	"results.next":              "Далее",
	"results.page":              "Страница %d",

	// Sidebar headings.
	"sidebar.time_range":  "Период",
	"sidebar.safe_search": "Безопасный поиск",
	"sidebar.language":    "Язык",
	"sidebar.engines":     "Поисковые системы (%d)",
	"sidebar.timings":     "Время ответа",

	// Time range filter.
	"time_range.any":   "За всё время",
	"time_range.day":   "За сутки",
	"time_range.week":  "За неделю",
	"time_range.month": "За месяц",
	"time_range.year":  "За год",

	// Safe search filter.
	"safe_search.off":      "Выключен",
	"safe_search.moderate": "Умеренный",
	"safe_search.strict":   "Строгий",

	// Language picker.
	"language.default":          "По умолчанию",
	"language.any":              "Любой язык",
	"language.instance_default": "По умолчанию в экземпляре",

	// Theme.
	"preferences.theme": "Тема",
	"theme.auto":        "Как в системе",
	"theme.light":       "Светлая",
	"theme.dark":        "Тёмная",

	// Preferences form.
	"preferences.intro":            "Хранится только на этом устройстве, в подписанной cookie. Ничего не отправляется на контролируемый нами сервер, и учётной записи нет.",
	"preferences.saved":            "Настройки сохранены.",
	"preferences.save":             "Сохранить настройки",
	"preferences.reset":            "Сбросить настройки",
	"preferences.back":             "Вернуться к поиску",
	"preferences.default_category": "Категория по умолчанию",
	"preferences.form_method":      "Метод формы поиска",
	"preferences.method_get":       "GET — ссылками можно делиться",
	"preferences.method_post":      "POST — запросы не попадают в адреса и журналы",
	"preferences.cookie_note":      "Cookie на этом сервере: %s — единственная, которую мы ставим. Она подписана HMAC, поэтому её изменение делает cookie недействительной, а не меняет ваши настройки.",

	// About page.
	"about.title":            "О проекте",
	"about.intro":            "Метапоисковик: один запрос, много поисковых систем, один объединённый и пересортированный ответ. Без учётной записи, без профиля, без рекламы.",
	"about.version":          "Версия",
	"about.build":            "Сборка",
	"about.uptime":           "Время работы",
	"about.licence":          "Лицензия",
	"about.formats":          "Форматы вывода",
	"about.engines_summary":  "Встроено %d, включено %d",
	"about.privacy_heading":  "Что происходит с вашим запросом",
	"about.privacy_routing":  "Он отправляется только тем системам, которые обслуживают запрошенную категорию, — и никуда больше.",
	"about.privacy_memory":   "На диск ничего не записывается; счётчики по системам живут в памяти и сбрасываются при перезапуске.",
	"about.privacy_cookie":   "Cookie не ставится, если вы не сохраните настройки, и эта cookie подписана.",
	"about.privacy_tracking": "Из ссылок в результатах перед показом удаляются параметры отслеживания.",
	"about.by_category":      "Поисковые системы по категориям",
	"about.col_category":     "Категория",
	"about.credits":          "Благодарности",
	"about.credits_text":     "Независимая реализация на Go, вдохновлённая SearXNG (AGPL-3.0-or-later). Знания о запросах и разборе ответов поисковых систем перенесены оттуда; реализация на Go оригинальна. Этот экземпляр распространяется под той же лицензией.",

	// Footer links.
	"footer.preferences": "настройки",
	"footer.about":       "о проекте",
	"footer.config":      "конфигурация",
	"footer.stats":       "статистика",
	"footer.search":      "поиск",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var turkishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Ara",
	"common.home":        "Ana sayfa",
	"common.preferences": "Tercihler",
	"common.categories":  "Kategoriler",
	"common.engines":     "Motorlar",

	// Home page.
	"index.placeholder":  "İzlenmeden web'de arama yapın",
	"index.tagline":      "Web'de arayın.",
	"index.tagline_note": "Profil yok, izleme yok, reklam yok.",
	"index.stats":        "%d motor · %d kategori · JSON, CSV ve RSS çıktısı",

	// Results.
	"results.count":             "%d sonuç",
	"results.count_one":         "%d sonuç",
	"results.showing":           "%d / %d gösteriliyor",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motor kullanılamıyor",
	"results.unavailable_one":   "%d motor kullanılamıyor",
	"results.unavailable_title": "Bu motorlar yanıt vermedi",
	"results.answer":            "Yanıt",
	"results.none":              "Sonuç yok.",
	"results.none_hint":         "Farklı bir ifade, başka bir kategori veya daha az filtre deneyin.",
	"results.did_you_mean":      "%s mi demek istediniz?",
	"results.pagination":        "Sayfalama",
	"results.previous":          "Önceki",
	"results.next":              "Sonraki",
	"results.page":              "Sayfa %d",

	// Sidebar headings.
	"sidebar.time_range":  "Zaman aralığı",
	"sidebar.safe_search": "Güvenli arama",
	"sidebar.language":    "Dil",
	"sidebar.engines":     "Motorlar (%d)",
	"sidebar.timings":     "Süreler",

	// Time range filter.
	"time_range.any":   "Herhangi bir zaman",
	"time_range.day":   "Son gün",
	"time_range.week":  "Son hafta",
	"time_range.month": "Son ay",
	"time_range.year":  "Son yıl",

	// Safe search filter.
	"safe_search.off":      "Kapalı",
	"safe_search.moderate": "Orta",
	"safe_search.strict":   "Katı",

	// Language picker.
	"language.default":          "Varsayılan",
	"language.any":              "Herhangi bir dil",
	"language.instance_default": "Sunucu varsayılanı",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Sistemle aynı",
	"theme.light":       "Açık",
	"theme.dark":        "Koyu",

	// Preferences form.
	"preferences.intro":            "Yalnızca bu cihazda, imzalı bir çerezde saklanır. Denetlediğimiz bir sunucuya hiçbir şey gönderilmez ve hesap yoktur.",
	"preferences.saved":            "Tercihler kaydedildi.",
	"preferences.save":             "Tercihleri kaydet",
	"preferences.reset":            "Varsayılanlara dön",
	"preferences.back":             "Aramaya dön",
	"preferences.default_category": "Varsayılan kategori",
	"preferences.form_method":      "Arama formu yöntemi",
	"preferences.method_get":       "GET — paylaşılabilir adresler",
	"preferences.method_post":      "POST — sorguları adreslerden ve günlüklerden uzak tutar",
	"preferences.cookie_note":      "Bu sunucudaki çerezler: %s — ayarladığımız tek çerez bu. HMAC ile imzalanmıştır; düzenlemek ayarlarınızı değiştirmez, çerezi geçersiz kılar.",

	// About page.
	"about.title":            "Hakkında",
	"about.intro":            "Bir meta arama motoru: tek sorgu, birçok motor, birleştirilmiş ve yeniden sıralanmış tek yanıt. Hesap yok, profil yok, reklam yok.",
	"about.version":          "Sürüm",
	"about.build":            "Derleme",
	"about.uptime":           "Çalışma süresi",
	"about.licence":          "Lisans",
	"about.formats":          "Çıktı biçimleri",
	"about.engines_summary":  "%d derlenmiş, %d etkin",
	"about.privacy_heading":  "Sorgunuzla ne yapılır",
	"about.privacy_routing":  "Yalnızca istenen kategoriyi sunan motorlara gönderilir — başka hiçbir yere.",
	"about.privacy_memory":   "Diske hiçbir şey yazılmaz; motor başına sayaçlar bellekte tutulur ve yeniden başlatmada sıfırlanır.",
	"about.privacy_cookie":   "Tercihleri kaydetmediğiniz sürece çerez ayarlanmaz ve o çerez imzalıdır.",
	"about.privacy_tracking": "Sonuç bağlantıları gösterilmeden önce izleme parametrelerinden arındırılır.",
	"about.by_category":      "Kategoriye göre motorlar",
	"about.col_category":     "Kategori",
	"about.credits":          "Katkılar",
	"about.credits_text":     "SearXNG'den (AGPL-3.0-or-later) esinlenen bağımsız bir Go uygulaması. Motor istekleri ve ayrıştırma bilgisi oradan taşındı; Go uygulaması özgündür. Bu sunucu aynı lisansla dağıtılır.",

	// Footer links.
	"footer.preferences": "tercihler",
	"footer.about":       "hakkında",
	"footer.config":      "yapılandırma",
	"footer.stats":       "istatistikler",
	"footer.search":      "ara",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var indonesianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cari",
	"common.home":        "Beranda",
	"common.preferences": "Preferensi",
	"common.categories":  "Kategori",
	"common.engines":     "Mesin pencari",

	// Home page.
	"index.placeholder":  "Telusuri web tanpa dilacak",
	"index.tagline":      "Telusuri web.",
	"index.tagline_note": "Tanpa profil, tanpa pelacakan, tanpa iklan.",
	"index.stats":        "%d mesin pencari · %d kategori · keluaran JSON, CSV, dan RSS",

	// Results.
	"results.count":             "%d hasil",
	"results.count_one":         "%d hasil",
	"results.showing":           "menampilkan %d dari %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d mesin pencari tidak tersedia",
	"results.unavailable_one":   "%d mesin pencari tidak tersedia",
	"results.unavailable_title": "Mesin pencari ini tidak menjawab",
	"results.answer":            "Jawaban",
	"results.none":              "Tidak ada hasil.",
	"results.none_hint":         "Coba kata lain, kategori lain, atau kurangi filter.",
	"results.did_you_mean":      "Maksud Anda %s?",
	"results.pagination":        "Penomoran halaman",
	"results.previous":          "Sebelumnya",
	"results.next":              "Berikutnya",
	"results.page":              "Halaman %d",

	// Sidebar headings.
	"sidebar.time_range":  "Rentang waktu",
	"sidebar.safe_search": "Penelusuran aman",
	"sidebar.language":    "Bahasa",
	"sidebar.engines":     "Mesin pencari (%d)",
	"sidebar.timings":     "Waktu respons",

	// Time range filter.
	"time_range.any":   "Kapan saja",
	"time_range.day":   "Hari terakhir",
	"time_range.week":  "Minggu terakhir",
	"time_range.month": "Bulan terakhir",
	"time_range.year":  "Tahun terakhir",

	// Safe search filter.
	"safe_search.off":      "Mati",
	"safe_search.moderate": "Sedang",
	"safe_search.strict":   "Ketat",

	// Language picker.
	"language.default":          "Bawaan",
	"language.any":              "Bahasa apa saja",
	"language.instance_default": "Bawaan instans",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Ikuti sistem",
	"theme.light":       "Terang",
	"theme.dark":        "Gelap",

	// Preferences form.
	"preferences.intro":            "Hanya disimpan di perangkat ini, dalam cookie bertanda tangan. Tidak ada yang dikirim ke server yang kami kendalikan dan tidak ada akun.",
	"preferences.saved":            "Preferensi disimpan.",
	"preferences.save":             "Simpan preferensi",
	"preferences.reset":            "Kembalikan ke bawaan",
	"preferences.back":             "Kembali ke pencarian",
	"preferences.default_category": "Kategori bawaan",
	"preferences.form_method":      "Metode formulir pencarian",
	"preferences.method_get":       "GET — URL dapat dibagikan",
	"preferences.method_post":      "POST — menjaga kueri dari URL dan log",
	"preferences.cookie_note":      "Cookie di instans ini: %s — satu-satunya yang kami setel. Ditandatangani dengan HMAC, jadi mengubahnya membuatnya tidak berlaku, bukan mengubah pengaturan Anda.",

	// About page.
	"about.title":            "Tentang",
	"about.intro":            "Mesin meta pencari: satu kueri, banyak mesin, satu jawaban yang digabung dan diperingkat ulang. Tanpa akun, tanpa profil, tanpa iklan.",
	"about.version":          "Versi",
	"about.build":            "Build",
	"about.uptime":           "Waktu aktif",
	"about.licence":          "Lisensi",
	"about.formats":          "Format keluaran",
	"about.engines_summary":  "%d tertanam, %d aktif",
	"about.privacy_heading":  "Apa yang terjadi dengan kueri Anda",
	"about.privacy_routing":  "Kueri dikirim ke mesin yang melayani kategori yang diminta — tidak ke mana pun selain itu.",
	"about.privacy_memory":   "Tidak ada yang ditulis ke disk; penghitung per mesin disimpan di memori dan direset saat mulai ulang.",
	"about.privacy_cookie":   "Tidak ada cookie yang disetel kecuali Anda menyimpan preferensi, dan cookie itu bertanda tangan.",
	"about.privacy_tracking": "Tautan hasil dibersihkan dari parameter pelacakan sebelum ditampilkan.",
	"about.by_category":      "Mesin pencari menurut kategori",
	"about.col_category":     "Kategori",
	"about.credits":          "Kredit",
	"about.credits_text":     "Implementasi Go independen yang terinspirasi SearXNG (AGPL-3.0-or-later). Pengetahuan tentang permintaan dan penguraian mesin diambil dari sana; implementasi Go-nya asli. Instans ini didistribusikan di bawah lisensi yang sama.",

	// Footer links.
	"footer.preferences": "preferensi",
	"footer.about":       "tentang",
	"footer.config":      "konfigurasi",
	"footer.stats":       "statistik",
	"footer.search":      "cari",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

var dutchCatalogue = catalogue{
	// Shared words.
	"common.search":      "Zoeken",
	"common.home":        "Startpagina",
	"common.preferences": "Voorkeuren",
	"common.categories":  "Categorieën",
	"common.engines":     "Zoekmachines",

	// Home page.
	"index.placeholder":  "Zoek op het web zonder gevolgd te worden",
	"index.tagline":      "Zoek op het web.",
	"index.tagline_note": "Geen profiel, geen tracking, geen advertenties.",
	"index.stats":        "%d zoekmachines · %d categorieën · uitvoer als JSON, CSV en RSS",

	// Results.
	"results.count":             "%d resultaten",
	"results.count_one":         "%d resultaat",
	"results.showing":           "%d van %d getoond",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d zoekmachines niet beschikbaar",
	"results.unavailable_one":   "%d zoekmachine niet beschikbaar",
	"results.unavailable_title": "Deze zoekmachines hebben niet geantwoord",
	"results.answer":            "Antwoord",
	"results.none":              "Geen resultaten.",
	"results.none_hint":         "Probeer een andere formulering, een andere categorie of minder filters.",
	"results.did_you_mean":      "Bedoelde je %s?",
	"results.pagination":        "Paginering",
	"results.previous":          "Vorige",
	"results.next":              "Volgende",
	"results.page":              "Pagina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Periode",
	"sidebar.safe_search": "Veilig zoeken",
	"sidebar.language":    "Taal",
	"sidebar.engines":     "Zoekmachines (%d)",
	"sidebar.timings":     "Responstijden",

	// Time range filter.
	"time_range.any":   "Elke periode",
	"time_range.day":   "Afgelopen dag",
	"time_range.week":  "Afgelopen week",
	"time_range.month": "Afgelopen maand",
	"time_range.year":  "Afgelopen jaar",

	// Safe search filter.
	"safe_search.off":      "Uit",
	"safe_search.moderate": "Gemiddeld",
	"safe_search.strict":   "Strikt",

	// Language picker.
	"language.default":          "Standaard",
	"language.any":              "Elke taal",
	"language.instance_default": "Standaard van deze instantie",

	// Theme.
	"preferences.theme": "Thema",
	"theme.auto":        "Volg het systeem",
	"theme.light":       "Licht",
	"theme.dark":        "Donker",

	// Preferences form.
	"preferences.intro":            "Alleen op dit apparaat opgeslagen, in een ondertekende cookie. Er wordt niets naar een server die wij beheren gestuurd en er is geen account.",
	"preferences.saved":            "Voorkeuren opgeslagen.",
	"preferences.save":             "Voorkeuren opslaan",
	"preferences.reset":            "Terug naar standaardwaarden",
	"preferences.back":             "Terug naar zoeken",
	"preferences.default_category": "Standaardcategorie",
	"preferences.form_method":      "Methode van het zoekformulier",
	"preferences.method_get":       "GET — deelbare URL's",
	"preferences.method_post":      "POST — houdt zoekopdrachten uit URL's en logs",
	"preferences.cookie_note":      "Cookies op deze instantie: %s — de enige die we zetten. Hij is met HMAC ondertekend, dus aanpassen maakt hem ongeldig in plaats van je instellingen te wijzigen.",

	// About page.
	"about.title":            "Over",
	"about.intro":            "Een meta-zoekmachine: één zoekopdracht, veel zoekmachines, één samengevoegd en opnieuw gerangschikt antwoord. Geen account, geen profiel, geen advertenties.",
	"about.version":          "Versie",
	"about.build":            "Build",
	"about.uptime":           "Looptijd",
	"about.licence":          "Licentie",
	"about.formats":          "Uitvoerformaten",
	"about.engines_summary":  "%d ingebouwd, %d actief",
	"about.privacy_heading":  "Wat er met je zoekopdracht gebeurt",
	"about.privacy_routing":  "Hij wordt naar de zoekmachines gestuurd die de gevraagde categorie bedienen — en nergens anders heen.",
	"about.privacy_memory":   "Er wordt niets naar schijf geschreven; tellers per zoekmachine staan in het geheugen en worden bij een herstart gereset.",
	"about.privacy_cookie":   "Er wordt geen cookie gezet tenzij je voorkeuren opslaat, en die cookie is ondertekend.",
	"about.privacy_tracking": "Links in resultaten worden van trackingparameters ontdaan voordat ze worden getoond.",
	"about.by_category":      "Zoekmachines per categorie",
	"about.col_category":     "Categorie",
	"about.credits":          "Credits",
	"about.credits_text":     "Een onafhankelijke Go-implementatie, geïnspireerd op SearXNG (AGPL-3.0-or-later). Kennis over verzoeken en parsers van zoekmachines is daaruit overgenomen; de Go-implementatie is origineel. Deze instantie wordt onder dezelfde licentie verspreid.",

	// Footer links.
	"footer.preferences": "voorkeuren",
	"footer.about":       "over",
	"footer.config":      "configuratie",
	"footer.stats":       "statistieken",
	"footer.search":      "zoeken",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// pluralOverrides holds the plural forms that do not fit the two-form message
// catalogue: the Slavic "few" (2-4 items) and an explicit "many". They live
// apart from catalogues because every catalogue there must carry exactly the
// English key set, and these keys are Russian-only — English has no key to
// mirror them with. Bundle.Plural finds them by prefix (plural_few.<key>,
// plural_many.<key>); Bundle.PluralMany takes them by name.
//
// Only a locale whose plural rule has a third form belongs here: the tests
// reject an override for a locale that cannot select it, or one without a %d
// verb.
var pluralOverrides = map[string]catalogue{
	"ru": {
		"plural_few.results.count":        "%d результата",
		"plural_many.results.count":       "%d результатов",
		"plural_few.results.unavailable":  "%d поисковые системы недоступны",
		"plural_many.results.unavailable": "%d поисковых систем недоступно",
	},
	// Polish and Czech take the same Slavic one/few/many split, so their base
	// catalogues carry the general (many) form — "%d wyników", "%d výsledků" —
	// and the few form for 2–4 is spelled out here. See registerExtraPluralRules
	// in catalog_extra.go for the counts where the Russian rule and the Polish
	// and Czech CLDR rules disagree.
	"pl": {
		"plural_few.results.count":        "%d wyniki",
		"plural_many.results.count":       "%d wyników",
		"plural_few.results.unavailable":  "%d wyszukiwarki niedostępne",
		"plural_many.results.unavailable": "%d wyszukiwarek niedostępnych",
	},
	"cs": {
		"plural_few.results.count":        "%d výsledky",
		"plural_many.results.count":       "%d výsledků",
		"plural_few.results.unavailable":  "%d vyhledávače nedostupné",
		"plural_many.results.unavailable": "%d vyhledávačů nedostupných",
	},
}
