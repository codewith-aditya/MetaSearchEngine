package plugin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// defaultTorExitListURL is the Tor Project's bulk exit list: one address per
// line, refreshed by them every few minutes.
const defaultTorExitListURL = "https://check.torproject.org/torbulkexitlist"

// torCheck tells a visitor when their request arrives from a Tor exit node.
//
// It is the only plugin that touches the network. The list is cached for an
// hour and a failed refresh falls back to the previous list, because a Tor
// check is a courtesy, not a dependency.
type torCheck struct {
	client *netx.Client
	url    string
	ttl    time.Duration
	// fetchTimeout bounds one list download.
	fetchTimeout time.Duration

	mu      sync.Mutex
	exits   map[string]struct{}
	fetched time.Time
}

// newTorCheck builds the plugin from the configuration.
func newTorCheck(cfg *config.Config) *torCheck {
	return &torCheck{
		client:       netx.NewClient(cfg.Outgoing),
		url:          defaultTorExitListURL,
		ttl:          time.Hour,
		fetchTimeout: 3 * time.Second,
	}
}

func (t *torCheck) Name() string { return "tor_check" }

func (t *torCheck) Answer(ctx context.Context, q Query) (*Answer, error) {
	ip := strings.TrimSpace(q.ClientIP)
	if net.ParseIP(ip) == nil {
		return nil, nil
	}

	isExit, err := t.isExit(ctx, ip)
	if err != nil || !isExit {
		return nil, nil
	}

	return &Answer{Answers: []models.Answer{{
		Answer: "Your request reached this instance through a Tor exit node, so the engines see that address rather than your own.",
		URL:    "https://check.torproject.org/",
		Engine: t.Name(),
	}}}, nil
}

// isExit reports whether ip is in the exit list.
func (t *torCheck) isExit(ctx context.Context, ip string) (bool, error) {
	list, err := t.list(ctx)
	if err != nil && list == nil {
		return false, err
	}
	// A stale list is still useful: report from it and let the caller log.
	_, found := list[ip]
	return found, nil
}

// list returns the cached exit list, refreshing it when stale. The lock is held
// during the refresh so a burst of requests triggers one download, not one per
// request.
func (t *torCheck) list(ctx context.Context) (map[string]struct{}, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.exits) > 0 && time.Since(t.fetched) < t.ttl {
		return t.exits, nil
	}

	fetchCtx, cancel := context.WithTimeout(ctx, t.fetchTimeout)
	defer cancel()

	req := netx.NewRequest(http.MethodGet, t.url)
	req.SetHeader("Accept", "text/plain")
	resp, err := t.client.Do(fetchCtx, req)
	if err != nil {
		return t.exits, err
	}

	parsed := parseExitList(resp.Body)
	if len(parsed) == 0 {
		return t.exits, errors.New("plugin: tor exit list was empty")
	}

	t.exits = parsed
	t.fetched = time.Now()
	return t.exits, nil
}

// parseExitList reads one address per line, ignoring comments and junk.
func parseExitList(body []byte) map[string]struct{} {
	out := make(map[string]struct{}, 2048)
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if net.ParseIP(line) == nil {
			continue
		}
		out[line] = struct{}{}
	}
	return out
}
