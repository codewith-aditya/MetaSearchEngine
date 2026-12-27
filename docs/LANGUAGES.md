# Languages

Three separate things wear the word "language" in a metasearch engine, and they
are independent on purpose:

| Layer | What it decides | Where it lives |
|---|---|---|
| **UI locale** | the words on the page: headings, buttons, hints | `internal/i18n/catalog*.go` |
| **Search language** | which language's pages the engines are asked for | `internal/i18n/search_locales.go` |
| **Engine support** | how that request reaches each engine | adapters + `applyLanguage` in `internal/search` |

A German speaker searching Japanese pages with an English UI is a valid
configuration, and all three above are set separately
(`?language=`, the preferences cookie, `settings.yml`).

---

## 1. UI locales — 61

The catalogue ships the 60 locales SearXNG ships plus Hindi, which this
instance already had:

`af bg bn bo ca cs cy da de dv el en eo es et eu fa fi fil fr ga gl he hi hr hu
ia id it ja ko lt lv ml ms nb nl oc pa pap pl pt pt-BR ro ru si sk sl sr sv szl
ta te th tr tt uk vi zh zh-Hant`

Every catalogue carries exactly the same message keys (79 of them) and the tests
fail on a missing or extra key, so a new string cannot ship translated in one
language and silently English in another. A key with no translation falls back to
English, and a locale code is matched leniently: `de-AT`, `de_at` and `DE` all
select German, while `pt-BR` and `zh-Hant` are their own catalogues.

**These translations are machine-drafted.** They were written as a starting
point, not reviewed by native speakers. The English catalogue is the source of
truth and is hand-written; treat the other 60 as a baseline that a native
speaker should improve. That is stated here because a search engine claiming
"61 languages" usually means "61 translations we stand behind", and this one
does not yet.

### Right-to-left

`ar`, `fa`, `he` and `dv` render with `<html dir="rtl">`. The stylesheet uses
logical properties (`border-inline-start`, `padding-inline-start`,
`inset-inline-end`, `text-align: start`) so a direction flip does not need a
second stylesheet. Result snippets, which are arbitrary text from the web, keep
their own direction: the browser applies the paragraph direction per element.

### Plurals, numbers, dates

- **Plurals**: five rules cover the catalogue — one/other (most), single form
  (`ja ko zh th vi id ms tr hi bn ml ta te si pa bo fil`), Slavic
  (`ru uk sr hr bg`), Czech/Slovak (`cs sk`) and Polish (`pl`).
  CLDR's `zero`/`two` categories (Arabic, Welsh, Irish) are **not** implemented:
  those locales use their general plural form. The rule is enforced by
  `TestPluralRules`, which requires an entry for every locale.
- **Numbers**: separators per locale — `1,234.5` in English and Chinese,
  `1.234,5` in German and Spanish, `1 234,5` (no-break space) in French, Polish,
  Swedish, Finnish, Norwegian, Czech, Slovak, Estonian, Latvian, Lithuanian,
  Hungarian, Ukrainian, Bulgarian, Esperanto, Occitan, Afrikaans and Silesian.
  Indic digit grouping (`12,34,567`) is **not** implemented: those locales group
  by three like English.
- **Dates**: a per-locale pattern — `27 Dec 2026` in English, `27.12.2026` in
  German and most of Europe, `2026年12月27日` in Chinese, `2026-12-27` in Swedish
  and Lithuanian, `12/27/2026` in Filipino. Month names are spelled out only for
  the locales where the pattern uses them.

## 2. Search languages — 110 codes

`internal/i18n/search_locales.go` is the table ported from SearXNG's
`searx/sxng_locales.py`: 43 languages plus 67 region variants, each with its
native name, region name and flag. The picker shows all of them (the sidebar list
scrolls), `settings.yml → search.languages` narrows the list, and the query forms
are:

```
/search?q=hola&language=es        # query parameter
/search?q=:es hola                # bang inside the query
```

`auto` (the default) and `all` mean "no preference", which is not the same as
English: the engines decide.

## 3. How the choice reaches an engine

Two paths, and most engines only have the second:

1. **A real parameter**, inside the adapter: Google `lr=lang_de`, Bing `setlang`,
   DuckDuckGo `kl=de-de`, Brave `country`, Qwant `locale`, Baidu and 360 search
   `Accept-Language` built from their own tables, Wikipedia a language-specific
   host.
2. **An `Accept-Language` header**, applied centrally in
   `internal/search/search.go`. Every engine gets it, because most of them have
   no language field: Mojeek, Marginalia, the wikis and the long tail localise
   from the header alone. An adapter that set its own value keeps it, and
   `send_accept_language_header: false` on an engine's `settings.yml` entry turns
   it off for that engine.

The UI locale rides along: `?language=de` switches the interface to German as
well, because that is the language the visitor is reading. `?language=ue` — a
code with no catalogue — is a search language only, and the UI stays as it was.

## 4. Adding a language

1. **UI**: copy the English block from `catalog.go` into a new
   `var <name>Catalogue = catalogue{...}`, translate all 79 values keeping the
   `%d`/`%s` verbs, add the code to `localeNames` and the var to `catalogues` in
   `catalog.go`, and make sure `pluralRules`, `numberFormats` and `dateFormats`
   have an entry (`TestPluralRules`, `TestNumberFormats`, `TestDateFormats` fail
   otherwise).
2. **Search language**: if SearXNG added it, add the row to
   `search_locales.go`; nothing else is needed, because the header path is
   generic.
3. **Right-to-left**: add the code to `rtlLocales` in `i18n.go` if the script is
   RTL — the templates and stylesheet need no change.
4. Run `go test ./internal/i18n/ ./internal/web/`.
