package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"metasucherengine/internal/config"
	"metasucherengine/internal/preflight"
	"metasucherengine/internal/search"
)

// errEnginesFailed tells main to exit 1 without printing a second fatal line:
// the report already named the engines that failed.
var errEnginesFailed = errors.New("one or more engines failed the check")

// checkEnginesReport probes every enabled engine once and prints the report.
//
// The searcher is built exactly as the server builds it, so the check sees the
// same engine set, the same per-engine timeouts and the same proxy routing:
// anything the report calls broken is broken for real queries too.
func checkEnginesReport(cfg *config.Config, log *slog.Logger, opts preflight.Options) error {
	searcher, err := search.New(cfg, log)
	if err != nil {
		return err
	}
	defer searcher.Close()

	client, err := preflight.Client(cfg)
	if err != nil {
		return err
	}
	opts.Client = client
	opts.Proxy = preflight.ProxyResolver(cfg, searcher.ProxyPool())

	// Ctrl-C abandons the remaining probes instead of waiting out every
	// per-engine timeout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	results := preflight.Run(ctx, searcher.Engines(), opts)
	if err := preflight.Write(os.Stdout, results, opts); err != nil {
		return err
	}
	if preflight.ExitCode(results) != 0 {
		return errEnginesFailed
	}
	return nil
}
