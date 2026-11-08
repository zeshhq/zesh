package sandbox

import (
	"context"
	"io"
	"time"
)

// ExecOpts defines execution parameters for a command inside the sandbox.
type ExecOpts struct {
	WorkingDir string
	Env        []string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Timeout    time.Duration
}

// ExecResult contains the outcome of a command execution.
type ExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Duration time.Duration
}

// ArtifactFile represents an artifact extracted from the sandbox.
type ArtifactFile struct {
	Path string
	Data []byte
}

// Sandbox represents an isolated ephemeral execution environment.
type Sandbox interface {
	ID() string
	Start(ctx context.Context) error
	Exec(ctx context.Context, cmd []string, opts ExecOpts) (*ExecResult, error)
	WriteFile(ctx context.Context, path string, data []byte) error
	ReadFile(ctx context.Context, path string) ([]byte, error)
	CopyArtifacts(ctx context.Context, patterns []string) ([]ArtifactFile, error)
	Stop(ctx context.Context) error
}

// CreateOpts defines options for creating a new sandbox container.
type CreateOpts struct {
	Image       string
	WorkingDir  string
	Env         []string
	Labels      map[string]string
	MemoryLimit int64 // bytes, e.g. 2GB = 2 * 1024 * 1024 * 1024
	NanoCPUs    int64 // e.g. 2 CPUs = 2 * 1e9
	Timeout     time.Duration
}

// Manager creates and manages sandboxes.
type Manager interface {
	Create(ctx context.Context, opts CreateOpts) (Sandbox, error)
	Close() error
}

