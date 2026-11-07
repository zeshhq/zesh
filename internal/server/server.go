package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/zeshhq/zesh/internal/config"
)

// Server wraps the standard library http.Server with domain lifecycle controls.
type Server struct {
	cfg        config.ServerConfig
	httpServer *http.Server
}

// New creates a new Server instance configured with the provided ServerConfig.
func New(cfg config.ServerConfig) *Server {
	s := &Server{
		cfg: cfg,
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

