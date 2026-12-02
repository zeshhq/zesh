package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
)

// DB manages PostgreSQL connection pooling and provides access to compile-time
// generated queries and transactional operations.
type DB struct {
	pool    *pgxpool.Pool
	queries *gen.Queries
}

// New initializes the database connection pool using the provided configuration,
// verifies connectivity via ping, and executes pending embedded migrations.
func New(ctx context.Context, cfg config.DatabaseConfig) (*DB, error) {
	if cfg.URL == "" {
		return nil, fmt.Errorf("database URL cannot be empty")
	}

	poolConfig, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse database pool config: %w", err)
	}

	if cfg.MaxConns > 0 {
		poolConfig.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		poolConfig.MinConns = cfg.MinConns
	}
	if cfg.MaxConnIdleTime > 0 {
		poolConfig.MaxConnIdleTime = cfg.MaxConnIdleTime
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database ping: %w", err)
	}

	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("run database migrations: %w", err)
	}

	return &DB{
		pool:    pool,
		queries: gen.New(pool),
	}, nil
}

// Ping checks whether the underlying database pool is responsive.
func (db *DB) Ping(ctx context.Context) error {
	return db.pool.Ping(ctx)
}

// Close gracefully terminates all connections in the database pool.
func (db *DB) Close() {
	if db.pool != nil {
		db.pool.Close()
	}
}

// Queries returns the compiled sqlc querier instance.
func (db *DB) Queries() *gen.Queries {
	return db.queries
}

// Pool returns the underlying pgx connection pool.
func (db *DB) Pool() *pgxpool.Pool {
	return db.pool
}

// WithTx executes the provided callback within an isolated database transaction.
// If the callback returns an error, the transaction is rolled back. Otherwise,
// the transaction commits.
func (db *DB) WithTx(ctx context.Context, fn func(q gen.Querier) error) error {
	return db.WithPgxTx(ctx, func(_ pgx.Tx, q gen.Querier) error {
		return fn(q)
	})
}

// WithPgxTx executes the provided callback within a pgx transaction, exposing both
// the underlying pgx.Tx (for transactional River job insertion) and a transaction-scoped
// sqlc Querier.
func (db *DB) WithPgxTx(ctx context.Context, fn func(tx pgx.Tx, q gen.Querier) error) error {
	tx, err := db.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		_ = tx.Rollback(ctx)
	}()

	q := db.queries.WithTx(tx)
	if err := fn(tx, q); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
