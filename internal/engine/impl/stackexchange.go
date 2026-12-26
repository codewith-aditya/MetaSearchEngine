package impl

import (
	"context"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// stackexchange is the Stack Exchange network search: the same
// search/advanced endpoint as stackoverflow, pointed at whichever site the
// settings entry names (`site: stackoverflow` in settings.yml). Parsing is
// shared with stackoverflow because the payload shape does not depend on the
// site — only the links it returns do.
type stackexchange struct{ *engine.Base }

func init() {
	engine.Register("stackexchange", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &stackexchange{Base: engine.NewBase(cfg, engine.Info{
			Name:       "stackexchange",
			Key:        "stackexchange",
			Shortcut:   "se",
			Categories: engine.JoinCategories("it"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

func (s *stackexchange) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	return stackExchangeRequest(stackExchangeSite(s.Config()), q, s.Info().MaxPage)
}

func (s *stackexchange) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	return stackExchangeResults(s.Info().Name, resp.Body)
}

// stackExchangeSite reads the `site` option of the settings entry. Stack
// Overflow is the default so the engine still answers when the key is missing.
func stackExchangeSite(cfg config.EngineConfig) string {
	site := strings.ToLower(strings.TrimSpace(cfg.ExtraStr("site", "stackoverflow")))
	if site == "" {
		return "stackoverflow"
	}
	return site
}
