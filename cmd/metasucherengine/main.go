// Command metasucherengine runs the metasearch instance.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/preflight"
	"metasucherengine/internal/search"
	"metasucherengine/internal/version"
	"metasucherengine/internal/web"
)

func main() {
	if err := run(); err != nil {
		// A failed engine check already printed its report, so a second fatal
		// line would only repeat it.
		if !errors.Is(err, errEnginesFailed) {
			fmt.Fprintln(os.Stderr, "fatal:", err)
		}
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("c", envOr("METASUCHERENGINE_SETTINGS_PATH", "settings.yml"), "path to settings.yml")
	port := flag.Int("p", 0, "override server.port")
	bind := flag.String("b", "", "override server.bind_address")
	debug := flag.Bool("d", false, "enable debug logging")
	showVersion := flag.Bool("version", false, "print the version and exit")
	checkEngines := flag.Bool("check-engines", false, "probe every enabled engine once, print the report and exit")
	checkJSON := flag.Bool("check-engines-json", false, "print the -check-engines report as JSON")
	checkQuery := flag.String("query", preflight.DefaultQuery, "query sent by -check-engines")
	checkTimeout := flag.Duration("check-timeout", preflight.DefaultTimeout, "per-engine timeout for -check-engines")
	mcpStdio := flag.Bool("mcp", false, "serve the Model Context Protocol on stdin/stdout and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return nil
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if *port > 0 {
		cfg.Server.Port = *port
	}
	if *bind != "" {
		cfg.Server.BindAddress = *bind
	}
	if *debug {
		cfg.General.Debug = true
	}

	level := slog.LevelInfo
	if cfg.General.Debug {
		level = slog.LevelDebug
	}
	// -check-engines-json asks for the same probes in another shape, so it
	// implies -check-engines. The report is the product of the run and goes to
	// stdout, so the diagnostics must not: a single log line would break the
	// JSON output.
	report := *checkEngines || *checkJSON
	logOut := os.Stdout
	if report {
		logOut = os.Stderr
	}
	log := slog.New(slog.NewTextHandler(logOut, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	if report {
		return checkEnginesReport(cfg, log, preflight.Options{
			Query:   *checkQuery,
			Timeout: *checkTimeout,
			JSON:    *checkJSON,
		})
	}

	if *mcpStdio {
		return runMCPServer(cfg, log)
	}

	searcher, err := search.New(cfg, log)
	if err != nil {
		return err
	}

	srv, err := web.New(cfg, searcher, log)
	if err != nil {
		return err
	}
	defer srv.Close()
	defer searcher.Close()

	addr := net.JoinHostPort(cfg.Server.BindAddress, fmt.Sprint(cfg.Server.Port))
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Warn about engine types that have no Go implementation, once.
	if unknown := missingEngines(cfg); len(unknown) > 0 {
		log.Warn("engines configured but not implemented in this build",
			"count", len(unknown), "engines", strings.Join(unknown, ", "))
	}

	if !cfg.SecretKeyConfigured() {
		log.Warn("server.secret_key is not set: preferences cookies are signed with a key derived from the host name",
			"hint", "set server.secret_key or METASUCHERENGINE_SECRET_KEY")
	}

	log.Info("metasucherengine starting",
		"version", version.Version,
		"addr", addr,
		"engines", len(searcher.Engines()),
		"categories", strings.Join(cfg.Categories(), ", "),
		"limiter", cfg.Server.Limiter,
		"trusted_proxies", len(cfg.Server.TrustedProxies),
		"settings", cfg.Path,
	)

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return fmt.Errorf("listen on %s: %w", addr, err)
	case sig := <-stop:
		log.Info("shutting down", "signal", sig.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(ctx)
}

// missingEngines reports configured engines whose type is not compiled in.
func missingEngines(cfg *config.Config) []string {
	known := map[string]bool{}
	for _, key := range engineKeys() {
		known[key] = true
	}
	var out []string
	for _, ec := range cfg.Engines {
		if ec.IsEnabled() && !known[strings.ToLower(ec.Engine)] {
			out = append(out, ec.Name)
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
