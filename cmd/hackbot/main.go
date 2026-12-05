// Command hackbot runs the Hackbot API server.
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

	"github.com/dhinesh2411/hackbot/db"
	"github.com/dhinesh2411/hackbot/internal/config"
	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/database"
	"github.com/dhinesh2411/hackbot/internal/httpapi"
	"github.com/dhinesh2411/hackbot/internal/logbuf"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/orchestrator"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		addr        = flag.String("addr", "", "listen address (overrides HACKBOT_ADDR)")
		migrateOnly = flag.Bool("migrate-only", false, "apply migrations and exit")
		noMigrate   = flag.Bool("no-migrate", false, "skip migrations at startup")
		showVer     = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Println(httpapi.Version)
		return nil
	}

	logRing := logbuf.New(2000)
	baseHandler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()})
	logger := slog.New(logbuf.NewHandler(baseHandler, logRing))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.LogWarnings(logger)
	listenAddr := cfg.Addr
	if *addr != "" {
		listenAddr = *addr
	}
	if !strings.Contains(listenAddr, ":") {
		return fmt.Errorf("invalid listen address %q", listenAddr)
	}
	if *addr != "" && strings.TrimSpace(os.Getenv("HACKBOT_API_URL")) == "" {
		cfg.APIURL = deriveAPIURL(listenAddr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if !*noMigrate {
		res, err := database.Migrate(ctx, pool, db.Migrations(), logger)
		if err != nil {
			return err
		}
		logger.Info("migrations complete", "applied", len(res.Applied), "already_applied", len(res.Skipped))
	} else if *migrateOnly {
		return errors.New("-migrate-only requires migrations (do not combine with -no-migrate)")
	}
	if *migrateOnly {
		return nil
	}

	srv, err := httpapi.New(cfg, pool, logger)
	if err != nil {
		return err
	}
	srv.SetLogBuffer(logRing)
	if n, ns, err := srv.Store().ReconcileOrphanRuns(ctx); err != nil {
		logger.Warn("reconcile orphan runs", "err", err)
	} else if n > 0 || ns > 0 {
		logger.Warn("reconciled rows left active by a previous process", "tasks", n, "sessions", ns)
	}

	// ── agent runner ─────────────────────────────────────────────────────────
	cipher, err := cryptoutil.New(cfg.EncryptionKey)
	if err != nil {
		return err
	}
	runner := opencode.NewCLIRunner(cfg.OpenCodeBin, logger)
	serviceToken, err := srv.ServiceToken()
	if err != nil {
		return err
	}
	mgr := orchestrator.New(srv.Store(), orchestrator.Config{
		WorkDir:            cfg.WorkDir,
		OpenCodeBin:        cfg.OpenCodeBin,
		APIURL:             cfg.APIURL,
		SessionTimeout:     cfg.SessionTimeout,
		PlannerTimeout:     cfg.PlannerTimeout,
		MaxPlannerRounds:   cfg.MaxPlannerRounds,
		MaxIntentsPerRound: cfg.MaxIntentsPerRound,
		FindingThreshold:   cfg.FindingThreshold,
		ApprovalTimeout:    cfg.ApprovalTimeout,
		ProviderEnvNames:   cfg.OpenCodeEnvPassthrough,
		BrowserURL:         cfg.BrowserURL,
		BrowserToken:       cfg.BrowserToken,
	}, cipher, runner, serviceToken, srv.PublishEvent, logger)
	mgr.SetAPIURL(cfg.APIURL)
	srv.SetTaskRunner(mgr)
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		mgr.StopAll(stopCtx)
	}()

	go runJanitor(ctx, srv, logger)

	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout intentionally 0: SSE streams are long-lived.
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("hackbot listening", "addr", listenAddr, "version", httpapi.Version)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	}
}

// runJanitor expires overdue approvals and notifies SSE subscribers.
func runJanitor(ctx context.Context, srv *httpapi.Server, logger *slog.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			srv.NotifyStaleApprovals(ctx)
			expired, err := srv.Store().ExpireApprovals(ctx)
			if err != nil {
				logger.Warn("expire approvals", "err", err)
				continue
			}
			for _, e := range expired {
				item, err := srv.Store().GetApproval(ctx, e.ID)
				if err != nil {
					logger.Warn("load expired approval", "id", e.ID, "err", err)
					continue
				}
				srv.Broker().Publish(httpapi.Event{
					Type: "approval.expired", TaskID: &item.TaskID,
					EngagementID: &item.EngagementID, Data: item,
				})
				logger.Info("approval expired", "approval_id", e.ID, "tool_call_id", e.ToolCallID)
			}
		}
	}
}

func deriveAPIURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return "http://127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func logLevel() slog.Level {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HACKBOT_LOG_LEVEL"))) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
