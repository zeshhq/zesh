package config

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfig_IsValid(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig() should be valid out of the box, got: %v", err)
	}

	if cfg.Server.Port != 8080 {
		t.Errorf("expected default port 8080, got %d", cfg.Server.Port)
	}
	if cfg.App.Env != EnvDevelopment {
		t.Errorf("expected default env development, got %s", cfg.App.Env)
	}
	if cfg.Database.MaxConns != 25 {
		t.Errorf("expected default max_conns 25, got %d", cfg.Database.MaxConns)
	}
	if len(cfg.Security.EncryptionKey) != 32 {
		t.Errorf("expected 32-byte encryption key, got %d", len(cfg.Security.EncryptionKey))
	}
	if cfg.Agent.ThinkingLevel != "low" {
		t.Errorf("expected default thinking_level low, got %q", cfg.Agent.ThinkingLevel)
	}
	if cfg.Agent.ThinkingBudget != nil {
		t.Errorf("expected default thinking_budget nil, got %v", *cfg.Agent.ThinkingBudget)
	}
}

func TestLoad_AgentThinkingEnvOverrides(t *testing.T) {
	t.Setenv("ZESH_AGENT_THINKING_LEVEL", "")
	t.Setenv("ZESH_AGENT_THINKING_BUDGET", "0")

	cfg, err := Load("non-existent.yaml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Agent.ThinkingLevel != "" {
		t.Errorf("expected empty thinking_level when env explicitly cleared, got %q", cfg.Agent.ThinkingLevel)
	}
	if cfg.Agent.ThinkingBudget == nil || *cfg.Agent.ThinkingBudget != 0 {
		t.Errorf("expected thinking_budget 0, got %v", cfg.Agent.ThinkingBudget)
	}
}

func TestLoad_WithYAMLFile(t *testing.T) {
	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "test-config.yaml")

	yamlContent := `
app:
  env: test
  log_level: debug
server:
  port: 9090
  read_timeout: 20s
database:
  url: postgres://custom:5432/custom_db
  max_conns: 50
storage:
  artifacts_dir: /tmp/custom_artifacts
`
	if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("failed to write test YAML: %v", err)
	}

	cfg, err := Load(yamlPath)
	if err != nil {
		t.Fatalf("Load(yamlPath) returned error: %v", err)
	}

	if cfg.App.Env != EnvTest {
		t.Errorf("expected env test from YAML, got %s", cfg.App.Env)
	}
	if cfg.Server.Port != 9090 {
		t.Errorf("expected port 9090 from YAML, got %d", cfg.Server.Port)
	}
	if cfg.Server.ReadTimeout != 20*time.Second {
		t.Errorf("expected read_timeout 20s, got %v", cfg.Server.ReadTimeout)
	}
	if cfg.Database.MaxConns != 50 {
		t.Errorf("expected max_conns 50 from YAML, got %d", cfg.Database.MaxConns)
	}
	if cfg.Storage.ArtifactsDir != "/tmp/custom_artifacts" {
		t.Errorf("expected artifacts_dir from YAML, got %s", cfg.Storage.ArtifactsDir)
	}
}

func TestLoad_EnvOverridesYAML(t *testing.T) {
	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "test-config.yaml")

	yamlContent := `
server:
  port: 9090
`
	if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("failed to write test YAML: %v", err)
	}

	t.Setenv("PORT", "3000")
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := Load(yamlPath)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Server.Port != 3000 {
		t.Errorf("expected PORT env override (3000) over YAML (9090), got %d", cfg.Server.Port)
	}
	if cfg.App.LogLevel != "debug" {
		t.Errorf("expected LOG_LEVEL override 'debug', got %s", cfg.App.LogLevel)
	}
}

func TestLoad_ProductionRequiresExplicitKeys(t *testing.T) {
	t.Setenv("ZESH_ENV", "production")
	t.Setenv("ENCRYPTION_KEY", "")
	t.Setenv("SESSION_SECRET", "")

	_, err := Load("non-existent.yaml")
	if err == nil {
		t.Fatal("expected production load without explicit keys to fail, but succeeded")
	}
}

func TestLoad_HexEncryptionKey(t *testing.T) {
	validKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	t.Setenv("ENCRYPTION_KEY", validKey)

	cfg, err := Load("non-existent.yaml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected, _ := hex.DecodeString(validKey)
	if string(cfg.Security.EncryptionKey) != string(expected) {
		t.Errorf("encryption key did not match decoded hex")
	}
}

func TestConfig_ValidationFailures(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*Config)
		wantErr bool
	}{
		{
			name: "invalid port",
			modify: func(c *Config) {
				c.Server.Port = 99999
			},
			wantErr: true,
		},
		{
			name: "min conns greater than max conns",
			modify: func(c *Config) {
				c.Database.MinConns = 100
				c.Database.MaxConns = 10
			},
			wantErr: true,
		},
		{
			name: "empty db url",
			modify: func(c *Config) {
				c.Database.URL = ""
			},
			wantErr: true,
		},
		{
			name: "short encryption key",
			modify: func(c *Config) {
				c.Security.EncryptionKey = []byte("short")
			},
			wantErr: true,
		},
		{
			name: "short session secret",
			modify: func(c *Config) {
				c.Security.SessionSecret = []byte("short")
			},
			wantErr: true,
		},
		{
			name: "empty sandbox image",
			modify: func(c *Config) {
				c.Sandbox.RunnerImage = ""
			},
			wantErr: true,
		},
		{
			name: "empty agent provider",
			modify: func(c *Config) {
				c.Agent.Provider = ""
			},
			wantErr: true,
		},
		{
			name: "empty agent model",
			modify: func(c *Config) {
				c.Agent.Model = ""
			},
			wantErr: true,
		},
		{
			name: "zero agent max iterations",
			modify: func(c *Config) {
				c.Agent.MaxIterations = 0
			},
			wantErr: true,
		},
		{
			name: "zero agent timeout",
			modify: func(c *Config) {
				c.Agent.Timeout = 0
			},
			wantErr: true,
		},
		{
			name: "invalid agent thinking level",
			modify: func(c *Config) {
				c.Agent.ThinkingLevel = "turbo"
			},
			wantErr: true,
		},
		{
			name: "invalid agent thinking budget",
			modify: func(c *Config) {
				b := -2
				c.Agent.ThinkingBudget = &b
			},
			wantErr: true,
		},
		{
			name: "zero queue max workers",
			modify: func(c *Config) {
				c.Queue.MaxWorkers = 0
			},
			wantErr: true,
		},
		{
			name: "zero queue job timeout",
			modify: func(c *Config) {
				c.Queue.JobTimeout = 0
			},
			wantErr: true,
		},
		{
			name: "zero queue soft stop timeout",
			modify: func(c *Config) {
				c.Queue.SoftStopTimeout = 0
			},
			wantErr: true,
		},
		{
			name: "zero workflow cleanup timeout",
			modify: func(c *Config) {
				c.Workflow.CleanupTimeout = 0
			},
			wantErr: true,
		},
		{
			name: "zero auth session ttl",
			modify: func(c *Config) {
				c.Auth.SessionTTL = 0
			},
			wantErr: true,
		},
		{
			name: "dev auth enabled in production",
			modify: func(c *Config) {
				c.App.Env = EnvProduction
				c.Auth.DevAuthEnabled = true
			},
			wantErr: true,
		},
		{
			name: "partial github oauth config",
			modify: func(c *Config) {
				c.Auth.GitHubClientID = "client-id"
				c.Auth.GitHubClientSecret = ""
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tt.modify(cfg)
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}
