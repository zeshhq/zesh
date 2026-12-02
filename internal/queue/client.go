package queue

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
	"github.com/zeshhq/zesh/internal/config"
)

// Enqueuer inserts background jobs either standalone or within an active SQL transaction.
type Enqueuer interface {
	InsertTask(ctx context.Context, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error)
	InsertTaskTx(ctx context.Context, tx pgx.Tx, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error)
}

// Option configures optional runtime behavior on Client.
type Option func(*clientOptions)

type clientOptions struct {
	testOnly    bool
	skipMigrate bool
}

// WithTestOnly disables production startup jitter and maintenance delays in River tests.
func WithTestOnly(enabled bool) Option {
	return func(o *clientOptions) {
		o.testOnly = enabled
	}
}

// WithSkipMigrate skips running River's schema migrations during New.
func WithSkipMigrate(skip bool) Option {
	return func(o *clientOptions) {
		o.skipMigrate = skip
	}
}

// Client wraps a River client sharing the application's PostgreSQL connection pool.
type Client struct {
	river *river.Client[pgx.Tx]
}

var _ Enqueuer = (*Client)(nil)

// Migrate idempotently applies River's embedded PostgreSQL schema migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		panic("queue: pgx pool cannot be nil")
	}

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("create river migrator: %w", err)
	}

	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("run river migrations: %w", err)
	}

	return nil
}

// New initializes a River Client backed by the shared pgxpool and registers pipeline workers.
func New(ctx context.Context, cfg config.QueueConfig, pool *pgxpool.Pool, runner PipelineRunner, opts ...Option) (*Client, error) {
	if pool == nil {
		panic("queue: pgx pool cannot be nil")
	}
	if runner == nil {
		panic("queue: pipeline runner cannot be nil")
	}
	if cfg.MaxWorkers <= 0 {
		return nil, fmt.Errorf("queue: max_workers must be greater than 0, got %d", cfg.MaxWorkers)
	}

	options := clientOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	if !options.skipMigrate {
		if err := Migrate(ctx, pool); err != nil {
			return nil, err
		}
	}

	workers := river.NewWorkers()
	river.AddWorker(workers, NewExecuteTaskWorker(runner, cfg.JobTimeout))

	riverCfg := &river.Config{
		Logger: slog.Default(),
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: cfg.MaxWorkers},
		},
		Workers:         workers,
		JobTimeout:      cfg.JobTimeout,
		SoftStopTimeout: cfg.SoftStopTimeout,
		TestOnly:        options.testOnly,
	}

	rc, err := river.NewClient(riverpgxv5.New(pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}

	return &Client{river: rc}, nil
}

// Start begins fetching and executing queued jobs from PostgreSQL.
func (c *Client) Start(ctx context.Context) error {
	if err := c.river.Start(ctx); err != nil {
		return fmt.Errorf("start river client: %w", err)
	}
	return nil
}

// Stop initiates a graceful stop, waiting up to SoftStopTimeout before cancelling active jobs.
func (c *Client) Stop(ctx context.Context) error {
	if err := c.river.Stop(ctx); err != nil {
		return fmt.Errorf("stop river client: %w", err)
	}
	return nil
}

// StopAndCancel immediately cancels in-progress jobs and waits for them to finish cleanup.
func (c *Client) StopAndCancel(ctx context.Context) error {
	if err := c.river.StopAndCancel(ctx); err != nil {
		return fmt.Errorf("stop and cancel river client: %w", err)
	}
	return nil
}

// Stopped returns a channel closed once the River client has completely stopped.
func (c *Client) Stopped() <-chan struct{} {
	return c.river.Stopped()
}

// InsertTask enqueues a task execution job immediately using the pool connection.
func (c *Client) InsertTask(ctx context.Context, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}
	res, err := c.river.Insert(ctx, args, nil)
	if err != nil {
		return nil, fmt.Errorf("insert execute task job: %w", err)
	}
	return res, nil
}

// InsertTaskTx enqueues a task execution job atomically within an existing pgx transaction.
func (c *Client) InsertTaskTx(ctx context.Context, tx pgx.Tx, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
	if tx == nil {
		return nil, fmt.Errorf("queue: transaction cannot be nil")
	}
	if err := args.Validate(); err != nil {
		return nil, err
	}
	res, err := c.river.InsertTx(ctx, tx, args, nil)
	if err != nil {
		return nil, fmt.Errorf("insert execute task job in tx: %w", err)
	}
	return res, nil
}

// River exposes the underlying River client for event subscriptions and inspections.
func (c *Client) River() *river.Client[pgx.Tx] {
	return c.river
}
