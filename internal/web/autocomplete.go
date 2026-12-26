package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"metasucherengine/internal/suggest"
)

// autocompleteBudget bounds one suggestion request end to end. The service
// already bounds each backend; this is the outer guard for slow handlers.
const autocompleteBudget = 4 * time.Second

// handleAutocomplete answers /autocompleter with a bare JSON array, matching
// what SearXNG's clients expect:
//
//	["golang generics", "golang generic struct"]
//
// A disabled instance answers 404; a query below the configured minimum
// answers 200 with an empty array, because "nothing to suggest yet" is not an
// error and must not make the search box flash an error.
func (srv *Server) handleAutocomplete(w http.ResponseWriter, r *http.Request) {
	if !srv.suggest.Enabled() {
		srv.writeJSONStatus(w, http.StatusNotFound, map[string]string{
			"error": "autocomplete is disabled on this instance",
		})
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	language := srv.autocompleteLanguage(r)

	ctx, cancel := context.WithTimeout(r.Context(), autocompleteBudget)
	defer cancel()

	suggestions, err := srv.suggest.Suggest(ctx, query, language)
	switch {
	case errors.Is(err, suggest.ErrDisabled):
		// The configured engines turned out to have no suggestion endpoint:
		// same answer as a disabled instance, without asking again next time.
		srv.suggest.Disable()
		srv.writeJSONStatus(w, http.StatusNotFound, map[string]string{
			"error": "autocomplete is disabled on this instance",
		})
		return
	case errors.Is(err, suggest.ErrTooShort):
		suggestions = nil
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		srv.log.Debug("autocomplete timed out", "query", query)
		suggestions = nil
	case err != nil:
		// Suggestions are a convenience: degrade to "none" and keep the
		// reason in the log instead of failing the request.
		srv.log.Warn("autocomplete failed", "query", query, "error", err)
		suggestions = nil
	}
	if suggestions == nil {
		suggestions = []string{}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=10")
	enc := json.NewEncoder(w)
	if err := enc.Encode(suggestions); err != nil {
		srv.log.Debug("encode suggestions", "error", err)
	}
}

// autocompleteLanguage resolves the language for a suggestion request:
// explicit parameter, then the stored preference, then nothing (backend
// default). "auto" means "let the backend decide".
func (srv *Server) autocompleteLanguage(r *http.Request) string {
	language := strings.TrimSpace(r.URL.Query().Get("language"))
	if language == "" {
		language = srv.preferences(r).Language
	}
	if language == "" || strings.EqualFold(language, "auto") || strings.EqualFold(language, "all") {
		return ""
	}
	return language
}

// writeJSONStatus writes payload with an explicit status code.
func (srv *Server) writeJSONStatus(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		srv.log.Debug("encode json", "error", err)
	}
}
