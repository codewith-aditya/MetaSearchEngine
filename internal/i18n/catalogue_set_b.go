package i18n

// This file carries ten more catalogues, the set "b": eu, fi, fil, ga, gl, he,
// hr, hu, ia and lt. It is data only. The lookup logic stays in i18n.go, the
// formatting tables stay in formats.go, and the English reference the keys and
// their order are taken from stays in catalog.go.
//
// Translation policy is catalog.go's: only user-visible UI text lives here,
// product names and output-format labels (JSON, CSV, RSS, OpenSearch) stay as
// they are, and a term that would have to be guessed was kept close to the
// English rather than invented.
//
// Two things worth knowing before editing a value below:
//
//   - eu, hu and fil have no singular/plural contrast on a counted noun in this
//     register, so results.count and results.count_one carry the same wording
//     with the same noun — the general form has to read correctly for every
//     count, exactly as the Chinese and Turkish catalogues do it. ga and lt do
//     inflect (toradh/torthaí, rezultatas/rezultatų) and use different forms.
//   - he is written in Hebrew script and is right-to-left. A template keeps its
//     ASCII placeholders and its Latin technical tokens (JSON, CSV, RSS, GET,
//     POST, HMAC) in the order the English has them; a bidi algorithm renders
//     them correctly inside the Hebrew sentence, so no control characters are
//     inserted here.

// basqueCatalogue is the Basque UI text.
var basqueCatalogue = catalogue{
	// Shared words.
	"common.search":      "Bilatu",
	"common.home":        "Hasiera",
	"common.preferences": "Hobespenak",
	"common.categories":  "Kategoriak",
	"common.engines":     "Motorrak",

	// Home page.
	"index.placeholder":  "Bilatu sarean inork jarraitu gabe",
	"index.tagline":      "Bilatu sarean.",
	"index.tagline_note": "Profilerik ez, jarraipenik ez, iragarkirik ez.",
	"index.stats":        "%d motor · %d kategoria · JSON, CSV eta RSS irteera",

	// Results.
	"results.count":             "%d emaitza",
	"results.count_one":         "%d emaitza",
	"results.showing":           "%d / %d erakusten",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motor ez dago erabilgarri",
	"results.unavailable_one":   "%d motor ez dago erabilgarri",
	"results.unavailable_title": "Motor hauek ez dute erantzun",
	"results.answer":            "Erantzuna",
	"results.none":              "Emaitzarik ez.",
	"results.none_hint":         "Saiatu beste hitz batzuekin, beste kategoria batekin edo iragazki gutxiagorekin.",
	"results.did_you_mean":      "%s esan nahi zenuen?",
	"results.pagination":        "Orrialdekatzea",
	"results.previous":          "Aurrekoa",
	"results.next":              "Hurrengoa",
	"results.page":              "%d. orrialdea",

	// Sidebar headings.
	"sidebar.time_range":  "Denbora-tartea",
	"sidebar.safe_search": "Bilaketa segurua",
	"sidebar.language":    "Hizkuntza",
	"sidebar.engines":     "Motorrak (%d)",
	"sidebar.timings":     "Erantzun-denborak",

	// Time range filter.
	"time_range.any":   "Edozein momentutan",
	"time_range.day":   "Azken eguna",
	"time_range.week":  "Azken astea",
	"time_range.month": "Azken hilabetea",
	"time_range.year":  "Azken urtea",

	// Safe search filter.
	"safe_search.off":      "Desaktibatuta",
	"safe_search.moderate": "Neurrizkoa",
	"safe_search.strict":   "Zorrotza",

	// Language picker.
	"language.default":          "Lehenetsia",
	"language.any":              "Edozein hizkuntza",
	"language.instance_default": "Instantziaren lehenetsia",

	// Theme.
	"preferences.theme": "Gaia",
	"theme.auto":        "Sistemari jarraitu",
	"theme.light":       "Argia",
	"theme.dark":        "Iluna",

	// Preferences form.
	"preferences.intro":            "Gailu honetan bakarrik gordetzen da, sinatutako cookie batean. Ez da ezer bidaltzen guk kontrolatzen dugun zerbitzari batera, eta ez dago konturik.",
	"preferences.saved":            "Hobespenak gordeta.",
	"preferences.save":             "Gorde hobespenak",
	"preferences.reset":            "Berrezarri lehenespenak",
	"preferences.back":             "Itzuli bilaketara",
	"preferences.default_category": "Kategoria lehenetsia",
	"preferences.form_method":      "Bilaketa-formularioaren metodoa",
	"preferences.method_get":       "GET — parteka daitezkeen URLak",
	"preferences.method_post":      "POST — kontsultak URLetatik eta erregistroetatik kanpo uzten ditu",
	"preferences.cookie_note":      "Instantzia honetako cookieak: %s — guk ezartzen dugun bakarra. HMAC bidez sinatuta dago, beraz haren edizioak baliogabetu egiten du zure ezarpenak aldatu beharrean.",

	// About page.
	"about.title":            "Honi buruz",
	"about.intro":            "Metabilatzaile bat: kontsulta bat, motor asko, erantzun bakarra bateratua eta birsailkatua. Konturik ez, profilerik ez, iragarkirik ez.",
	"about.version":          "Bertsioa",
	"about.build":            "Konpilazioa",
	"about.uptime":           "Iraupena",
	"about.licence":          "Lizentzia",
	"about.formats":          "Irteera-formatuak",
	"about.engines_summary":  "%d konpilatuta, %d gaituta",
	"about.privacy_heading":  "Zer egiten du zure kontsultarekin",
	"about.privacy_routing":  "Eskatutako kategoria eskaintzen duten motorrei bidaltzen zaie — besteri ez.",
	"about.privacy_memory":   "Ez da ezer diskoan idazten; motor bakoitzeko kontagailuak memorian daude eta berrabiaraztean zerora itzultzen dira.",
	"about.privacy_cookie":   "Ez da cookierik ezartzen hobespenak gordetzen ez badituzu, eta cookie hori sinatuta dago.",
	"about.privacy_tracking": "Emaitzen estekak jarraipen-parametroetatik garbitzen dira erakutsi aurretik.",
	"about.by_category":      "Motorrak kategoriaren arabera",
	"about.col_category":     "Kategoria",
	"about.credits":          "Kredituak",
	"about.credits_text":     "SearXNG (AGPL-3.0-or-later) proiektuan inspiratutako Go inplementazio independentea. Motorren eskaeren eta analisiaren ezagutza hortik ekarri da; Go inplementazioa jatorrizkoa da. Instantzia hau lizentzia beraren pean banatzen da.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "hobespenak",
	"footer.about":       "honi buruz",
	"footer.config":      "konfigurazioa",
	"footer.stats":       "estatistikak",
	"footer.search":      "bilatu",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// finnishCatalogue is the Finnish UI text.
var finnishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Hae",
	"common.home":        "Etusivu",
	"common.preferences": "Asetukset",
	"common.categories":  "Kategoriat",
	"common.engines":     "Hakukoneet",

	// Home page.
	"index.placeholder":  "Hae verkosta ilman seurantaa",
	"index.tagline":      "Hae verkosta.",
	"index.tagline_note": "Ei profiilia, ei seurantaa, ei mainoksia.",
	"index.stats":        "%d hakukonetta · %d kategoriaa · JSON-, CSV- ja RSS-tuloste",

	// Results.
	"results.count":             "%d tulosta",
	"results.count_one":         "%d tulos",
	"results.showing":           "näytetään %d / %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d hakukonetta ei vastaa",
	"results.unavailable_one":   "%d hakukone ei vastaa",
	"results.unavailable_title": "Nämä hakukoneet eivät vastanneet",
	"results.answer":            "Vastaus",
	"results.none":              "Ei tuloksia.",
	"results.none_hint":         "Kokeile toista sanamuotoa, toista kategoriaa tai vähemmän suodattimia.",
	"results.did_you_mean":      "Tarkoititko %s?",
	"results.pagination":        "Sivutus",
	"results.previous":          "Edellinen",
	"results.next":              "Seuraava",
	"results.page":              "Sivu %d",

	// Sidebar headings.
	"sidebar.time_range":  "Aikaväli",
	"sidebar.safe_search": "Turvallinen haku",
	"sidebar.language":    "Kieli",
	"sidebar.engines":     "Hakukoneet (%d)",
	"sidebar.timings":     "Vasteajat",

	// Time range filter.
	"time_range.any":   "Milloin tahansa",
	"time_range.day":   "Viime vuorokausi",
	"time_range.week":  "Viime viikko",
	"time_range.month": "Viime kuukausi",
	"time_range.year":  "Viime vuosi",

	// Safe search filter.
	"safe_search.off":      "Pois",
	"safe_search.moderate": "Kohtalainen",
	"safe_search.strict":   "Tiukka",

	// Language picker.
	"language.default":          "Oletus",
	"language.any":              "Mikä tahansa kieli",
	"language.instance_default": "Instanssin oletus",

	// Theme.
	"preferences.theme": "Teema",
	"theme.auto":        "Seuraa järjestelmää",
	"theme.light":       "Vaalea",
	"theme.dark":        "Tumma",

	// Preferences form.
	"preferences.intro":            "Tallennetaan vain tähän laitteeseen, allekirjoitettuun evästeeseen. Mitään ei lähetetä meidän hallitsemallemme palvelimelle, eikä tiliä ole.",
	"preferences.saved":            "Asetukset tallennettu.",
	"preferences.save":             "Tallenna asetukset",
	"preferences.reset":            "Palauta oletukset",
	"preferences.back":             "Takaisin hakuun",
	"preferences.default_category": "Oletuskategoria",
	"preferences.form_method":      "Hakulomakkeen menetelmä",
	"preferences.method_get":       "GET — jaettavat verkko-osoitteet",
	"preferences.method_post":      "POST — pitää haut poissa osoitteista ja lokeista",
	"preferences.cookie_note":      "Tämän instanssin evästeet: %s — ainoa, jonka asetamme. Se on allekirjoitettu HMACilla, joten sen muokkaaminen mitätöi sen sen sijaan että se muuttaisi asetuksiasi.",

	// About page.
	"about.title":            "Tietoja",
	"about.intro":            "Metahakukone: yksi haku, monta hakukonetta, yksi yhdistetty ja uudelleen järjestetty vastaus. Ei tiliä, ei profiilia, ei mainontaa.",
	"about.version":          "Versio",
	"about.build":            "Koontiversio",
	"about.uptime":           "Käyttöaika",
	"about.licence":          "Lisenssi",
	"about.formats":          "Tulostemuodot",
	"about.engines_summary":  "%d sisäänrakennettu, %d käytössä",
	"about.privacy_heading":  "Mitä hakusi kanssa tapahtuu",
	"about.privacy_routing":  "Se lähetetään vain hakukoneille, jotka tarjoavat pyydetyn kategorian — ei muualle.",
	"about.privacy_memory":   "Levylle ei kirjoiteta mitään; hakukonekohtaiset laskurit ovat muistissa ja nollautuvat uudelleenkäynnistyksessä.",
	"about.privacy_cookie":   "Evästettä ei aseteta, ellet tallenna asetuksia, ja se eväste on allekirjoitettu.",
	"about.privacy_tracking": "Tuloslinkeistä poistetaan seurantaparametrit ennen näyttämistä.",
	"about.by_category":      "Hakukoneet kategorioittain",
	"about.col_category":     "Kategoria",
	"about.credits":          "Kiitokset",
	"about.credits_text":     "Itsenäinen Go-toteutus, jonka innoittajana on SearXNG (AGPL-3.0-or-later). Tieto hakukoneiden pyynnöistä ja jäsentämisestä on siirretty sieltä; Go-toteutus on omaperäinen. Tämä instanssi jaetaan samalla lisenssillä.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "asetukset",
	"footer.about":       "tietoja",
	"footer.config":      "määritykset",
	"footer.stats":       "tilastot",
	"footer.search":      "haku",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// filipinoCatalogue is the Filipino UI text.
//
// Filipino does not mark plurality on a counted noun, so results.count and
// results.count_one carry the same wording: "%d resulta" reads correctly for
// one result and for many.
var filipinoCatalogue = catalogue{
	// Shared words.
	"common.search":      "Maghanap",
	"common.home":        "Simula",
	"common.preferences": "Mga kagustuhan",
	"common.categories":  "Mga kategorya",
	"common.engines":     "Mga engine",

	// Home page.
	"index.placeholder":  "Maghanap sa web nang hindi sinusubaybayan",
	"index.tagline":      "Maghanap sa web.",
	"index.tagline_note": "Walang profile, walang pagsubaybay, walang patalastas.",
	"index.stats":        "%d engine · %d kategorya · JSON, CSV at RSS na output",

	// Results.
	"results.count":             "%d resulta",
	"results.count_one":         "%d resulta",
	"results.showing":           "ipinapakita ang %d sa %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d engine ang hindi available",
	"results.unavailable_one":   "%d engine ang hindi available",
	"results.unavailable_title": "Hindi sumagot ang mga engine na ito",
	"results.answer":            "Sagot",
	"results.none":              "Walang resulta.",
	"results.none_hint":         "Subukan ang ibang salita, ibang kategorya o mas kaunting filter.",
	"results.did_you_mean":      "Ang ibig mong sabihin ay %s?",
	"results.pagination":        "Paghahati sa pahina",
	"results.previous":          "Nakaraan",
	"results.next":              "Susunod",
	"results.page":              "Pahina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Saklaw ng oras",
	"sidebar.safe_search": "Ligtas na paghahanap",
	"sidebar.language":    "Wika",
	"sidebar.engines":     "Mga engine (%d)",
	"sidebar.timings":     "Mga tagal",

	// Time range filter.
	"time_range.any":   "Anumang oras",
	"time_range.day":   "Nagdaang araw",
	"time_range.week":  "Nagdaang linggo",
	"time_range.month": "Nagdaang buwan",
	"time_range.year":  "Nagdaang taon",

	// Safe search filter.
	"safe_search.off":      "Naka-off",
	"safe_search.moderate": "Katamtaman",
	"safe_search.strict":   "Mahigpit",

	// Language picker.
	"language.default":          "Default",
	"language.any":              "Anumang wika",
	"language.instance_default": "Default ng instance",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Sumunod sa system",
	"theme.light":       "Maliwanag",
	"theme.dark":        "Madilim",

	// Preferences form.
	"preferences.intro":            "Nakaimbak lamang sa device na ito, sa isang may pirma na cookie. Walang ipinapadala sa server na kontrolado namin, at walang account.",
	"preferences.saved":            "Na-save ang mga kagustuhan.",
	"preferences.save":             "I-save ang mga kagustuhan",
	"preferences.reset":            "Ibalik sa default",
	"preferences.back":             "Bumalik sa paghahanap",
	"preferences.default_category": "Default na kategorya",
	"preferences.form_method":      "Paraan ng form ng paghahanap",
	"preferences.method_get":       "GET — nase-share na URL",
	"preferences.method_post":      "POST — inilalayo ang mga query sa URL at log",
	"preferences.cookie_note":      "Mga cookie sa instance na ito: %s — ang tanging itinatakda namin. May pirma itong HMAC, kaya ang pag-edit dito ay nagpapawalang-bisa nito sa halip na baguhin ang iyong mga setting.",

	// About page.
	"about.title":            "Tungkol",
	"about.intro":            "Isang metasearch engine: isang query, maraming engine, isang pinagsama at muling inayos na sagot. Walang account, walang profile, walang patalastas.",
	"about.version":          "Bersyon",
	"about.build":            "Build",
	"about.uptime":           "Tagal ng pagtakbo",
	"about.licence":          "Lisensya",
	"about.formats":          "Mga format ng output",
	"about.engines_summary":  "%d naka-compile, %d naka-enable",
	"about.privacy_heading":  "Ano ang ginagawa nito sa iyong query",
	"about.privacy_routing":  "Ipinapadala ito sa mga engine na naghahain ng hiniling na kategorya — wala nang iba.",
	"about.privacy_memory":   "Walang isinusulat sa disk; ang mga counter ng bawat engine ay nasa memory at nagre-reset kapag nag-restart.",
	"about.privacy_cookie":   "Walang cookie na itinatakda maliban kung i-save mo ang mga kagustuhan, at may pirma ang cookie na iyon.",
	"about.privacy_tracking": "Nililinis ang mga link ng resulta mula sa mga parameter ng pagsubaybay bago ipakita.",
	"about.by_category":      "Mga engine ayon sa kategorya",
	"about.col_category":     "Kategorya",
	"about.credits":          "Mga kredito",
	"about.credits_text":     "Isang malayang implementasyon sa Go na hinango sa SearXNG (AGPL-3.0-or-later). Ang kaalaman sa mga kahilingan at pag-parse ng engine ay inilipat mula roon; orihinal ang implementasyon sa Go. Ipinapamahagi ang instance na ito sa ilalim ng parehong lisensya.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "mga kagustuhan",
	"footer.about":       "tungkol",
	"footer.config":      "config",
	"footer.stats":       "stats",
	"footer.search":      "maghanap",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// irishCatalogue is the Irish UI text.
var irishCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cuardaigh",
	"common.home":        "Baile",
	"common.preferences": "Sainroghanna",
	"common.categories":  "Catagóirí",
	"common.engines":     "Innill",

	// Home page.
	"index.placeholder":  "Cuardaigh an gréasán gan do lorg a leanúint",
	"index.tagline":      "Cuardaigh an gréasán.",
	"index.tagline_note": "Gan phróifíl, gan rianú, gan fhógraí.",
	"index.stats":        "%d inneall · %d catagóir · aschur JSON, CSV agus RSS",

	// Results.
	"results.count":             "%d torthaí",
	"results.count_one":         "%d toradh",
	"results.showing":           "ag taispeáint %d as %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d inneall as feidhm",
	"results.unavailable_one":   "%d inneall as feidhm",
	"results.unavailable_title": "Níor fhreagair na hinnill seo",
	"results.answer":            "Freagra",
	"results.none":              "Níl aon toradh.",
	"results.none_hint":         "Bain triail as foclaíocht eile, catagóir eile nó níos lú scagairí.",
	"results.did_you_mean":      "An raibh %s i gceist agat?",
	"results.pagination":        "Leathnú",
	"results.previous":          "Roimhe seo",
	"results.next":              "Ar aghaidh",
	"results.page":              "Leathanach %d",

	// Sidebar headings.
	"sidebar.time_range":  "Raon ama",
	"sidebar.safe_search": "Cuardach sábháilte",
	"sidebar.language":    "Teanga",
	"sidebar.engines":     "Innill (%d)",
	"sidebar.timings":     "Amanna freagartha",

	// Time range filter.
	"time_range.any":   "Am ar bith",
	"time_range.day":   "An lá seo caite",
	"time_range.week":  "An tseachtain seo caite",
	"time_range.month": "An mhí seo caite",
	"time_range.year":  "An bhliain seo caite",

	// Safe search filter.
	"safe_search.off":      "As",
	"safe_search.moderate": "Measartha",
	"safe_search.strict":   "Dian",

	// Language picker.
	"language.default":          "Réamhshocrú",
	"language.any":              "Teanga ar bith",
	"language.instance_default": "Réamhshocrú an tsampla",

	// Theme.
	"preferences.theme": "Téama",
	"theme.auto":        "Lean an córas",
	"theme.light":       "Geal",
	"theme.dark":        "Dorcha",

	// Preferences form.
	"preferences.intro":            "Ní stóráiltear é ach ar an ngléas seo, i bhfianán sínithe. Ní sheoltar aon rud chuig freastalaí atá faoinár smacht, agus níl aon chuntas ann.",
	"preferences.saved":            "Sainroghanna sábháilte.",
	"preferences.save":             "Sábháil na sainroghanna",
	"preferences.reset":            "Athshocraigh chuig an réamhshocrú",
	"preferences.back":             "Ar ais chuig an gcuardach",
	"preferences.default_category": "An chatagóir réamhshocraithe",
	"preferences.form_method":      "Modh fhoirm an chuardaigh",
	"preferences.method_get":       "GET — URLanna is féidir a roinnt",
	"preferences.method_post":      "POST — coinníonn na hiarratais amach as URLanna agus logaí",
	"preferences.cookie_note":      "Fianáin ar an sampla seo: %s — an t-aon cheann a shocraíonn muid. Tá sí sínithe le HMAC, mar sin má chuirtear in eagar í éiríonn sí neamhbhailí in ionad do shocruithe a athrú.",

	// About page.
	"about.title":            "Maidir leis",
	"about.intro":            "Meitea-chuardaitheoir: iarratas amháin, a lán innill, freagra amháin comhcheangailte agus athrangaithe. Gan chuntas, gan phróifíl, gan fhógraí.",
	"about.version":          "Leagan",
	"about.build":            "Tógáil",
	"about.uptime":           "Am ar siúl",
	"about.licence":          "Ceadúnas",
	"about.formats":          "Formáidí aschuir",
	"about.engines_summary":  "%d tiomsaithe isteach, %d cumasaithe",
	"about.privacy_heading":  "Cad a dhéantar le d'iarratas",
	"about.privacy_routing":  "Seoltar chuig na hinnill a fhreastalaíonn ar an gcatagóir iarrtha é — agus ní chuig aon rud eile.",
	"about.privacy_memory":   "Ní scríobhtar aon rud ar an diosca; tá na cuntair in aghaidh an innill sa chuimhne agus athshocraítear iad ar atosú.",
	"about.privacy_cookie":   "Ní shocraítear aon fhianán mura sábhálann tú sainroghanna, agus tá an fianán sin sínithe.",
	"about.privacy_tracking": "Glantar paraiméadair rianaithe ó naisc na dtorthaí sula dtaispeántar iad.",
	"about.by_category":      "Innill de réir catagóire",
	"about.col_category":     "Catagóir",
	"about.credits":          "Creidiúintí",
	"about.credits_text":     "Cur i bhfeidhm neamhspleách i Go, spreagtha ag SearXNG (AGPL-3.0-or-later). Aistríodh an t-eolas faoi iarratais agus anailís innill as sin; tá an cur i bhfeidhm i Go bunaidh. Dáiltear an sampla seo faoin gceadúnas céanna.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "sainroghanna",
	"footer.about":       "maidir leis",
	"footer.config":      "cumraíocht",
	"footer.stats":       "staitisticí",
	"footer.search":      "cuardaigh",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// galicianCatalogue is the Galician UI text.
var galicianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Buscar",
	"common.home":        "Inicio",
	"common.preferences": "Preferencias",
	"common.categories":  "Categorías",
	"common.engines":     "Motores",

	// Home page.
	"index.placeholder":  "Busca na web sen ser rastrexado",
	"index.tagline":      "Busca na web.",
	"index.tagline_note": "Sen perfil, sen rastrexo, sen publicidade.",
	"index.stats":        "%d motores · %d categorías · saída JSON, CSV e RSS",

	// Results.
	"results.count":             "%d resultados",
	"results.count_one":         "%d resultado",
	"results.showing":           "mostrando %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motores non dispoñibles",
	"results.unavailable_one":   "%d motor non dispoñible",
	"results.unavailable_title": "Estes motores non responderon",
	"results.answer":            "Resposta",
	"results.none":              "Sen resultados.",
	"results.none_hint":         "Proba outra formulación, outra categoría ou menos filtros.",
	"results.did_you_mean":      "Quixo dicir %s?",
	"results.pagination":        "Paxinación",
	"results.previous":          "Anterior",
	"results.next":              "Seguinte",
	"results.page":              "Páxina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervalo de tempo",
	"sidebar.safe_search": "Busca segura",
	"sidebar.language":    "Idioma",
	"sidebar.engines":     "Motores (%d)",
	"sidebar.timings":     "Tempos",

	// Time range filter.
	"time_range.any":   "Calquera momento",
	"time_range.day":   "Último día",
	"time_range.week":  "Última semana",
	"time_range.month": "Último mes",
	"time_range.year":  "Último ano",

	// Safe search filter.
	"safe_search.off":      "Desactivada",
	"safe_search.moderate": "Moderada",
	"safe_search.strict":   "Estrita",

	// Language picker.
	"language.default":          "Predeterminado",
	"language.any":              "Calquera idioma",
	"language.instance_default": "Predeterminado da instancia",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Seguir o sistema",
	"theme.light":       "Claro",
	"theme.dark":        "Escuro",

	// Preferences form.
	"preferences.intro":            "Gárdase só neste dispositivo, nunha cookie asinada. Non se envía nada a un servidor que controlemos e non hai conta.",
	"preferences.saved":            "Preferencias gardadas.",
	"preferences.save":             "Gardar as preferencias",
	"preferences.reset":            "Restablecer os valores predeterminados",
	"preferences.back":             "Volver á busca",
	"preferences.default_category": "Categoría predeterminada",
	"preferences.form_method":      "Método do formulario de busca",
	"preferences.method_get":       "GET — URL compartibles",
	"preferences.method_post":      "POST — mantén as consultas fóra dos URL e dos rexistros",
	"preferences.cookie_note":      "Cookies nesta instancia: %s — a única que establecemos. Está asinada con HMAC, así que editala invalídaa en vez de cambiar a túa configuración.",

	// About page.
	"about.title":            "Acerca de",
	"about.intro":            "Un metabuscador: unha consulta, moitos motores, unha resposta combinada e reordenada. Sen conta, sen perfil, sen publicidade.",
	"about.version":          "Versión",
	"about.build":            "Compilación",
	"about.uptime":           "Tempo activo",
	"about.licence":          "Licenza",
	"about.formats":          "Formatos de saída",
	"about.engines_summary":  "%d integrados, %d activos",
	"about.privacy_heading":  "Que fai coa túa consulta",
	"about.privacy_routing":  "Envíase aos motores que serven a categoría solicitada — e a nada máis.",
	"about.privacy_memory":   "Non se escribe nada no disco; os contadores por motor viven na memoria e restabléceñen ao reiniciar.",
	"about.privacy_cookie":   "Non se estabelece ningunha cookie a menos que gardes preferencias, e esa cookie está asinada.",
	"about.privacy_tracking": "As ligazóns dos resultados límpanse dos parámetros de seguimento antes de mostrarse.",
	"about.by_category":      "Motores por categoría",
	"about.col_category":     "Categoría",
	"about.credits":          "Créditos",
	"about.credits_text":     "Unha implementación independente en Go inspirada en SearXNG (AGPL-3.0-or-later). O coñecemento sobre as peticións e a análise dos motores portouse de alí; a implementación en Go é orixinal. Esta instancia distribúese baixo a mesma licenza.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "preferencias",
	"footer.about":       "acerca de",
	"footer.config":      "configuración",
	"footer.stats":       "estatísticas",
	"footer.search":      "buscar",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// hebrewCatalogue is the Hebrew UI text.
//
// Written in Hebrew script and read right to left; the placeholders and the
// Latin technical tokens sit in the middle of the sentence exactly where the
// English has them, and the bidi algorithm places them.
var hebrewCatalogue = catalogue{
	// Shared words.
	"common.search":      "חיפוש",
	"common.home":        "דף הבית",
	"common.preferences": "העדפות",
	"common.categories":  "קטגוריות",
	"common.engines":     "מנועים",

	// Home page.
	"index.placeholder":  "חיפוש באינטרנט בלי מעקב",
	"index.tagline":      "חיפוש באינטרנט.",
	"index.tagline_note": "בלי פרופיל, בלי מעקב, בלי פרסומות.",
	"index.stats":        "%d מנועים · %d קטגוריות · פלט JSON, CSV ו-RSS",

	// Results.
	"results.count":             "%d תוצאות",
	"results.count_one":         "%d תוצאה",
	"results.showing":           "מציג %d מתוך %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d מנועים לא זמינים",
	"results.unavailable_one":   "%d מנוע לא זמין",
	"results.unavailable_title": "המנועים האלה לא השיבו",
	"results.answer":            "תשובה",
	"results.none":              "אין תוצאות.",
	"results.none_hint":         "נסו ניסוח אחר, קטגוריה אחרת או פחות מסננים.",
	"results.did_you_mean":      "האם התכוונתם ל-%s?",
	"results.pagination":        "עימוד",
	"results.previous":          "הקודם",
	"results.next":              "הבא",
	"results.page":              "עמוד %d",

	// Sidebar headings.
	"sidebar.time_range":  "טווח זמן",
	"sidebar.safe_search": "חיפוש בטוח",
	"sidebar.language":    "שפה",
	"sidebar.engines":     "מנועים (%d)",
	"sidebar.timings":     "זמני תגובה",

	// Time range filter.
	"time_range.any":   "בכל זמן",
	"time_range.day":   "היום האחרון",
	"time_range.week":  "השבוע האחרון",
	"time_range.month": "החודש האחרון",
	"time_range.year":  "השנה האחרונה",

	// Safe search filter.
	"safe_search.off":      "כבוי",
	"safe_search.moderate": "בינוני",
	"safe_search.strict":   "מחמיר",

	// Language picker.
	"language.default":          "ברירת מחדל",
	"language.any":              "כל שפה",
	"language.instance_default": "ברירת המחדל של השרת",

	// Theme.
	"preferences.theme": "ערכת נושא",
	"theme.auto":        "לפי המערכת",
	"theme.light":       "בהיר",
	"theme.dark":        "כהה",

	// Preferences form.
	"preferences.intro":            "נשמר רק במכשיר הזה, בקוקי חתום. שום דבר לא נשלח לשרת שבשליטתנו, ואין חשבון.",
	"preferences.saved":            "ההעדפות נשמרו.",
	"preferences.save":             "שמירת ההעדפות",
	"preferences.reset":            "איפוס לברירת מחדל",
	"preferences.back":             "חזרה לחיפוש",
	"preferences.default_category": "קטגוריית ברירת מחדל",
	"preferences.form_method":      "שיטת טופס החיפוש",
	"preferences.method_get":       "GET — כתובות שאפשר לשתף",
	"preferences.method_post":      "POST — משאיר את השאילתות מחוץ לכתובות וללוגים",
	"preferences.cookie_note":      "קוקיז בשרת הזה: %s — היחיד שאנחנו מגדירים. הוא חתום ב-HMAC, ולכן עריכה שלו תבטל אותו במקום לשנות את ההגדרות שלכם.",

	// About page.
	"about.title":            "אודות",
	"about.intro":            "מנוע מטא-חיפוש: שאילתה אחת, מנועים רבים, תשובה אחת מאוחדת ומדורגת מחדש. בלי חשבון, בלי פרופיל, בלי פרסומות.",
	"about.version":          "גרסה",
	"about.build":            "בנייה",
	"about.uptime":           "זמן פעילות",
	"about.licence":          "רישיון",
	"about.formats":          "תבניות פלט",
	"about.engines_summary":  "%d מוטמעים, %d פעילים",
	"about.privacy_heading":  "מה קורה לשאילתה שלכם",
	"about.privacy_routing":  "היא נשלחת רק למנועים שמשרתים את הקטגוריה שהתבקשה — ולא לשום מקום אחר.",
	"about.privacy_memory":   "שום דבר לא נכתב לדיסק; מונים לכל מנוע יושבים בזיכרון ומתאפסים באתחול.",
	"about.privacy_cookie":   "לא נקבע קוקי אלא אם תשמרו העדפות, והקוקי הזה חתום.",
	"about.privacy_tracking": "קישורים בתוצאות מנוקים מפרמטרי מעקב לפני שהם מוצגים.",
	"about.by_category":      "מנועים לפי קטגוריה",
	"about.col_category":     "קטגוריה",
	"about.credits":          "קרדיטים",
	"about.credits_text":     "מימוש עצמאי ב-Go בהשראת SearXNG (AGPL-3.0-or-later). הידע על בקשות המנועים והפענוח שלהם הועבר משם; המימוש ב-Go מקורי. השרת הזה מופץ תחת אותו רישיון.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "העדפות",
	"footer.about":       "אודות",
	"footer.config":      "תצורה",
	"footer.stats":       "סטטיסטיקות",
	"footer.search":      "חיפוש",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// croatianCatalogue is the Croatian UI text.
var croatianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Traži",
	"common.home":        "Početna",
	"common.preferences": "Postavke",
	"common.categories":  "Kategorije",
	"common.engines":     "Tražilice",

	// Home page.
	"index.placeholder":  "Pretražujte web bez praćenja",
	"index.tagline":      "Pretražite web.",
	"index.tagline_note": "Bez profila, bez praćenja, bez oglasa.",
	"index.stats":        "%d tražilica · %d kategorija · JSON, CSV i RSS ispis",

	// Results.
	"results.count":             "%d rezultata",
	"results.count_one":         "%d rezultat",
	"results.showing":           "prikazano %d od %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d tražilica nedostupno",
	"results.unavailable_one":   "%d tražilica nedostupna",
	"results.unavailable_title": "Ove tražilice nisu odgovorile",
	"results.answer":            "Odgovor",
	"results.none":              "Nema rezultata.",
	"results.none_hint":         "Pokušajte s drugim izrazom, drugom kategorijom ili manje filtara.",
	"results.did_you_mean":      "Jeste li mislili %s?",
	"results.pagination":        "Straničenje",
	"results.previous":          "Prethodna",
	"results.next":              "Sljedeća",
	"results.page":              "Stranica %d",

	// Sidebar headings.
	"sidebar.time_range":  "Vremensko razdoblje",
	"sidebar.safe_search": "Sigurno pretraživanje",
	"sidebar.language":    "Jezik",
	"sidebar.engines":     "Tražilice (%d)",
	"sidebar.timings":     "Vremena odziva",

	// Time range filter.
	"time_range.any":   "Bilo kada",
	"time_range.day":   "Posljednji dan",
	"time_range.week":  "Posljednji tjedan",
	"time_range.month": "Posljednji mjesec",
	"time_range.year":  "Posljednja godina",

	// Safe search filter.
	"safe_search.off":      "Isključeno",
	"safe_search.moderate": "Umjereno",
	"safe_search.strict":   "Strogo",

	// Language picker.
	"language.default":          "Zadano",
	"language.any":              "Bilo koji jezik",
	"language.instance_default": "Zadano za instancu",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Prema sustavu",
	"theme.light":       "Svijetla",
	"theme.dark":        "Tamna",

	// Preferences form.
	"preferences.intro":            "Pohranjuje se samo na ovom uređaju, u potpisanom kolačiću. Ništa se ne šalje na poslužitelj koji kontroliramo i nema računa.",
	"preferences.saved":            "Postavke su spremljene.",
	"preferences.save":             "Spremi postavke",
	"preferences.reset":            "Vrati na zadano",
	"preferences.back":             "Natrag na pretraživanje",
	"preferences.default_category": "Zadana kategorija",
	"preferences.form_method":      "Metoda obrasca za pretraživanje",
	"preferences.method_get":       "GET — poveznice za dijeljenje",
	"preferences.method_post":      "POST — drži upite izvan adresa i zapisa",
	"preferences.cookie_note":      "Kolačići na ovoj instanci: %s — jedini koji postavljamo. Potpisan je HMAC-om pa ga uređivanje poništava umjesto da promijeni vaše postavke.",

	// About page.
	"about.title":            "O projektu",
	"about.intro":            "Metatražilica: jedan upit, mnogo tražilica, jedan spojen i ponovno rangiran odgovor. Bez računa, bez profila, bez oglašavanja.",
	"about.version":          "Verzija",
	"about.build":            "Izgradnja",
	"about.uptime":           "Vrijeme rada",
	"about.licence":          "Licencija",
	"about.formats":          "Izlazni formati",
	"about.engines_summary":  "%d ugrađeno, %d omogućeno",
	"about.privacy_heading":  "Što se događa s vašim upitom",
	"about.privacy_routing":  "Šalje se samo tražilicama koje poslužuju zatraženu kategoriju — i ničemu drugom.",
	"about.privacy_memory":   "Ništa se ne zapisuje na disk; brojači po tražilici žive u memoriji i poništavaju se pri ponovnom pokretanju.",
	"about.privacy_cookie":   "Kolačić se ne postavlja osim ako spremite postavke, a taj je kolačić potpisan.",
	"about.privacy_tracking": "Poveznice u rezultatima čiste se od parametara praćenja prije prikaza.",
	"about.by_category":      "Tražilice po kategoriji",
	"about.col_category":     "Kategorija",
	"about.credits":          "Zasluge",
	"about.credits_text":     "Neovisna implementacija u Go-u inspirirana projektom SearXNG (AGPL-3.0-or-later). Znanje o zahtjevima i parsiranju tražilica preuzeto je odande; implementacija u Go-u je izvorna. Ova se instanca distribuira pod istom licencijom.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "postavke",
	"footer.about":       "o projektu",
	"footer.config":      "konfiguracija",
	"footer.stats":       "statistika",
	"footer.search":      "traži",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// hungarianCatalogue is the Hungarian UI text.
//
// Hungarian does not mark plurality after a numeral ("%d találat" is one
// találat and a hundred), so the two result-count keys carry the same wording.
var hungarianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Keresés",
	"common.home":        "Kezdőlap",
	"common.preferences": "Beállítások",
	"common.categories":  "Kategóriák",
	"common.engines":     "Keresőmotorok",

	// Home page.
	"index.placeholder":  "Keresés a weben nyomon követés nélkül",
	"index.tagline":      "Keresés a weben.",
	"index.tagline_note": "Nincs profil, nincs követés, nincs reklám.",
	"index.stats":        "%d keresőmotor · %d kategória · JSON, CSV és RSS kimenet",

	// Results.
	"results.count":             "%d találat",
	"results.count_one":         "%d találat",
	"results.showing":           "%d / %d megjelenítve",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d keresőmotor nem elérhető",
	"results.unavailable_one":   "%d keresőmotor nem elérhető",
	"results.unavailable_title": "Ezek a keresőmotorok nem válaszoltak",
	"results.answer":            "Válasz",
	"results.none":              "Nincs találat.",
	"results.none_hint":         "Próbáljon más megfogalmazást, másik kategóriát vagy kevesebb szűrőt.",
	"results.did_you_mean":      "Erre gondolt: %s?",
	"results.pagination":        "Lapozás",
	"results.previous":          "Előző",
	"results.next":              "Következő",
	"results.page":              "%d. oldal",

	// Sidebar headings.
	"sidebar.time_range":  "Időtartomány",
	"sidebar.safe_search": "Biztonságos keresés",
	"sidebar.language":    "Nyelv",
	"sidebar.engines":     "Keresőmotorok (%d)",
	"sidebar.timings":     "Válaszidők",

	// Time range filter.
	"time_range.any":   "Bármikor",
	"time_range.day":   "Elmúlt nap",
	"time_range.week":  "Elmúlt hét",
	"time_range.month": "Elmúlt hónap",
	"time_range.year":  "Elmúlt év",

	// Safe search filter.
	"safe_search.off":      "Ki",
	"safe_search.moderate": "Mérsékelt",
	"safe_search.strict":   "Szigorú",

	// Language picker.
	"language.default":          "Alapértelmezett",
	"language.any":              "Bármely nyelv",
	"language.instance_default": "A példány alapértelmezése",

	// Theme.
	"preferences.theme": "Téma",
	"theme.auto":        "Rendszer szerint",
	"theme.light":       "Világos",
	"theme.dark":        "Sötét",

	// Preferences form.
	"preferences.intro":            "Csak ezen az eszközön tároljuk, egy aláírt sütiben. Semmi nem kerül a mi irányításunk alatt álló kiszolgálóra, és nincs fiók.",
	"preferences.saved":            "Beállítások mentve.",
	"preferences.save":             "Beállítások mentése",
	"preferences.reset":            "Visszaállítás alapértelmezettre",
	"preferences.back":             "Vissza a kereséshez",
	"preferences.default_category": "Alapértelmezett kategória",
	"preferences.form_method":      "A keresőűrlap metódusa",
	"preferences.method_get":       "GET — megosztható URL-ek",
	"preferences.method_post":      "POST — a lekérdezések nem kerülnek az URL-ekbe és a naplókba",
	"preferences.cookie_note":      "Sütik ezen a példányon: %s — az egyetlen, amit beállítunk. HMAC-kal aláírt, ezért a szerkesztése érvényteleníti ahelyett, hogy megváltoztatná a beállításait.",

	// About page.
	"about.title":            "Névjegy",
	"about.intro":            "Metakereső: egy lekérdezés, sok keresőmotor, egy összevont és újrarangsorolt válasz. Nincs fiók, nincs profil, nincs reklám.",
	"about.version":          "Verzió",
	"about.build":            "Build",
	"about.uptime":           "Üzemidő",
	"about.licence":          "Licenc",
	"about.formats":          "Kimeneti formátumok",
	"about.engines_summary":  "%d beépítve, %d engedélyezve",
	"about.privacy_heading":  "Mi történik a lekérdezésével",
	"about.privacy_routing":  "Csak azoknak a keresőmotoroknak küldjük el, amelyek a kért kategóriát kiszolgálják — másnak nem.",
	"about.privacy_memory":   "Semmi nem íródik a lemezre; a keresőmotoronkénti számlálók a memóriában vannak, és újraindításkor nullázódnak.",
	"about.privacy_cookie":   "Nem állítunk be sütit, hacsak nem menti el a beállításokat, és az a süti aláírt.",
	"about.privacy_tracking": "A találatok hivatkozásai megjelenítés előtt megtisztulnak a követési paraméterektől.",
	"about.by_category":      "Keresőmotorok kategóriák szerint",
	"about.col_category":     "Kategória",
	"about.credits":          "Köszönet",
	"about.credits_text":     "Független Go-implementáció, amelyet a SearXNG (AGPL-3.0-or-later) ihletett. A keresőmotorok kéréseivel és feldolgozásával kapcsolatos tudás onnan származik; a Go-implementáció eredeti. Ez a példány ugyanezen licenc alatt kerül terjesztésre.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "beállítások",
	"footer.about":       "névjegy",
	"footer.config":      "konfiguráció",
	"footer.stats":       "statisztika",
	"footer.search":      "keresés",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// interlinguaCatalogue is the Interlingua UI text.
var interlinguaCatalogue = catalogue{
	// Shared words.
	"common.search":      "Cercar",
	"common.home":        "Pagina initial",
	"common.preferences": "Preferentias",
	"common.categories":  "Categorias",
	"common.engines":     "Motores",

	// Home page.
	"index.placeholder":  "Cerca le web sin esser traciate",
	"index.tagline":      "Cerca le web.",
	"index.tagline_note": "Necun profilo, necun traciamento, necun publicitate.",
	"index.stats":        "%d motores · %d categorias · output in JSON, CSV e RSS",

	// Results.
	"results.count":             "%d resultatos",
	"results.count_one":         "%d resultato",
	"results.showing":           "monstrante %d de %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d motores indisponibile",
	"results.unavailable_one":   "%d motor indisponibile",
	"results.unavailable_title": "Iste motores non respondeva",
	"results.answer":            "Responsa",
	"results.none":              "Necun resultato.",
	"results.none_hint":         "Essay un altere formulation, un altere categoria o minus filtros.",
	"results.did_you_mean":      "Intendeva tu %s?",
	"results.pagination":        "Pagination",
	"results.previous":          "Precedente",
	"results.next":              "Sequente",
	"results.page":              "Pagina %d",

	// Sidebar headings.
	"sidebar.time_range":  "Intervallo de tempore",
	"sidebar.safe_search": "Recerca secur",
	"sidebar.language":    "Lingua",
	"sidebar.engines":     "Motores (%d)",
	"sidebar.timings":     "Tempores de responsa",

	// Time range filter.
	"time_range.any":   "Qualcunque tempore",
	"time_range.day":   "Ultime die",
	"time_range.week":  "Ultime septimana",
	"time_range.month": "Ultime mense",
	"time_range.year":  "Ultime anno",

	// Safe search filter.
	"safe_search.off":      "Inactive",
	"safe_search.moderate": "Moderate",
	"safe_search.strict":   "Stricte",

	// Language picker.
	"language.default":          "Predefinite",
	"language.any":              "Qualcunque lingua",
	"language.instance_default": "Predefinite del instantia",

	// Theme.
	"preferences.theme": "Thema",
	"theme.auto":        "Sequente le systema",
	"theme.light":       "Clar",
	"theme.dark":        "Obscur",

	// Preferences form.
	"preferences.intro":            "Memorate solmente in iste dispositivo, in un cookie signate. Nihil es inviate a un servitor que nos controla, e il non ha conto.",
	"preferences.saved":            "Preferentias salveguardate.",
	"preferences.save":             "Salveguardar preferentias",
	"preferences.reset":            "Restaurar le predefinites",
	"preferences.back":             "Retornar al recerca",
	"preferences.default_category": "Categoria predefinite",
	"preferences.form_method":      "Methodo del formulario de recerca",
	"preferences.method_get":       "GET — URLs compartibile",
	"preferences.method_post":      "POST — mantene le consultas foras del URLs e del registros",
	"preferences.cookie_note":      "Cookies sur iste instantia: %s — le sol que nos assigna. Illo es signate con HMAC, dunque modificar lo invalida lo in vice de cambiar tu configurationes.",

	// About page.
	"about.title":            "A proposito",
	"about.intro":            "Un metamotor de recerca: un consulta, multe motores, un responsa fusionate e re-classificate. Sin conto, sin profilo, sin publicitate.",
	"about.version":          "Version",
	"about.build":            "Compilation",
	"about.uptime":           "Tempore de functionamento",
	"about.licence":          "Licentia",
	"about.formats":          "Formatos de output",
	"about.engines_summary":  "%d compilate, %d activate",
	"about.privacy_heading":  "Que face illo con tu consulta",
	"about.privacy_routing":  "Illo es inviate al motores que servi le categoria requestate — a nihil altere.",
	"about.privacy_memory":   "Nihil es scribite al disco; le contatores per motor vive in memoria e es reinitialisate al reinitio.",
	"about.privacy_cookie":   "Necun cookie es assignate a minus que tu salveguarda preferentias, e iste cookie es signate.",
	"about.privacy_tracking": "Le ligamines del resultatos es nettate de parametros de traciamento ante que illos es monstrate.",
	"about.by_category":      "Motores per categoria",
	"about.col_category":     "Categoria",
	"about.credits":          "Creditos",
	"about.credits_text":     "Un implementation independente in Go, inspirate per SearXNG (AGPL-3.0-or-later). Le cognoscentia sur le requestas e le analyse del motores ha essite portate de illo; le implementation in Go es original. Iste instantia es distribuite sub le mesme licentia.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "preferentias",
	"footer.about":       "a proposito",
	"footer.config":      "configuration",
	"footer.stats":       "statisticas",
	"footer.search":      "cercar",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}

// lithuanianCatalogue is the Lithuanian UI text.
//
// Lithuanian has a singular and a plural, and the two count keys carry them:
// "%d rezultatas" and "%d rezultatų".
var lithuanianCatalogue = catalogue{
	// Shared words.
	"common.search":      "Ieškoti",
	"common.home":        "Pagrindinis",
	"common.preferences": "Nuostatos",
	"common.categories":  "Kategorijos",
	"common.engines":     "Paieškos sistemos",

	// Home page.
	"index.placeholder":  "Ieškokite saityne be sekimo",
	"index.tagline":      "Ieškokite saityne.",
	"index.tagline_note": "Jokio profilio, jokio sekimo, jokios reklamos.",
	"index.stats":        "%d paieškos sistemų · %d kategorijų · JSON, CSV ir RSS išvestis",

	// Results.
	"results.count":             "%d rezultatų",
	"results.count_one":         "%d rezultatas",
	"results.showing":           "rodoma %d iš %d",
	"results.elapsed":           "%s ms",
	"results.unavailable":       "%d paieškos sistemų nepasiekiamos",
	"results.unavailable_one":   "%d paieškos sistema nepasiekiama",
	"results.unavailable_title": "Šios paieškos sistemos neatsakė",
	"results.answer":            "Atsakymas",
	"results.none":              "Nėra rezultatų.",
	"results.none_hint":         "Pabandykite kitą formuluotę, kitą kategoriją arba mažiau filtrų.",
	"results.did_you_mean":      "Ar turėjote omenyje %s?",
	"results.pagination":        "Puslapių skaidymas",
	"results.previous":          "Ankstesnis",
	"results.next":              "Kitas",
	"results.page":              "%d puslapis",

	// Sidebar headings.
	"sidebar.time_range":  "Laikotarpis",
	"sidebar.safe_search": "Saugi paieška",
	"sidebar.language":    "Kalba",
	"sidebar.engines":     "Paieškos sistemos (%d)",
	"sidebar.timings":     "Atsakymo laikai",

	// Time range filter.
	"time_range.any":   "Bet kada",
	"time_range.day":   "Paskutinė para",
	"time_range.week":  "Paskutinė savaitė",
	"time_range.month": "Paskutinis mėnuo",
	"time_range.year":  "Paskutiniai metai",

	// Safe search filter.
	"safe_search.off":      "Išjungta",
	"safe_search.moderate": "Saikinga",
	"safe_search.strict":   "Griežta",

	// Language picker.
	"language.default":          "Numatytoji",
	"language.any":              "Bet kokia kalba",
	"language.instance_default": "Egzemplioriaus numatytoji",

	// Theme.
	"preferences.theme": "Tema",
	"theme.auto":        "Pagal sistemą",
	"theme.light":       "Šviesi",
	"theme.dark":        "Tamsi",

	// Preferences form.
	"preferences.intro":            "Saugoma tik šiame įrenginyje, pasirašytame slapuke. Niekas nesiunčiama į mūsų valdomą serverį, o paskyros nėra.",
	"preferences.saved":            "Nuostatos išsaugotos.",
	"preferences.save":             "Išsaugoti nuostatas",
	"preferences.reset":            "Grąžinti numatytąsias",
	"preferences.back":             "Grįžti į paiešką",
	"preferences.default_category": "Numatytoji kategorija",
	"preferences.form_method":      "Paieškos formos metodas",
	"preferences.method_get":       "GET — bendrinami URL",
	"preferences.method_post":      "POST — užklausos nepatenka į URL ir žurnalus",
	"preferences.cookie_note":      "Slapukai šiame egzemplioriuje: %s — vienintelis, kurį nustatome. Jis pasirašytas HMAC, todėl jį pakeitus jis taps negaliojantis, o ne pakeis jūsų nuostatas.",

	// About page.
	"about.title":            "Apie",
	"about.intro":            "Metaieškos sistema: viena užklausa, daug sistemų, vienas sujungtas ir perrikiuotas atsakymas. Jokios paskyros, jokio profilio, jokios reklamos.",
	"about.version":          "Versija",
	"about.build":            "Surinkimas",
	"about.uptime":           "Veikimo laikas",
	"about.licence":          "Licencija",
	"about.formats":          "Išvesties formatai",
	"about.engines_summary":  "%d integruota, %d įjungta",
	"about.privacy_heading":  "Ką jis daro su jūsų užklausa",
	"about.privacy_routing":  "Ji siunčiama tik toms sistemoms, kurios aptarnauja prašomą kategoriją — ir niekam kitam.",
	"about.privacy_memory":   "Į diską nieko nerašoma; kiekvienos sistemos skaitikliai laikomi atmintyje ir nustatomi iš naujo paleidus.",
	"about.privacy_cookie":   "Slapukas nustatomas tik jei išsaugote nuostatas, ir tas slapukas yra pasirašytas.",
	"about.privacy_tracking": "Rezultatų nuorodos prieš rodant išvalomos nuo sekimo parametrų.",
	"about.by_category":      "Sistemos pagal kategoriją",
	"about.col_category":     "Kategorija",
	"about.credits":          "Padėkos",
	"about.credits_text":     "Nepriklausoma Go implementacija, įkvėpta SearXNG (AGPL-3.0-or-later). Žinios apie sistemų užklausas ir analizę perkeltos iš ten; Go implementacija yra originali. Šis egzempliorius platinamas pagal tą pačią licenciją.",

	// Footer links. The output-format labels are technical names and stay
	// identical in every locale.
	"footer.preferences": "nuostatos",
	"footer.about":       "apie",
	"footer.config":      "konfigūracija",
	"footer.stats":       "statistika",
	"footer.search":      "ieškoti",
	"footer.json":        "json",
	"footer.rss":         "rss",
	"footer.opensearch":  "opensearch",
}
