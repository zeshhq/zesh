package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/handler"
	"github.com/zeshhq/zesh/internal/integration/credential"
	ghvcs "github.com/zeshhq/zesh/internal/integration/vcs/github"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/security"
	"github.com/zeshhq/zesh/internal/server"
	"github.com/zeshhq/zesh/internal/sse"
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

	artifactStore, err := artifact.NewLocalStore(cfg.Storage)
	if err != nil {
		return fmt.Errorf("initialize artifact store: %w", err)
	}

	credStore := credential.NewStore(database.Queries(), cipher)
	vcsProvider := ghvcs.NewClient(credStore)
	agentFactory := workflow.NewCredentialAgentFactory(cfg.Agent, credStore)

	sseBroker := sse.NewBroker()
	defer sseBroker.Close()
	cancelReg := workflow.NewCancelRegistry()

	pipeline := workflow.NewPipeline(
		database.Queries(),
		sandboxMgr,
		vcsProvider,
		agentFactory,
		artifactStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
		workflow.WithPipelineEventListener(func(ev workflow.Event) {
			sseBroker.Publish(sse.Event{
				ExecutionID: ev.ExecutionID,
				Type:        ev.Type,
				StepID:      ev.StepID,
				Status:      ev.Status,
				Timestamp:   ev.Timestamp,
				Data:        ev.Data,
			})
		}),
		workflow.WithCancelRegistry(cancelReg),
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

	srv := buildServer(cfg, database, queueClient, credStore, vcsProvider, sseBroker, cancelReg, artifactStore)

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

func buildServer(
	cfg *config.Config,
	database *db.DB,
	enqueuer queue.Enqueuer,
	credStore credential.Resolver,
	vcsDiscovery *ghvcs.Client,
	broker *sse.Broker,
	cancels *workflow.CancelRegistry,
	artifactStore artifact.Store,
) *server.Server {
	sessions := auth.NewSessionManager(cfg.Security, cfg.Auth)
	ghOAuth := auth.NewOAuthGitHubClient(cfg.Auth)
	authMW := auth.NewMiddleware(sessions, database.Queries())
	authH := auth.NewHandler(cfg.Auth, cfg.App.Env, sessions, database.Queries(), ghOAuth)

	taskH := handler.NewTaskHandler(database.Queries(), database, enqueuer)
	execH := handler.NewExecutionHandler(database.Queries(), database, enqueuer, broker, cancels, artifactStore)
	credH := handler.NewCredentialHandler(credStore)
	orgH := handler.NewOrganizationHandler(database.Queries(), cfg)
	webhookH := handler.NewWebhookHandler(cfg.Webhook, database.Queries(), database, enqueuer)
	vcsH := handler.NewVCSHandler(vcsDiscovery, credStore, cfg.Auth.CookieSecure)

	return server.New(cfg.Server, database, authMW, authH, taskH, execH, credH, orgH, webhookH, vcsH)
}
