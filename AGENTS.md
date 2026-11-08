# Zesh Engineering & Architecture Standards

This document establishes the architectural principles, package conventions, and code style rules for the **Zesh** repository. All contributors and AI agents working on this codebase must adhere strictly to these guidelines.

---

## 1. Core Architectural Principles

- **Thin Assembler (`cmd/zesh/main.go`):**
  - `main.go` is strictly an assembler. Its sole responsibilities are:
    1. Loading and validating configuration.
    2. Initializing logging and core dependencies.
    3. Constructing subsystem instances via constructors (`New`).
    4. Spawning background execution and coordinating graceful shutdown.
  - Never write HTTP handlers, business logic, SQL queries, or routing setup in `main.go`.
  - Keep `main.go` concise and focused (typically under 60 lines).

- **Domain-Driven Subsystems under `internal/`:**
  - Every subsystem must live in its own self-contained package under `internal/`:
    - `internal/config`: Strongly typed, domain-grouped configuration.
    - `internal/server`: HTTP server lifecycle, routing, middleware, and handlers.
    - `internal/db`: Database connection pooling (`pgxpool`), migrations, and `sqlc` models.
    - `internal/sandbox`: Docker Engine API container management (`moby/moby/client`).
    - `internal/agent`: Autonomous ReAct engine, LLM providers, and tool execution.
    - `internal/queue`: River background workers and job arguments.
    - `internal/integration`: External services (GitHub App, PAT cascade, Issue trackers).
    - `internal/sse`: In-memory Server-Sent Events broker.
    - `internal/artifact`: File and evidence persistence.
  - Subsystems must only accept their specific domain configuration (e.g., `server.New(cfg.Server)`), not the entire global configuration object.

- **Interface-Driven Decoupling:**
  - External dependencies (LLMs, Version Control, Docker Sandbox, Job Queue) must be abstracted behind Go interfaces.
  - Every interface must have a mock or test double implementation for deterministic unit testing without requiring external network access.

- **Explicit Constructor Dependencies (No Premature Optionality):**
  - If a subsystem requires a dependency to function (e.g., Server requiring DB for readiness and data operations), that dependency **must be an explicit, required parameter** in its constructor (e.g., `server.New(cfg.Server, database)`).
  - Never use functional options (`WithDB`, `With...`) or builder patterns for mandatory subsystem dependencies. Functional options are reserved solely for genuinely optional runtime knobs.
  - Eliminate defensive `if dep == nil` checks throughout runtime code. Enforce invariants at compile time via explicit constructor parameters and fail-fast assertions (`panic("server: database cannot be nil")`).

- **Topological Bootstrapping Order in `main.go`:**
  - In `main.go`, components must be initialized strictly in dependency order:
    `Config` → `Logger` → `Core Persistence (db.New)` → `Dependent Subsystems (server.New, sandbox.New, etc.)` → `Spawning & Graceful Shutdown`.

---

## 2. Configuration & Data Modeling

- **Rich Domain Structs Over Flat Primitives:**
  - Never flatten disparate configuration into loose primitive strings or global variables.
  - Always group settings logically into domain structs (`AppConfig`, `ServerConfig`, `DatabaseConfig`, `SecurityConfig`, `SandboxConfig`, `StorageConfig`).
- **Layered Precedence:**
  - Always follow the layered configuration model:
    `In-code safe defaults` → `Optional YAML file (zesh.yaml)` → `Environment variables (highest precedence)`.
  - Development mode must be zero-config and safe out of the box.
  - Production mode must enforce strict fail-fast validation (e.g., explicit 32-byte AES-GCM encryption keys, non-empty database URLs).

---

## 3. Code Style & Commenting Rules

- **NO Tutorial-Style Numbered Comments:**
  - **Never** write sequential numbered comments such as:
    ```go
    // 1. Load configuration
    // 2. Set up logger
    // 3. Initialize server
    ```
  - Code must be idiomatic, well-structured, and self-documenting through clear function and variable names.
- **Explain the "Why", Not the "What":**
  - Do not write comments that merely restate what the next line of code does.
  - Comments should only explain non-obvious design choices, invariants, edge cases, protocol specifics, or security constraints.
- **Dependency Discipline:**
  - Standard library first: Use Go 1.22+ `net/http` and `log/slog`.
  - Use current, actively maintained upstream dependencies (e.g., `go.yaml.in/yaml/v4`, `github.com/moby/moby/client`, `github.com/jackc/pgx/v5`).
  - Never introduce reflection-heavy ORMs; prioritize compile-time type-safety (`sqlc`).

---

## 4. Verification & Testing

- Every package must have accompanying `_test.go` files covering:
  - Happy path execution.
  - Failure/validation edge cases.
  - Race conditions (`go test -race`).
- Never leave commented-out code or dead debug statements in commits.

---

## 5. Git & Commit Standards

- **Strict Conventional Commits:**
  - Always follow standard Conventional Commits format: `<type>(<scope>): <description>`.
  - Allowed types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`.
- **NO Milestone or Roadmap Markers:**
  - Never include internal planning labels, roadmap numbers, or conversational tags (e.g., `(milestone 0)`, `(phase 1)`) in commit messages.
  - Commits document permanent software changes for the repository history, not project management milestones.
- **Clean & Professional:**
  - Imperative mood, lowercase description after the colon, no trailing period.


