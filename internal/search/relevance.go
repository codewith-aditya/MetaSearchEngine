package search

import (
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"

	"metasucherengine/internal/models"
)

// This file is the relevance pass. Merging (merge.go) decides that two engines
// found the same page; this decides whether the page deserves the top of the
// answer. Everything here is a multiplier on the merge score, so a result can
// never be invented or dropped by it — only ranked.
//
// The five signals:
//
//	authority   an engine's output is not worth the same as every other's
//	agreement   several engines saying the same thing counts, but with a
//	            logarithm so three noise engines cannot outvote Google
//	coverage    does the result actually mention what was asked
//	intent      a dictionary page is not an answer to "best laptop 2025"
//	freshness   a query naming a year wants pages from that year

// authorityWeights lists the engines whose output is worth more or less than the
// neutral 1.0. Anything absent is neutral, so a new adapter needs no entry here.
//
// The tiers come from the measured behaviour in docs/ENGINES_QUALITY.md: the
// large indexes earn their top ranks, curated single-corpus engines are precise
// when they match but silent otherwise, and the small experimental indexes are
// useful for the long tail and noisy near the top.
//
// A settings.yml weight still applies on top of this, so an operator who
// disagrees can raise or lower any engine without touching this table.
var authorityWeights = map[string]float64{
	// Large indexes with their own relevance teams.
	"google":     1.45,
	"bing":       1.35,
	"duckduckgo": 1.3,
	"brave":      1.3,
	"startpage":  1.25,
	"qwant":      1.1,
	"yahoo":      1.1,
	"seznam":     1.05,
	"baidu":      0.9,
	"yandex":     0.9,

	// Curated single-corpus engines: precise when they match.
	"wikipedia":        1.25,
	"stackoverflow":    1.25,
	"github":           1.2,
	"arxiv":            1.2,
	"pubmed":           1.2,
	"semantic scholar": 1.15,
	"stackexchange":    1.1,
	"crossref":         1.1,
	"hackernews":       1.1,
	"openalex":         1.05,
	"gitlab":           1.05,

	// Small or experimental indexes: good for the long tail, noisy at the top.
	"mwmbl":         0.55,
	"rawweb":        0.5,
	"fynd":          0.55,
	"rightdao":      0.6,
	"reloado":       0.6,
	"wikimini":      0.6,
	"wiby":          0.65,
	"encyclosearch": 0.7,
	"yioop":         0.7,
	"searchmysite":  0.7,
	"authentic":     0.7,
	"marginalia":    0.8,

	// Galleries and knowledge cards: rarely the page a text query wanted.
	"flickr":            0.85,
	"deviantart":        0.85,
	"pinterest":         0.8,
	"wolfram alpha api": 0.8,
	"currency":          0.9,
	"timezone":          0.9,
}

// authority returns the trust multiplier of an engine.
func authority(name string) float64 {
	if w, ok := authorityWeights[strings.ToLower(name)]; ok {
		return w
	}
	return 1
}

// agreementFactor dampens consensus. SearXNG multiplies by the number of
// engines that returned the page, which lets three tiny indexes outvote a
// single Google first place. A logarithm keeps the signal without the runaway:
// two engines are worth twice one, three only 2.58 times, four exactly three.
func agreementFactor(positions int) float64 {
	if positions <= 1 {
		return 1
	}
	return 1 + math.Log2(float64(positions))
}

// relevanceStopwords are dropped before coverage is measured: they appear in
// every page and would make any result look relevant.
var relevanceStopwords = map[string]struct{}{
	"a": {}, "about": {}, "an": {}, "and": {}, "any": {}, "are": {}, "as": {},
	"at": {}, "be": {}, "best": {}, "but": {}, "by": {}, "can": {}, "do": {},
	"does": {}, "for": {}, "from": {}, "get": {}, "how": {}, "i": {}, "in": {},
	"is": {}, "it": {}, "its": {}, "me": {}, "my": {}, "of": {}, "on": {},
	"or": {}, "our": {}, "s": {}, "so": {}, "that": {}, "the": {}, "their": {},
	"then": {}, "there": {}, "these": {}, "this": {}, "to": {}, "was": {},
	"we": {}, "were": {}, "what": {}, "when": {}, "where": {}, "which": {},
	"who": {}, "why": {}, "will": {}, "with": {}, "you": {}, "your": {},
}

// relevanceTerms tokenises the query into the words a result has to mention.
// Single letters and punctuation are dropped; duplicates are collapsed.
func relevanceTerms(q *models.SearchQuery) []string {
	if q == nil {
		return nil
	}
	seen := make(map[string]struct{}, 8)
	out := make([]string, 0, 8)
	for _, field := range []string{q.Query, q.Raw} {
		for _, term := range strings.FieldsFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			term = strings.ToLower(term)
			if len([]rune(term)) < 2 {
				continue
			}
			if _, stop := relevanceStopwords[term]; stop {
				continue
			}
			if _, dup := seen[term]; dup {
				continue
			}
			seen[term] = struct{}{}
			out = append(out, term)
		}
		// Raw is only a fallback: Query already carries the tokens removed.
		if len(out) > 0 {
			break
		}
	}
	return out
}

// termVariants lists the forms of a query word that a page may carry: the word
// itself plus its crude stems (laptops/laptop, boxes/box, caching/cache). A real
// stemmer is a dependency and a source of surprises, so this only trims the four
// suffixes that actually differ between a query and a page.
func termVariants(term string) []string {
	out := []string{term}
	if len(term) < 5 {
		return out
	}
	for _, suffix := range []string{"ing", "ed", "es", "s"} {
		if !strings.HasSuffix(term, suffix) {
			continue
		}
		stem := strings.TrimSuffix(term, suffix)
		if len(stem) >= 3 && stem != term {
			out = append(out, stem)
		}
	}
	return out
}

// termMatches reports whether the text mentions any form of the term.
func termMatches(text, term string) bool {
	for _, variant := range termVariants(term) {
		if strings.Contains(text, variant) {
			return true
		}
	}
	return false
}

// termCoverage counts how many of the query terms appear in the result, and how
// many of those appear in the title (the strongest place to find them).
func termCoverage(terms []string, res *models.Result) (matched, inTitle int) {
	if res == nil || len(terms) == 0 {
		return 0, 0
	}
	title := strings.ToLower(res.Title)
	url := strings.ToLower(res.URL)
	content := strings.ToLower(res.Content)
	for _, term := range terms {
		switch {
		case termMatches(title, term):
			matched++
			inTitle++
		case termMatches(url, term), termMatches(content, term):
			matched++
		}
	}
	return matched, inTitle
}

// relevanceBoost rewards results that mention the query. A page that mentions
// none of the terms is not necessarily junk — the engine may know better — so it
// is pushed down rather than removed.
func relevanceBoost(terms []string, res *models.Result) float64 {
	if len(terms) == 0 {
		return 1
	}
	matched, inTitle := termCoverage(terms, res)
	if matched == 0 {
		return 0.35
	}
	coverage := float64(matched) / float64(len(terms))
	// 0.7 at zero coverage rising to 1.2 at full coverage: a gentle slope, so
	// coverage reorders near-ties without overriding engine agreement.
	boost := 0.7 + 0.5*coverage
	if len(terms) > 1 && float64(inTitle) >= 0.7*float64(len(terms)) {
		boost *= 1.15
	}
	return boost
}

// definitionHosts serve word lookups. Their pages mention the queried word in
// the title, which is why coverage alone cannot demote them.
var definitionHosts = []string{
	"merriam-webster.com",
	"dictionary.com",
	"thesaurus.com",
	"vocabulary.com",
	"collinsdictionary.com",
	"wordreference.com",
	"wiktionary.org",
	"yourdictionary.com",
	"ldoceonline.com",
	"deepl.com",
}

// archiveHosts serve mirrors and snapshots: usually a stale copy of a page the
// user could reach directly.
var archiveHosts = []string{
	"web.archive.org",
	"archive.org",
	"archive.ph",
	"cachedview.com",
	"translate.goog",
}

// intentWords mark a query that really does want a dictionary or a mirror.
var intentWords = []string{
	"meaning", "definition", "define", "synonym", "antonym", "thesaurus",
	"dictionary", "etymology", "translation", "translate", "pronunciation",
	"matlab", "arth", "mtlb", "archive", "cached", "snapshot", "wayback",
}

// hasIntent reports whether the query carries one of the words in the list.
func hasIntent(query string, words []string) bool {
	lowered := strings.ToLower(query)
	for _, word := range words {
		if strings.Contains(lowered, word) {
			return true
		}
	}
	return false
}

// hostAdjustment demotes hosts whose pages are systematically not what a search
// for this query was after. The demotion is deliberately large: the dictionary
// page for "laptop" outranking a laptop review is the failure mode it exists to
// fix, and it still survives further down the page.
func hostAdjustment(query string, res *models.Result) float64 {
	host := hostOf(res.URL)
	if host == "" {
		return 1
	}
	for _, h := range definitionHosts {
		if hostMatches(host, h) {
			if hasIntent(query, intentWords) {
				return 1
			}
			return 0.55
		}
	}
	for _, h := range archiveHosts {
		if hostMatches(host, h) {
			if hasIntent(query, intentWords) {
				return 1
			}
			return 0.6
		}
	}
	return 1
}

// hostMatches compares a host to a rule, ignoring a leading www. and allowing
// the rule to match a subdomain.
func hostMatches(host, rule string) bool {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	return host == rule || strings.HasSuffix(host, "."+rule)
}

// hostOf extracts the host of a result URL, without the www. prefix.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// yearRe finds a four digit year a query is pinned to.
func queryYears(query string) []int {
	var years []int
	for _, field := range strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsDigit(r)
	}) {
		if len(field) != 4 {
			continue
		}
		year := 0
		for _, r := range field {
			year = year*10 + int(r-'0')
		}
		if year >= 1990 && year <= 2100 {
			years = append(years, year)
		}
	}
	return years
}

// freshnessBoost rewards pages published around the year the query names. Most
// engines return no date at all, so an undated result is only nudged down, never
// buried.
func freshnessBoost(query string, res *models.Result, now time.Time) float64 {
	years := queryYears(query)
	if len(years) == 0 {
		return 1
	}
	target := years[0]
	for _, y := range years {
		if y > target {
			target = y
		}
	}
	if target > now.Year()+1 {
		// A future year is a product name, not a publication window.
		return 1
	}
	if res.PublishedDate == nil {
		return 0.92
	}
	published := res.PublishedDate.Year()
	switch {
	case published >= target-1 && published <= target+1:
		return 1.25
	case published <= target-4:
		return 0.85
	default:
		return 1.05
	}
}

// relevanceMultiplier is everything the ranking knows beyond "an engine put it
// at this position".
func relevanceMultiplier(q *models.SearchQuery, res *models.Result, now time.Time) float64 {
	relevance, host, freshness := relevanceParts(q, res, now)
	return relevance * host * freshness
}

// relevanceParts returns the three multipliers separately so a score breakdown
// can show which one moved a result. Keeping one implementation means explain=1
// can never disagree with the ranking itself.
func relevanceParts(q *models.SearchQuery, res *models.Result, now time.Time) (relevance, host, freshness float64) {
	if q == nil || res == nil {
		return 1, 1, 1
	}
	terms := relevanceTerms(q)
	return relevanceBoost(terms, res),
		hostAdjustment(q.Query, res),
		freshnessBoost(q.Query, res, now)
}

// diversify demotes repeats of a host out of the first window positions. Two
// hits from one site are usually a site with two good pages; five are usually a
// site that padded its markup. The demoted results are appended after the
// window, so nothing is lost — it just stops the top of the page from being one
// domain.
func diversify(results []models.Result, window, maxPerDomain int) []models.Result {
	if maxPerDomain <= 0 || len(results) == 0 {
		return results
	}
	if window <= 0 || window > len(results) {
		window = len(results)
	}
	perHost := make(map[string]int, 32)
	out := make([]models.Result, 0, len(results))
	demoted := make([]models.Result, 0, len(results)/4)
	for i, res := range results {
		host := hostOf(res.URL)
		if host == "" || i >= window {
			out = append(out, res)
			continue
		}
		if perHost[host] >= maxPerDomain {
			demoted = append(demoted, res)
			continue
		}
		perHost[host]++
		out = append(out, res)
	}
	// Keep the window itself diverse: only append demoted results once the
	// window is full.
	if len(out) < window {
		out = append(out, demoted...)
		return out
	}
	return append(out[:window], append(demoted, out[window:]...)...)
}

// normaliseDomain turns whatever a client sent into a comparable host: a bare
// domain, a host with a port, or a full URL are all accepted, because
// "https://news.ycombinator.com/" is what a user copies out of a browser.
func normaliseDomain(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return ""
	}
	if strings.Contains(value, "://") {
		if host := hostOf(value); host != "" {
			return strings.TrimPrefix(host, ".")
		}
	}
	value = strings.TrimPrefix(value, ".")
	value = strings.TrimPrefix(value, "www.")
	value = strings.TrimSuffix(value, ".")
	if host, _, found := strings.Cut(value, "/"); found {
		value = host
	}
	if host, _, found := strings.Cut(value, ":"); found {
		value = host
	}
	return value
}

// domainMatches reports whether host is the domain or a subdomain of it.
func domainMatches(host, domain string) bool {
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// filterDomains applies include_domains / exclude_domains to the merged results.
//
// Exclusion runs first and wins: a host that appears in both lists is dropped,
// because a blacklist is a statement about what must not appear and a whitelist
// is only a narrowing of the set. An empty include list means "no restriction",
// not "match nothing", which is the trap that would return zero results for every
// request that only sets exclusions.
func filterDomains(results []models.Result, include, exclude []string) []models.Result {
	if len(include) == 0 && len(exclude) == 0 {
		return results
	}
	keep := make([]string, 0, len(include))
	for _, raw := range include {
		if domain := normaliseDomain(raw); domain != "" {
			keep = append(keep, domain)
		}
	}
	drop := make([]string, 0, len(exclude))
	for _, raw := range exclude {
		if domain := normaliseDomain(raw); domain != "" {
			drop = append(drop, domain)
		}
	}
	if len(keep) == 0 && len(drop) == 0 {
		return results
	}

	out := make([]models.Result, 0, len(results))
	for _, res := range results {
		host := hostOf(res.URL)
		excluded := false
		for _, domain := range drop {
			if domainMatches(host, domain) {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		if len(keep) > 0 {
			allowed := false
			for _, domain := range keep {
				if domainMatches(host, domain) {
					allowed = true
					break
				}
			}
			if !allowed {
				continue
			}
		}
		out = append(out, res)
	}
	return out
}
