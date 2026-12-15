package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

type Environment string

const (
	EnvDevelopment Environment = "development"
	EnvProduction  Environment = "production"
	EnvTest        Environment = "test"
)

type Config struct {
	App      AppConfig      `yaml:"app"`
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Security SecurityConfig `yaml:"security"`
	Sandbox  SandboxConfig  `yaml:"sandbox"`
	Storage  StorageConfig  `yaml:"storage"`
	Agent    AgentConfig    `yaml:"agent"`
	Queue    QueueConfig    `yaml:"queue"`
	Workflow WorkflowConfig `yaml:"workflow"`
	Auth     AuthConfig     `yaml:"auth"`
	Webhook  WebhookConfig  `yaml:"webhook"`
}

type AppConfig struct {
	Env      Environment `yaml:"env"`
	LogLevel string      `yaml:"log_level"`
}

type ServerConfig struct {
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	IdleTimeout     time.Duration `yaml:"idle_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
	AllowedOrigins  []string      `yaml:"allowed_origins"`
}

type DatabaseConfig struct {
	URL             string        `yaml:"url"`
	MaxConns        int32         `yaml:"max_conns"`
	MinConns        int32         `yaml:"min_conns"`
	MaxConnIdleTime time.Duration `yaml:"max_conn_idle_time"`
}

type SecurityConfig struct {
	EncryptionKey []byte `yaml:"-"`
	SessionSecret []byte `yaml:"-"`
}

type SandboxConfig struct {
	DockerHost  string        `yaml:"docker_host"`
	RunnerImage string        `yaml:"runner_image"`
	Timeout     time.Duration `yaml:"timeout"`
}

type StorageConfig struct {
	ArtifactsDir string `yaml:"artifacts_dir"`
}

type AgentConfig struct {
	Provider       string        `yaml:"provider"`
	Model          string        `yaml:"model"`
	APIKey         string        `yaml:"-"`
	MaxIterations  int           `yaml:"max_iterations"`
	Timeout        time.Duration `yaml:"timeout"`
	ThinkingLevel  string        `yaml:"thinking_level"`
	ThinkingBudget *int          `yaml:"thinking_budget"`
}

type QueueConfig struct {
	MaxWorkers      int           `yaml:"max_workers"`
	JobTimeout      time.Duration `yaml:"job_timeout"`
	SoftStopTimeout time.Duration `yaml:"soft_stop_timeout"`
}

type WorkflowConfig struct {
	VerifyCommand     string        `yaml:"verify_command"`
	PlaywrightEnabled bool          `yaml:"playwright_enabled"`
	PlaywrightCommand string        `yaml:"playwright_command"`
	DraftPR           bool          `yaml:"draft_pr"`
	CleanupTimeout    time.Duration `yaml:"cleanup_timeout"`
}

type WebhookConfig struct {
	GitHubSecret    string `yaml:"-"`
	TriggerLabel    string `yaml:"trigger_label"`
	TriggerMention  string `yaml:"trigger_mention"`
	TriggerAssignee string `yaml:"trigger_assignee"`
}

type AuthConfig struct {
	GitHubClientID     string        `yaml:"github_client_id"`
	GitHubClientSecret string        `yaml:"-"`
	GitHubCallbackURL  string        `yaml:"github_callback_url"`
	SessionTTL         time.Duration `yaml:"session_ttl"`
	CookieSecure       bool          `yaml:"cookie_secure"`
	DevAuthEnabled     bool          `yaml:"dev_auth_enabled"`
}

func DefaultConfig() *Config {
	return &Config{
		App: AppConfig{
			Env:      EnvDevelopment,
			LogLevel: "info",
		},
		Server: ServerConfig{
			Port:            8080,
			ReadTimeout:     15 * time.Second,
			WriteTimeout:    30 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 10 * time.Second,
			AllowedOrigins:  []string{"http://localhost:5173", "http://localhost:8080"},
		},
		Database: DatabaseConfig{
			URL:             "postgres://zesh:zesh_dev@localhost:5432/zesh?sslmode=disable",
			MaxConns:        25,
			MinConns:        5,
			MaxConnIdleTime: 5 * time.Minute,
		},
		Security: SecurityConfig{
			EncryptionKey: []byte("dev-encryption-key-must-be-32-b!"),
			SessionSecret: []byte("development-session-secret-change-in-prod-32b!"),
		},
		Sandbox: SandboxConfig{
			DockerHost:  "",
			RunnerImage: "zesh/runner-base:latest",
			Timeout:     30 * time.Minute,
		},
		Storage: StorageConfig{
			ArtifactsDir: "./data/artifacts",
		},
		Agent: AgentConfig{
			Provider:      "gemini",
			Model:         "gemini-3.8-flash",
			MaxIterations: 25,
			Timeout:       15 * time.Minute,
			ThinkingLevel: "low",
		},
		Queue: QueueConfig{
			MaxWorkers:      5,
			JobTimeout:      45 * time.Minute,
			SoftStopTimeout: 15 * time.Second,
		},
		Workflow: WorkflowConfig{
			VerifyCommand:     "",
			PlaywrightEnabled: true,
			PlaywrightCommand: "npx playwright test --reporter=json",
			DraftPR:           true,
			CleanupTimeout:    30 * time.Second,
		},
		Auth: AuthConfig{
			GitHubCallbackURL: "http://localhost:8080/api/v1/auth/github/callback",
			SessionTTL:        7 * 24 * time.Hour,
			CookieSecure:      false,
			DevAuthEnabled:    true,
		},
		Webhook: WebhookConfig{
			TriggerLabel:    "zesh",
			TriggerMention:  "@zesh",
			TriggerAssignee: "zesh",
		},
	}
}

func Load(configPath ...string) (*Config, error) {
	cfg := DefaultConfig()

	targetFile := "zesh.yaml"
	if len(configPath) > 0 && configPath[0] != "" {
		targetFile = configPath[0]
	}

	if _, err := os.Stat(targetFile); err == nil {
		data, err := os.ReadFile(targetFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read config file %q: %w", targetFile, err)
		}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("failed to parse YAML config file %q: %w", targetFile, err)
		}
	}

	if err := applyEnvOverrides(cfg); err != nil {
		return nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func applyEnvOverrides(cfg *Config) error {
	if val := getEnv("ZESH_ENV", ""); val != "" {
		cfg.App.Env = Environment(val)
	}
	if val := getEnv("LOG_LEVEL", ""); val != "" {
		cfg.App.LogLevel = val
	}

	if val, ok := getEnvInt("PORT"); ok {
		cfg.Server.Port = val
	}
	if val := getEnv("ZESH_SERVER_ALLOWED_ORIGINS", ""); val != "" {
		parts := strings.Split(val, ",")
		origins := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
		cfg.Server.AllowedOrigins = origins
	}

	if val := getEnv("DATABASE_URL", ""); val != "" {
		cfg.Database.URL = val
	}
	if val, ok := getEnvInt("DB_MAX_CONNS"); ok {
		cfg.Database.MaxConns = int32(val)
	}
	if val, ok := getEnvInt("DB_MIN_CONNS"); ok {
		cfg.Database.MinConns = int32(val)
	}

	if encHex := getEnv("ENCRYPTION_KEY", ""); encHex != "" {
		decoded, err := hex.DecodeString(encHex)
		if err != nil {
			return fmt.Errorf("ENCRYPTION_KEY must be a valid 64-char hex string: %w", err)
		}
		cfg.Security.EncryptionKey = decoded
	} else if cfg.App.Env == EnvProduction {
		cfg.Security.EncryptionKey = nil
	}

	if secret := getEnv("SESSION_SECRET", ""); secret != "" {
		cfg.Security.SessionSecret = []byte(secret)
	} else if cfg.App.Env == EnvProduction {
		cfg.Security.SessionSecret = nil
	}

	if val := getEnv("DOCKER_HOST", ""); val != "" {
		cfg.Sandbox.DockerHost = val
	}
	if val := getEnv("SANDBOX_IMAGE", ""); val != "" {
		cfg.Sandbox.RunnerImage = val
	}
	if val, ok := getEnvInt("SANDBOX_TIMEOUT_SECONDS"); ok {
		cfg.Sandbox.Timeout = time.Duration(val) * time.Second
	}

	if val := getEnv("ARTIFACTS_DIR", ""); val != "" {
		cfg.Storage.ArtifactsDir = val
	}

	if val := getEnv("ZESH_AGENT_PROVIDER", ""); val != "" {
		cfg.Agent.Provider = val
	}
	if val := getEnv("ZESH_AGENT_MODEL", ""); val != "" {
		cfg.Agent.Model = val
	}
	if val := getEnv("ZESH_AGENT_API_KEY", ""); val != "" {
		cfg.Agent.APIKey = val
	}
	if val, ok := getEnvInt("ZESH_AGENT_MAX_ITERATIONS"); ok {
		cfg.Agent.MaxIterations = val
	}
	if val, ok := getEnvInt("ZESH_AGENT_TIMEOUT_SECONDS"); ok {
		cfg.Agent.Timeout = time.Duration(val) * time.Second
	}
	if val, ok := os.LookupEnv("ZESH_AGENT_THINKING_LEVEL"); ok {
		cfg.Agent.ThinkingLevel = strings.TrimSpace(val)
	}
	if val, ok := getEnvInt("ZESH_AGENT_THINKING_BUDGET"); ok {
		cfg.Agent.ThinkingBudget = &val
	}

	if val, ok := getEnvInt("ZESH_QUEUE_MAX_WORKERS"); ok {
		cfg.Queue.MaxWorkers = val
	}
	if val, ok := getEnvInt("ZESH_QUEUE_JOB_TIMEOUT_SECONDS"); ok {
		cfg.Queue.JobTimeout = time.Duration(val) * time.Second
	}
	if val, ok := getEnvInt("ZESH_QUEUE_SOFT_STOP_TIMEOUT_SECONDS"); ok {
		cfg.Queue.SoftStopTimeout = time.Duration(val) * time.Second
	}

	if val := getEnv("ZESH_WORKFLOW_VERIFY_COMMAND", ""); val != "" {
		cfg.Workflow.VerifyCommand = val
	}
	if val, ok := getEnvBool("ZESH_WORKFLOW_PLAYWRIGHT_ENABLED"); ok {
		cfg.Workflow.PlaywrightEnabled = val
	}
	if val := getEnv("ZESH_WORKFLOW_PLAYWRIGHT_COMMAND", ""); val != "" {
		cfg.Workflow.PlaywrightCommand = val
	}
	if val, ok := getEnvBool("ZESH_WORKFLOW_DRAFT_PR"); ok {
		cfg.Workflow.DraftPR = val
	}
	if val, ok := getEnvInt("ZESH_WORKFLOW_CLEANUP_TIMEOUT_SECONDS"); ok {
		cfg.Workflow.CleanupTimeout = time.Duration(val) * time.Second
	}

	if val := getEnv("GITHUB_WEBHOOK_SECRET", ""); val != "" {
		cfg.Webhook.GitHubSecret = val
	}
	if val := getEnv("ZESH_WEBHOOK_TRIGGER_LABEL", ""); val != "" {
		cfg.Webhook.TriggerLabel = val
	}
	if val := getEnv("ZESH_WEBHOOK_TRIGGER_MENTION", ""); val != "" {
		cfg.Webhook.TriggerMention = val
	}
	if val := getEnv("ZESH_WEBHOOK_TRIGGER_ASSIGNEE", ""); val != "" {
		cfg.Webhook.TriggerAssignee = val
	}

	if val := getEnv("GITHUB_CLIENT_ID", ""); val != "" {
		cfg.Auth.GitHubClientID = val
	}
	if val := getEnv("GITHUB_CLIENT_SECRET", ""); val != "" {
		cfg.Auth.GitHubClientSecret = val
	}
	if val := getEnv("GITHUB_CALLBACK_URL", ""); val != "" {
		cfg.Auth.GitHubCallbackURL = val
	}
	if val, ok := getEnvInt("ZESH_AUTH_SESSION_TTL_SECONDS"); ok {
		cfg.Auth.SessionTTL = time.Duration(val) * time.Second
	}
	if val, ok := getEnvBool("ZESH_AUTH_COOKIE_SECURE"); ok {
		cfg.Auth.CookieSecure = val
	}
	if val, ok := getEnvBool("ZESH_AUTH_DEV_ENABLED"); ok {
		cfg.Auth.DevAuthEnabled = val
	} else if cfg.App.Env == EnvProduction {
		cfg.Auth.DevAuthEnabled = false
	}

	return nil
}

func (c *Config) Validate() error {
	switch c.App.Env {
	case EnvDevelopment, EnvProduction, EnvTest:
	default:
		return fmt.Errorf("invalid app.env %q: must be development, production, or test", c.App.Env)
	}

	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535, got %d", c.Server.Port)
	}
	if c.Server.ShutdownTimeout <= 0 {
		return errors.New("server.shutdown_timeout must be greater than 0")
	}

	if c.Database.URL == "" {
		return errors.New("database.url is required")
	}
	if c.Database.MaxConns <= 0 {
		return errors.New("database.max_conns must be greater than 0")
	}
	if c.Database.MinConns < 0 || c.Database.MinConns > c.Database.MaxConns {
		return errors.New("database.min_conns must be >= 0 and <= max_conns")
	}

	if len(c.Security.EncryptionKey) != 32 {
		return fmt.Errorf("security.encryption_key must be exactly 32 bytes for AES-256-GCM, got %d", len(c.Security.EncryptionKey))
	}
	if len(c.Security.SessionSecret) < 32 {
		return fmt.Errorf("security.session_secret must be at least 32 bytes, got %d", len(c.Security.SessionSecret))
	}

	if c.Sandbox.RunnerImage == "" {
		return errors.New("sandbox.runner_image cannot be empty")
	}
	if c.Sandbox.Timeout <= 0 {
		return errors.New("sandbox.timeout must be greater than 0")
	}

	if c.Storage.ArtifactsDir == "" {
		return errors.New("storage.artifacts_dir cannot be empty")
	}

	if c.Agent.Provider == "" {
		return errors.New("agent.provider cannot be empty")
	}
	if c.Agent.Model == "" {
		return errors.New("agent.model cannot be empty")
	}
	if c.Agent.MaxIterations <= 0 {
		return errors.New("agent.max_iterations must be greater than 0")
	}
	if c.Agent.Timeout <= 0 {
		return errors.New("agent.timeout must be greater than 0")
	}
	if c.Agent.ThinkingLevel != "" {
		switch strings.ToLower(strings.TrimSpace(c.Agent.ThinkingLevel)) {
		case "minimal", "low", "medium", "high", "xhigh":
		default:
			return fmt.Errorf("agent.thinking_level %q must be one of minimal, low, medium, high, xhigh", c.Agent.ThinkingLevel)
		}
	}
	if c.Agent.ThinkingBudget != nil && *c.Agent.ThinkingBudget < -1 {
		return fmt.Errorf("agent.thinking_budget must be >= -1, got %d", *c.Agent.ThinkingBudget)
	}

	if c.Queue.MaxWorkers <= 0 {
		return errors.New("queue.max_workers must be greater than 0")
	}
	if c.Queue.JobTimeout <= 0 {
		return errors.New("queue.job_timeout must be greater than 0")
	}
	if c.Queue.SoftStopTimeout <= 0 {
		return errors.New("queue.soft_stop_timeout must be greater than 0")
	}

	if c.Workflow.CleanupTimeout <= 0 {
		return errors.New("workflow.cleanup_timeout must be greater than 0")
	}

	if c.Auth.SessionTTL <= 0 {
		return errors.New("auth.session_ttl must be greater than 0")
	}
	if c.App.Env == EnvProduction && c.Auth.DevAuthEnabled {
		return errors.New("auth.dev_auth_enabled cannot be true in production")
	}
	if (c.Auth.GitHubClientID != "") != (c.Auth.GitHubClientSecret != "") {
		return errors.New("auth.github_client_id and auth.github_client_secret must both be set when configuring GitHub OAuth")
	}

	return nil
}

func (c *AppConfig) SlogLevel() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string) (int, bool) {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if parsed, err := strconv.Atoi(val); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func getEnvBool(key string) (bool, bool) {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if parsed, err := strconv.ParseBool(val); err == nil {
			return parsed, true
		}
	}
	return false, false
}
