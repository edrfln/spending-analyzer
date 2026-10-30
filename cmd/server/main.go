package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/edrfln/spending-analyzer/internal/config"
	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func main() {
	var portFlag int
	flag.IntVar(&portFlag, "port", 0, "server port (overrides PORT environment variable)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", slog.String("error", err.Error()))
		os.Exit(1)
	}
	if portFlag != 0 {
		cfg.Port = portFlag
	}

	var handler slog.Handler
	if cfg.Env == "production" {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	} else {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)

	// 1. Initialize SQLite store (applies WAL pragma and embedded migrations)
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		logger.Error("failed to open database store", slog.String("path", cfg.DBPath), slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("failed to close database store", slog.String("error", err.Error()))
		}
	}()

	// 2. Initialize Ingest Service
	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(filepath.Join(filepath.Dir(cfg.DBPath), "uploads")),
		ingest.WithParsersDir("parsers"),
	)

	// 3. Initialize Enrichment Pipeline & HTTP Server Handler
	enrichPipeline := enrich.NewPipeline(st, nil, cfg.OwnerNames)
	apiServer := httpapi.NewServer(st, ingestSvc, logger, httpapi.WithEnrichPipeline(enrichPipeline))
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Logger: logger,
		Server: apiServer,
	})

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("starting server", slog.String("addr", addr), slog.String("env", cfg.Env), slog.String("db", cfg.DBPath))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErrors:
		logger.Error("server failed", slog.String("error", err.Error()))
		os.Exit(1)
	case sig := <-shutdown:
		logger.Info("shutdown signal received", slog.String("signal", sig.String()))

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			srv.Close()
			logger.Error("could not stop server gracefully", slog.String("error", err.Error()))
			os.Exit(1)
		}
		logger.Info("server stopped gracefully")
	}
}
