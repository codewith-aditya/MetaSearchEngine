package limiter

import (
	"net/http"
	"strings"
)

// botTokens are substrings that identify automation. They are matched against
// the lower-cased User-Agent.
//
// The list is deliberately about *tools*, not about "crawlers are bad": a
// well-behaved crawler that respects robots.txt is still automation, and the
// operator of a public instance can decide to allow it by disabling bot
// detection.
var botTokens = []string{
	"bot", "crawl", "spider", "scrap", "slurp", "archiver",
	"curl/", "wget/", "httpie/", "aria2/",
	"python-requests", "python-urllib", "aiohttp", "httpx",
	"go-http-client", "java/", "okhttp", "libwww-perl", "httpclient",
	"node-fetch", "axios/", "undici", "got/", "reqwest",
	"headlesschrome", "phantomjs", "puppeteer", "playwright", "selenium",
	"facebookexternalhit", "whatsapp/", "telegrambot", "discordbot",
	"googlebot", "bingbot", "yandex", "baiduspider", "duckduckbot",
	"semrush", "ahrefs", "mj12", "dotbot", "petalbot", "bytespider",
	"gptbot", "ccbot", "claudebot", "perplexitybot", "anthropic-ai",
	"zapier", "ifttt", "postman", "insomnia",
}

// LooksLikeBot scores how much a request looks like automation rather than a
// person using a browser.
//
// Hard signals decide alone: no User-Agent, a User-Agent naming a tool, or a
// User-Agent that does not start with "Mozilla/". Soft signals add up and
// cross a threshold, because privacy tools legitimately strip some headers —
// blocking on a single missing header would lock out real users.
//
// The second return value explains the verdict for logs and the reject page.
func LooksLikeBot(r *http.Request) (bool, string) {
	if r == nil {
		return false, ""
	}

	agent := strings.TrimSpace(r.Header.Get("User-Agent"))
	if agent == "" {
		return true, "no User-Agent header"
	}
	lower := strings.ToLower(agent)
	for _, token := range botTokens {
		if strings.Contains(lower, token) {
			return true, "User-Agent identifies automation"
		}
	}
	if !strings.HasPrefix(agent, "Mozilla/") {
		return true, "User-Agent is not a browser"
	}

	score := 0
	if !strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") {
		score++
	}
	if strings.TrimSpace(r.Header.Get("Accept-Language")) == "" {
		score++
	}
	if r.Header.Get("Sec-Fetch-Mode") == "" {
		score++
	}
	if r.Header.Get("Upgrade-Insecure-Requests") == "" {
		score++
	}

	if score >= 2 {
		return true, "browser headers are inconsistent"
	}
	return false, ""
}

// IsDocumentRequest reports whether the client asked for a rendered page, as
// opposed to an API format. Bot heuristics are only meaningful for the former:
// a script asking for JSON is a first-class use of this instance.
//
// "Document" is the safe default. A request is only treated as an API call when
// it asks for one explicitly — `format=json|csv|rss`, or an Accept header that
// names such a format and does not include text/html. Treating a missing or
// wildcard Accept (`*/*`, which is what scrapers send) as "not a document"
// would hand every script a free pass through the bot gate.
func IsDocumentRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format"))) {
	case "", "html":
	default:
		return false
	}

	accept := strings.ToLower(r.Header.Get("Accept"))
	if strings.Contains(accept, "text/html") {
		return true
	}
	for _, api := range []string{"application/json", "text/csv", "application/rss+xml", "application/atom+xml"} {
		if strings.Contains(accept, api) {
			return false
		}
	}
	return true
}

// APIKeyFromRequest reads the API key from X-API-Key or Authorization: Bearer.
func APIKeyFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return ""
}
