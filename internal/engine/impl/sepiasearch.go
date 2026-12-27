package impl

import (
	"context"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// sepiasearch searches SepiaSearch, the PeerTube project's own search engine:
// one PeerTube instance whose catalogue is the global index of every instance
// that agreed to be crawled ("the whole federation, not one server").
//
// The endpoint is the ordinary PeerTube video search, so the payload, the
// paging and the result mapping are the ones in peertube.go:
//
//	GET https://sepiasearch.org/api/v1/search/videos?search=json&count=20&start=0
//	{"total": 130, "data": [{"name": "`jq`: deal with `JSON` like a boss",
//	  "url": "https://videos-libr.es/videos/watch/d56be14b-...",
//	  "thumbnailPath": "/lazy-static/thumbnails/dbd3d88f-....png",
//	  "thumbnails": [{"height": 480, "fileUrl":
//	    "https://sepiasearch.org/images-proxy/.../aHR0cHM6..."}],
//	  "channel": {"displayName": "JdLL"}, "duration": 3397, "views": 72,
//	  "publishedAt": "2026-06-04T19:21:35.628Z"}]}
//
// Two differences to a plain instance matter. Every hit is remote, so `url`
// always names another host (videos-libr.es, tube.tchncs.de, ...). And the
// thumbnails are rewritten through sepiasearch.org/images-proxy with the origin
// base64 encoded into the path; they are used as given, because a reader cannot
// resolve the origin host from the id alone.
//
// Verified on 2026-12-27: 130 hits for "json" (137 kB, 20 per page) and 20 for
// "golang" (131 kB); page 2 (start=20) answers a different page. This is why
// the engine exists next to `peertube`: a single instance only sees its own
// catalogue plus what it federated, while SepiaSearch reaches all of them.
// `base_url:` still moves it to a mirror.
type sepiasearch struct{ *engine.Base }

const (
	// sepiaDefaultBase is the index verified on 2026-12-27.
	sepiaDefaultBase = "https://sepiasearch.org"
)

func init() {
	engine.Register("sepiasearch", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &sepiasearch{Base: engine.NewBase(cfg, engine.Info{
			Name:       "sepiasearch",
			Key:        "sepiasearch",
			Shortcut:   "sps",
			Categories: engine.JoinCategories(models.CategoryVideos),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
			Timeout:    peerTubeTimeout,
		})}, nil
	})
}

func (s *sepiasearch) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	return peerTubeRequest(s.Config(), sepiaDefaultBase, q, s.Info().MaxPage)
}

func (s *sepiasearch) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	return peerTubeResponse(resp, s.Info().Name)
}
