package db

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
)

func TestNew_ValidationErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("empty database url", func(t *testing.T) {
		cfg := config.DatabaseConfig{URL: ""}
		db, err := New(ctx, cfg)
		if err == nil {
			t.Fatal("expected error for empty database URL, got nil")
		}
		if db != nil {
			t.Fatal("expected nil db on failure")
		}
	})

	t.Run("invalid database url", func(t *testing.T) {
		cfg := config.DatabaseConfig{URL: "invalid://[bad-url"}
		db, err := New(ctx, cfg)
		if err == nil {
			t.Fatal("expected error for invalid database URL, got nil")
		}
		if db != nil {
			t.Fatal("expected nil db on failure")
		}
	})

	t.Run("unreachable database ping failure", func(t *testing.T) {
		cfg := config.DatabaseConfig{
			URL: "postgres://zesh:zesh_dev@localhost:54329/zesh?sslmode=disable&connect_timeout=1",
		}
		db, err := New(ctx, cfg)
		if err == nil {
			db.Close()
			t.Fatal("expected error for unreachable database port, got nil")
		}
		if db != nil {
			t.Fatal("expected nil db on connection failure")
		}
	})
}

func TestQuerierInterfaceImplementation(t *testing.T) {
	var _ gen.Querier = (*gen.Queries)(nil)
}

func TestLiveDatabaseIntegration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://zesh:zesh_dev@localhost:5432/zesh?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := config.DatabaseConfig{
		URL:             dbURL,
		MaxConns:        5,
		MinConns:        1,
		MaxConnIdleTime: 1 * time.Minute,
	}

	database, err := New(ctx, cfg)
	if err != nil {
		t.Skipf("skipping live database test (postgres unavailable at %s): %v", dbURL, err)
		return
	}
	defer database.Close()

	if err := database.Ping(ctx); err != nil {
		t.Fatalf("database ping failed: %v", err)
	}

	q := database.Queries()

	testUser, err := q.CreateUser(ctx, gen.CreateUserParams{
		GithubID:    "gh-" + uuid.NewString(),
		GithubLogin: "octocat-test",
		Email:       pgtype.Text{String: "test@example.com", Valid: true},
		Role:        "owner",
	})
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	fetchedUser, err := q.GetUserByID(ctx, testUser.ID)
	if err != nil {
		t.Fatalf("failed to get user: %v", err)
	}
	if fetchedUser.GithubLogin != "octocat-test" {
		t.Fatalf("expected github_login octocat-test, got %s", fetchedUser.GithubLogin)
	}

	cred, err := q.CreateCredential(ctx, gen.CreateCredentialParams{
		UserID:          &testUser.ID,
		Name:            "personal-token",
		Provider:        "github_pat",
		KeyID:           pgtype.Text{String: "pat-1", Valid: true},
		EncryptedSecret: []byte("encrypted-secret-bytes"),
		Metadata:        []byte(`{"scopes":["repo"]}`),
	})
	if err != nil {
		t.Fatalf("failed to create credential: %v", err)
	}

	userCreds, err := q.ListCredentialsByUser(ctx, &testUser.ID)
	if err != nil {
		t.Fatalf("failed to list credentials: %v", err)
	}
	if len(userCreds) == 0 || userCreds[0].ID != cred.ID {
		t.Fatalf("expected credential %v in user credentials", cred.ID)
	}

	task, err := q.CreateTask(ctx, gen.CreateTaskParams{
		UserID:         testUser.ID,
		Title:          "Fix security vuln",
		Prompt:         "Resolve CVE-2024-xyz in auth middleware",
		RepoFullName:   "zeshhq/test-repo",
		Status:         "pending",
		GithubIssueUrl: pgtype.Text{String: "https://github.com/zeshhq/test-repo/issues/1", Valid: true},
	})
	if err != nil {
		t.Fatalf("failed to create task: %v", err)
	}

	exec, err := q.CreateExecution(ctx, gen.CreateExecutionParams{
		TaskID:     task.ID,
		WorkflowID: "code-to-pr",
		Status:     "pending",
	})
	if err != nil {
		t.Fatalf("failed to create execution: %v", err)
	}

	step, err := q.CreateExecutionStep(ctx, gen.CreateExecutionStepParams{
		ExecutionID: exec.ID,
		StepOrder:   1,
		StepID:      "checkout",
		Status:      "pending",
	})
	if err != nil {
		t.Fatalf("failed to create step: %v", err)
	}

	artifact, err := q.CreateArtifact(ctx, gen.CreateArtifactParams{
		ExecutionID: exec.ID,
		StepID:      &step.ID,
		Type:        "diff",
		Name:        "changes.patch",
		Path:        "data/artifacts/changes.patch",
		SizeBytes:   1024,
		MimeType:    pgtype.Text{String: "text/x-diff", Valid: true},
	})
	if err != nil {
		t.Fatalf("failed to create artifact: %v", err)
	}

	artifacts, err := q.ListArtifactsByExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("failed to list artifacts: %v", err)
	}
	if len(artifacts) != 1 || artifacts[0].ID != artifact.ID {
		t.Fatalf("unexpected artifacts: %v", artifacts)
	}

	// Test Transaction rollback
	rollbackErr := errors.New("simulated error to trigger rollback")
	err = database.WithTx(ctx, func(txQ gen.Querier) error {
		_, err := txQ.CreateTask(ctx, gen.CreateTaskParams{
			UserID:       testUser.ID,
			Title:        "Rollback Task",
			Prompt:       "This should never be committed",
			RepoFullName: "zeshhq/test-repo",
			Status:       "pending",
		})
		if err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("expected rollback error, got: %v", err)
	}

	// Test Transaction commit
	var committedTaskID uuid.UUID
	err = database.WithTx(ctx, func(txQ gen.Querier) error {
		txTask, err := txQ.CreateTask(ctx, gen.CreateTaskParams{
			UserID:       testUser.ID,
			Title:        "Committed Task",
			Prompt:       "This should be committed",
			RepoFullName: "zeshhq/test-repo",
			Status:       "pending",
		})
		if err != nil {
			return err
		}
		committedTaskID = txTask.ID
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error during transaction commit: %v", err)
	}

	verifyTask, err := q.GetTaskByID(ctx, committedTaskID)
	if err != nil {
		t.Fatalf("expected committed task to exist: %v", err)
	}
	if verifyTask.Title != "Committed Task" {
		t.Fatalf("unexpected task title: %s", verifyTask.Title)
	}
}

