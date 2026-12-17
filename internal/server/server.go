package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/handler"
)

// Pinger abstracts database connectivity checks for the server readiness probe.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Server wraps the standard library http.Server with domain lifecycle controls.
type Server struct {
	cfg        config.ServerConfig
	db         Pinger
	authMW     *auth.Middleware
	authH      *auth.Handler
	taskH      *handler.TaskHandler
	execH      *handler.ExecutionHandler
	credH      *handler.CredentialHandler
	orgH       *handler.OrganizationHandler
	webhookH   *handler.WebhookHandler
	vcsH       *handler.VCSHandler
	httpServer *http.Server
}

// New creates a Server with all mandatory subsystem dependencies enforced at construction time.
func New(
	cfg config.ServerConfig,
	db Pinger,
	authMW *auth.Middleware,
	authH *auth.Handler,
	taskH *handler.TaskHandler,
	execH *handler.ExecutionHandler,
	credH *handler.CredentialHandler,
	orgH *handler.OrganizationHandler,
	webhookH *handler.WebhookHandler,
	vcsH *handler.VCSHandler,
) *Server {
	if db == nil {
		panic("server: database pinger cannot be nil")
	}
	if authMW == nil {
		panic("server: auth middleware cannot be nil")
	}
	if authH == nil {
		panic("server: auth handler cannot be nil")
	}
	if taskH == nil {
		panic("server: task handler cannot be nil")
	}
	if execH == nil {
		panic("server: execution handler cannot be nil")
	}
	if credH == nil {
		panic("server: credential handler cannot be nil")
	}
	if orgH == nil {
		panic("server: organization handler cannot be nil")
	}
	if webhookH == nil {
		panic("server: webhook handler cannot be nil")
	}
	if vcsH == nil {
		panic("server: vcs handler cannot be nil")
	}

	s := &Server{
		cfg:      cfg,
		db:       db,
		authMW:   authMW,
		authH:    authH,
		taskH:    taskH,
		execH:    execH,
		credH:    credH,
		orgH:     orgH,
		webhookH: webhookH,
		vcsH:     vcsH,
	}

	s.httpServer = &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	return s
}

// Start runs the HTTP listener. It blocks until Shutdown is called or an error occurs.
func (s *Server) Start() error {
	slog.Info("server listening", "addr", s.httpServer.Addr)
	if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server failure: %w", err)
	}
	return nil
}

// Shutdown initiates a graceful shutdown without interrupting active connections.
func (s *Server) Shutdown(ctx context.Context) error {
	slog.Info("shutting down HTTP server gracefully...")
	if err := s.httpServer.Shutdown(ctx); err != nil {
		return fmt.Errorf("http server shutdown failed: %w", err)
	}
	slog.Info("server stopped cleanly")
	return nil
}

// Handler returns the underlying http.Handler (useful for unit/integration testing with httptest).
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}
