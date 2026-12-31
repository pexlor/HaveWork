package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"recruitpulse/internal/adapter"
	"recruitpulse/internal/api"
	"recruitpulse/internal/model"
	"recruitpulse/internal/service"
	"recruitpulse/internal/store"
)

func main() {
	addr := flag.String("addr", envOr("ADDR", envOr("PORT", ":8080")), "HTTP listen address")
	dbPath := flag.String("db", envOr("DB_PATH", "./data/recruitpulse.db"), "SQLite database path")
	cors := flag.String("cors", envOr("CORS_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173"), "comma-separated allowed CORS origins")
	autoInitial := flag.Bool("auto-initial-sync", envBool("AUTO_INITIAL_SYNC", true), "run an initial sync when the database has no snapshots")
	frontendDir := flag.String("frontend", envOr("FRONTEND_DIR", "./frontend/dist"), "frontend static directory to serve")
	flag.Parse()

	if !strings.HasPrefix(*addr, ":") && !strings.Contains(*addr, "://") && !strings.Contains(*addr, ":") {
		*addr = ":" + *addr
	}

	loc, err := time.LoadLocation(model.DefaultTimezone)
	if err != nil {
		slog.Error("load timezone failed", "error", err)
		os.Exit(1)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		slog.Error("open store failed", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	if err := st.MarkInterruptedRuns(time.Now()); err != nil {
		slog.Warn("mark interrupted runs failed", "error", err)
	}

	adapters := adapter.DefaultAdapters()
	syncService := service.NewSyncService(st, adapters, loc)
	scheduler := service.NewScheduler(st, syncService.Trigger, loc)
	apiServer := api.NewServer(st, syncService, scheduler, adapters, loc, splitCSV(*cors))

	var handler http.Handler = apiServer.Handler()
	if info, statErr := os.Stat(*frontendDir); statErr == nil && info.IsDir() {
		root := http.NewServeMux()
		root.Handle("/api/", apiServer.Handler())
		root.Handle("/", http.FileServer(http.Dir(*frontendDir)))
		handler = root
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	scheduler.Start()
	go func() {
		slog.Info("recruitpulse api listening", "addr", *addr, "db", *dbPath, "companies", len(adapters))
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			slog.Error("http server stopped unexpectedly", "error", serveErr)
			os.Exit(1)
		}
	}()

	if *autoInitial {
		hasSnapshots, snapshotErr := st.HasSnapshots()
		if snapshotErr == nil && !hasSnapshots {
			if run, accepted, triggerErr := syncService.Trigger("initial"); triggerErr != nil {
				slog.Warn("initial sync failed to start", "error", triggerErr)
			} else if accepted {
				slog.Info("initial sync started", "run_id", run.ID)
			}
		}
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	slog.Info("shutting down")
	scheduler.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		slog.Warn("http server shutdown failed", "error", err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch value {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
