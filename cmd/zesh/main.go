package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/server"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal application error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.App.SlogLevel(),
	}))
	slog.SetDefault(logger)

	slog.Info("starting Zesh platform",
		"env", cfg.App.Env,
		"port", cfg.Server.Port,
		"sandbox_image", cfg.Sandbox.RunnerImage,
	)

	dbCtx, cancelDB := context.WithTimeout(context.Background(), 10*time.Second)
	database, err := db.New(dbCtx, cfg.Database)
	cancelDB()
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	defer func() {
		slog.Info("closing database connections...")
		database.Close()
		slog.Info("database closed")
	}()

	sandboxMgr, err := sandbox.New(cfg.Sandbox)
	if err != nil {
		return fmt.Errorf("initialize sandbox manager: %w", err)
	}
	defer func() {
		_ = sandboxMgr.Close()
	}()

	srv := server.New(cfg.Server, database)

	serverErr := make(chan error, 1)
	go func() {
		if err := srv.Start(); err != nil {
			serverErr <- err
		}
	}()

	shutdownSignal := make(chan os.Signal, 1)
	signal.Notify(shutdownSignal, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return fmt.Errorf("server failure: %w", err)
	case sig := <-shutdownSignal:
		slog.Info("received shutdown signal", "signal", sig.String())
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancelShutdown()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("server graceful shutdown: %w", err)
	}

	return nil
}
