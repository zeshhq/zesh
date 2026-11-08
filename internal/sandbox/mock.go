package sandbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrSandboxStopped = errors.New("sandbox is stopped")
	ErrSandboxNotStarted = errors.New("sandbox is not started")
	ErrFileNotFound    = errors.New("file not found")
)

// MockSandbox is an in-memory test double implementing Sandbox.
type MockSandbox struct {
	mu          sync.RWMutex
	id          string
	started     bool
	stopped     bool
	files       map[string][]byte
	executedCmd [][]string
	onExec      func(ctx context.Context, cmd []string, opts ExecOpts) (*ExecResult, error)
}

func NewMockSandbox(id string) *MockSandbox {
	if id == "" {
		id = "mock-sandbox-0"
	}
	return &MockSandbox{
		id:    id,
		files: make(map[string][]byte),
	}
}

func (m *MockSandbox) ID() string {
	return m.id
}

func (m *MockSandbox) SetOnExec(fn func(ctx context.Context, cmd []string, opts ExecOpts) (*ExecResult, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onExec = fn
}

func (m *MockSandbox) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return ErrSandboxStopped
	}
	m.started = true
	return nil
}

func (m *MockSandbox) Exec(ctx context.Context, cmd []string, opts ExecOpts) (*ExecResult, error) {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return nil, ErrSandboxNotStarted
	}
	if m.stopped {
		m.mu.Unlock()
		return nil, ErrSandboxStopped
	}
	m.executedCmd = append(m.executedCmd, cmd)
	customExec := m.onExec
	m.mu.Unlock()

	if customExec != nil {
		return customExec(ctx, cmd, opts)
	}

	start := time.Now()
	res := &ExecResult{
		ExitCode: 0,
		Duration: time.Since(start),
	}

	if len(cmd) > 0 {
		switch cmd[0] {
		case "echo":
			res.Stdout = strings.Join(cmd[1:], " ") + "\n"
		default:
			res.Stdout = ""
		}
	}

	if opts.Stdout != nil && res.Stdout != "" {
		_, _ = opts.Stdout.Write([]byte(res.Stdout))
	}
	if opts.Stderr != nil && res.Stderr != "" {
		_, _ = opts.Stderr.Write([]byte(res.Stderr))
	}

	return res, nil
}

func (m *MockSandbox) WriteFile(ctx context.Context, path string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started {
		return ErrSandboxNotStarted
	}
	if m.stopped {
		return ErrSandboxStopped
	}

	cleaned := filepath.Clean(path)
	cp := make([]byte, len(data))
	copy(cp, data)
	m.files[cleaned] = cp
	return nil
}

func (m *MockSandbox) ReadFile(ctx context.Context, path string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.started {
		return nil, ErrSandboxNotStarted
	}
	if m.stopped {
		return nil, ErrSandboxStopped
	}

	cleaned := filepath.Clean(path)
	data, ok := m.files[cleaned]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrFileNotFound, path)
	}

	cp := make([]byte, len(data))
	copy(cp, data)
	return cp, nil
}

func (m *MockSandbox) CopyArtifacts(ctx context.Context, patterns []string) ([]ArtifactFile, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.started {
		return nil, ErrSandboxNotStarted
	}
	if m.stopped {
		return nil, ErrSandboxStopped
	}

	var matched []ArtifactFile
	for path, data := range m.files {
		for _, pattern := range patterns {
			match, err := filepath.Match(pattern, path)
			if err == nil && match {
				cp := make([]byte, len(data))
				copy(cp, data)
				matched = append(matched, ArtifactFile{Path: path, Data: cp})
				break
			}
			baseMatch, err := filepath.Match(pattern, filepath.Base(path))
			if err == nil && baseMatch {
				cp := make([]byte, len(data))
				copy(cp, data)
				matched = append(matched, ArtifactFile{Path: path, Data: cp})
				break
			}
		}
	}

	return matched, nil
}

func (m *MockSandbox) Stop(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	return nil
}

func (m *MockSandbox) IsStarted() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.started
}

func (m *MockSandbox) IsStopped() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.stopped
}

func (m *MockSandbox) ExecutedCommands() [][]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([][]string, len(m.executedCmd))
	for i, c := range m.executedCmd {
		cp := make([]string, len(c))
		copy(cp, c)
		result[i] = cp
	}
	return result
}

// MockManager is a test double implementing Manager.
type MockManager struct {
	mu        sync.RWMutex
	sandboxes []*MockSandbox
	closed    bool
}

func NewMockManager() *MockManager {
	return &MockManager{}
}

func (m *MockManager) Create(ctx context.Context, opts CreateOpts) (Sandbox, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errors.New("mock manager is closed")
	}

	id := fmt.Sprintf("mock-sandbox-%d", len(m.sandboxes)+1)
	sb := NewMockSandbox(id)
	m.sandboxes = append(m.sandboxes, sb)
	return sb, nil
}

func (m *MockManager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *MockManager) Sandboxes() []*MockSandbox {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*MockSandbox, len(m.sandboxes))
	copy(result, m.sandboxes)
	return result
}

