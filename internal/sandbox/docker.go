package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/zeshhq/zesh/internal/config"
)

// DockerManager manages ephemeral sandboxes backed by Docker containers.
type DockerManager struct {
	cli *client.Client
	cfg config.SandboxConfig
}

// New creates a DockerManager using the domain SandboxConfig.
func New(cfg config.SandboxConfig) (*DockerManager, error) {
	opts := []client.Opt{client.WithAPIVersionNegotiation()}
	if cfg.DockerHost != "" {
		opts = append(opts, client.WithHost(cfg.DockerHost))
	} else {
		opts = append(opts, client.FromEnv)
	}

	cli, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("create moby docker client: %w", err)
	}

	return &DockerManager{
		cli: cli,
		cfg: cfg,
	}, nil
}

// Close closes the underlying Docker client connection.
func (m *DockerManager) Close() error {
	return m.cli.Close()
}

// Create provisions a new sandbox container based on the provided options.
func (m *DockerManager) Create(ctx context.Context, opts CreateOpts) (Sandbox, error) {
	image := opts.Image
	if image == "" {
		image = m.cfg.RunnerImage
	}

	// Verify image availability locally; pull if not found.
	if err := m.ensureImage(ctx, image); err != nil {
		return nil, fmt.Errorf("ensure image %q: %w", image, err)
	}

	workingDir := opts.WorkingDir
	if workingDir == "" {
		workingDir = "/workspace"
	}

	labels := make(map[string]string)
	for k, v := range opts.Labels {
		labels[k] = v
	}
	labels["zesh.managed"] = "true"
	labels["zesh.created_at"] = fmt.Sprintf("%d", time.Now().Unix())

	hostConfig := &container.HostConfig{
		AutoRemove: false,
	}

	if opts.MemoryLimit > 0 {
		hostConfig.Memory = opts.MemoryLimit
	}
	if opts.NanoCPUs > 0 {
		hostConfig.NanoCPUs = opts.NanoCPUs
	}

	createRes, err := m.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:      image,
			Cmd:        []string{"tail", "-f", "/dev/null"},
			WorkingDir: workingDir,
			Env:        opts.Env,
			Labels:     labels,
		},
		HostConfig: hostConfig,
	})
	if err != nil {
		return nil, fmt.Errorf("create container: %w", err)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = m.cfg.Timeout
	}

	return &DockerSandbox{
		cli:               m.cli,
		containerID:       createRes.ID,
		defaultWorkingDir: workingDir,
		timeout:           timeout,
	}, nil
}

func (m *DockerManager) ensureImage(ctx context.Context, image string) error {
	_, err := m.cli.ImageInspect(ctx, image)
	if err == nil {
		return nil
	}

	slog.Info("sandbox image not found locally, pulling...", "image", image)
	pullRes, err := m.cli.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull image: %w", err)
	}

	if err := pullRes.Wait(ctx); err != nil {
		return fmt.Errorf("wait for image pull: %w", err)
	}

	slog.Info("sandbox image successfully pulled", "image", image)
	return nil
}

// DockerSandbox represents a running container sandbox.
type DockerSandbox struct {
	cli               *client.Client
	containerID       string
	defaultWorkingDir string
	timeout           time.Duration

	mu      sync.Mutex
	started bool
	stopped bool
}

func (s *DockerSandbox) ID() string {
	return s.containerID
}

func (s *DockerSandbox) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return ErrSandboxStopped
	}
	if s.started {
		return nil
	}

	_, err := s.cli.ContainerStart(ctx, s.containerID, client.ContainerStartOptions{})
	if err != nil {
		return fmt.Errorf("start container %s: %w", s.containerID, err)
	}

	s.started = true
	return nil
}

func (s *DockerSandbox) Exec(ctx context.Context, cmd []string, opts ExecOpts) (*ExecResult, error) {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil, ErrSandboxNotStarted
	}
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrSandboxStopped
	}
	s.mu.Unlock()

	workDir := opts.WorkingDir
	if workDir == "" {
		workDir = s.defaultWorkingDir
	}

	execTimeout := opts.Timeout
	if execTimeout <= 0 {
		execTimeout = s.timeout
	}

	execCtx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()

	createRes, err := s.cli.ExecCreate(execCtx, s.containerID, client.ExecCreateOptions{
		Cmd:          cmd,
		WorkingDir:   workDir,
		Env:          opts.Env,
		AttachStdout: true,
		AttachStderr: true,
		AttachStdin:  opts.Stdin != nil,
	})
	if err != nil {
		return nil, fmt.Errorf("create exec process: %w", err)
	}

	startTime := time.Now()
	attachRes, err := s.cli.ExecAttach(execCtx, createRes.ID, client.ExecAttachOptions{})
	if err != nil {
		return nil, fmt.Errorf("attach to exec process: %w", err)
	}
	defer attachRes.Close()

	if opts.Stdin != nil {
		go func() {
			_, _ = io.Copy(attachRes.Conn, opts.Stdin)
			_ = attachRes.CloseWrite()
		}()
	}

	demuxRes, err := DemuxDockerStream(attachRes.Reader, opts.Stdout, opts.Stderr, 32*1024*1024)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("demux exec output stream: %w", err)
	}

	inspectRes, err := s.waitForExecExit(execCtx, createRes.ID)
	if err != nil {
		return nil, err
	}

	return &ExecResult{
		ExitCode: inspectRes.ExitCode,
		Stdout:   demuxRes.Stdout.String(),
		Stderr:   demuxRes.Stderr.String(),
		Duration: time.Since(startTime),
	}, nil
}

func (s *DockerSandbox) waitForExecExit(ctx context.Context, execID string) (client.ExecInspectResult, error) {
	for {
		inspectRes, err := s.cli.ExecInspect(ctx, execID, client.ExecInspectOptions{})
		if err != nil {
			return client.ExecInspectResult{}, fmt.Errorf("inspect exec process: %w", err)
		}
		if !inspectRes.Running {
			return inspectRes, nil
		}

		select {
		case <-ctx.Done():
			return client.ExecInspectResult{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *DockerSandbox) WriteFile(ctx context.Context, targetPath string, data []byte) error {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return ErrSandboxNotStarted
	}
	if s.stopped {
		s.mu.Unlock()
		return ErrSandboxStopped
	}
	s.mu.Unlock()

	absPath := targetPath
	if !strings.HasPrefix(absPath, "/") {
		absPath = path.Join(s.defaultWorkingDir, targetPath)
	}

	tarArchive, err := buildTarArchive(absPath, data)
	if err != nil {
		return fmt.Errorf("build archive for %s: %w", targetPath, err)
	}

	_, err = s.cli.CopyToContainer(ctx, s.containerID, client.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         tarArchive,
	})
	if err != nil {
		return fmt.Errorf("copy archive to container: %w", err)
	}

	return nil
}

func (s *DockerSandbox) ReadFile(ctx context.Context, targetPath string) ([]byte, error) {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil, ErrSandboxNotStarted
	}
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrSandboxStopped
	}
	s.mu.Unlock()

	absPath := targetPath
	if !strings.HasPrefix(absPath, "/") {
		absPath = path.Join(s.defaultWorkingDir, targetPath)
	}

	copyRes, err := s.cli.CopyFromContainer(ctx, s.containerID, client.CopyFromContainerOptions{
		SourcePath: absPath,
	})
	if err != nil {
		return nil, fmt.Errorf("copy from container %s: %w", targetPath, err)
	}
	defer copyRes.Content.Close()

	data, err := extractSingleFileFromTar(copyRes.Content)
	if err != nil {
		return nil, fmt.Errorf("extract %s from tar: %w", targetPath, err)
	}

	return data, nil
}

func (s *DockerSandbox) CopyArtifacts(ctx context.Context, patterns []string) ([]ArtifactFile, error) {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil, ErrSandboxNotStarted
	}
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrSandboxStopped
	}
	s.mu.Unlock()

	var artifacts []ArtifactFile
	seen := make(map[string]bool)

	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}

		// If pattern contains no wildcard characters, attempt direct read.
		if !strings.ContainsAny(pattern, "*?[]") {
			data, err := s.ReadFile(ctx, pattern)
			if err == nil {
				if !seen[pattern] {
					seen[pattern] = true
					artifacts = append(artifacts, ArtifactFile{Path: pattern, Data: data})
				}
			}
			continue
		}

		// Pattern contains wildcards; use find command in sandbox.
		findCmd := []string{"sh", "-c", fmt.Sprintf("find . -maxdepth 4 -name %q -type f", pattern)}
		execRes, err := s.Exec(ctx, findCmd, ExecOpts{})
		if err != nil || execRes.ExitCode != 0 {
			continue
		}

		lines := strings.Split(strings.TrimSpace(execRes.Stdout), "\n")
		for _, line := range lines {
			relPath := strings.TrimSpace(line)
			relPath = strings.TrimPrefix(relPath, "./")
			if relPath == "" || seen[relPath] {
				continue
			}

			data, err := s.ReadFile(ctx, relPath)
			if err != nil {
				continue
			}

			seen[relPath] = true
			artifacts = append(artifacts, ArtifactFile{Path: relPath, Data: data})
		}
	}

	return artifacts, nil
}

func (s *DockerSandbox) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return nil
	}
	s.stopped = true

	stopTimeout := 2
	_, _ = s.cli.ContainerStop(ctx, s.containerID, client.ContainerStopOptions{
		Timeout: &stopTimeout,
	})

	_, err := s.cli.ContainerRemove(ctx, s.containerID, client.ContainerRemoveOptions{
		Force:         true,
		RemoveVolumes: true,
	})
	if err != nil {
		return fmt.Errorf("remove container %s: %w", s.containerID, err)
	}

	return nil
}
