package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"backend/internal/auth"
	"backend/internal/config"
	"backend/internal/database"
	"backend/internal/router"
	"backend/internal/server"
	"backend/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}
	if cfg.Server.StartupTimeout <= 0 {
		cfg.Server.StartupTimeout = config.DefaultStartupTimeout
	}
	if cfg.Server.ShutdownTimeout <= 0 {
		cfg.Server.ShutdownTimeout = config.DefaultShutdownTimeout
	}

	startupCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.StartupTimeout)
	defer cancel()
	db, err := database.NewPostgres(startupCtx, cfg.Database)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	slog.Info("connected to database")

	// Initialize R2 storage
	r2Storage, err := storage.NewR2Storage(startupCtx, storage.R2Config{
		AccountID:      cfg.R2.AccountID,
		AccessKeyID:    cfg.R2.AccessKeyID,
		SecretAccessKey: cfg.R2.SecretAccessKey,
		BucketName:     cfg.R2.BucketName,
	})
	if err != nil {
		slog.Error("failed to initialize R2 storage", "error", err)
		os.Exit(1)
	}
	slog.Info("initialized R2 storage")

	routes, err := router.New(db, cfg, auth.NewPGStore(db), db, r2Storage)
	if err != nil {
		slog.Error("failed to create router", "error", err)
		os.Exit(1)
	}
	httpServer := server.New(cfg.Server.Address(), routes, cfg.Server.ShutdownTimeout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.Info("starting server", "addr", cfg.Server.Address(), "mode", cfg.Server.Mode)
	if err := httpServer.Run(ctx); err != nil {
		slog.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}
