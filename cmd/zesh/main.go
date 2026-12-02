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
	"github.com/zeshhq/zesh/internal/integration/credential"
	ghvcs "github.com/zeshhq/zesh/internal/integration/vcs/github"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/security"
	"github.com/zeshhq/zesh/internal/server"
	"github.com/zeshhq/zesh/internal/workflow"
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
		"queue_max_workers", cfg.Queue.MaxWorkers,
	)

	dbCtx, cancelDB := context.WithTimeout(context.Background(), 10*time.Second)
	database, err := db.New(dbCtx, cfg.Database)
	cancelDB()
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	defer database.Close()

	sandboxMgr, err := sandbox.New(cfg.Sandbox)
	if err != nil {
		return fmt.Errorf("initialize sandbox manager: %w", err)
	}
	defer func() { _ = sandboxMgr.Close() }()

	cipher, err := security.NewCipher(cfg.Security)
	if err != nil {
		return fmt.Errorf("initialize security cipher: %w", err)
	}

	credStore := credential.NewStore(database.Queries(), cipher)
	vcsProvider := ghvcs.NewClient(credStore)
	agentFactory := workflow.NewCredentialAgentFactory(cfg.Agent, credStore)
	pipeline := workflow.NewPipeline(
		database.Queries(),
		sandboxMgr,
		vcsProvider,
		agentFactory,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	queueCtx, cancelQueue := context.WithTimeout(context.Background(), 10*time.Second)
	queueClient, err := queue.New(queueCtx, cfg.Queue, database.Pool(), pipeline)
	cancelQueue()
	if err != nil {
		return fmt.Errorf("initialize job queue: %w", err)
	}

	if err := queueClient.Start(context.Background()); err != nil {
		return fmt.Errorf("start job queue: %w", err)
	}
	defer func() {
		stopCtx, cancelStop := context.WithTimeout(context.Background(), cfg.Queue.SoftStopTimeout+5*time.Second)
		defer cancelStop()
		if err := queueClient.Stop(stopCtx); err != nil {
			slog.Error("queue graceful shutdown failed", "error", err)
		}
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
