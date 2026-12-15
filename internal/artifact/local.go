package artifact

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zeshhq/zesh/internal/config"
)

// LocalStore persists execution artifacts on the local filesystem under a fixed root directory.
type LocalStore struct {
	baseDir string
}

// NewLocalStore constructs a LocalStore rooted at cfg.ArtifactsDir.
func NewLocalStore(cfg config.StorageConfig) (*LocalStore, error) {
	dir := strings.TrimSpace(cfg.ArtifactsDir)
	if dir == "" {
		return nil, errors.New("artifact: storage artifacts_dir cannot be empty")
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve artifacts dir: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create artifacts dir %q: %w", absDir, err)
	}

	return &LocalStore{baseDir: absDir}, nil
}

// Save writes artifact bytes under <baseDir>/<executionID>/<name> and returns the
// normalized relative storage path.
func (s *LocalStore) Save(ctx context.Context, executionID string, name string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	cleanExecID, err := sanitizeSegment(executionID)
	if err != nil {
		return "", fmt.Errorf("invalid execution id: %w", err)
	}
	cleanName, err := sanitizeRelPath(name)
	if err != nil {
		return "", fmt.Errorf("invalid artifact name: %w", err)
	}

	relPath := filepath.ToSlash(filepath.Join(cleanExecID, cleanName))
	fullPath, err := s.resolvePath(relPath)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", fmt.Errorf("create artifact parent dir: %w", err)
	}
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write artifact %q: %w", relPath, err)
	}

	return relPath, nil
}

// Get reads the artifact bytes stored at relPath.
func (s *LocalStore) Get(ctx context.Context, relPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	fullPath, err := s.resolvePath(relPath)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read artifact %q: %w", relPath, err)
	}

	return data, nil
}

// List returns metadata for all persisted artifacts belonging to executionID.
func (s *LocalStore) List(ctx context.Context, executionID string) ([]Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleanExecID, err := sanitizeSegment(executionID)
	if err != nil {
		return nil, fmt.Errorf("invalid execution id: %w", err)
	}

	execDir, err := s.resolvePath(cleanExecID)
	if err != nil {
		return nil, err
	}

	if _, err := os.Stat(execDir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat execution artifacts dir: %w", err)
	}

	var metas []Meta
	err = filepath.WalkDir(execDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		relFromBase, err := filepath.Rel(s.baseDir, p)
		if err != nil {
			return err
		}
		relFromExec, err := filepath.Rel(execDir, p)
		if err != nil {
			return err
		}

		_, mimeType := DetectTypeAndMIME(relFromExec, nil)
		metas = append(metas, Meta{
			Name:      filepath.ToSlash(relFromExec),
			Path:      filepath.ToSlash(relFromBase),
			SizeBytes: info.Size(),
			MimeType:  mimeType,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk execution artifacts: %w", err)
	}

	sort.Slice(metas, func(i, j int) bool {
		return metas[i].Path < metas[j].Path
	})

	return metas, nil
}

func (s *LocalStore) resolvePath(relPath string) (string, error) {
	cleanRel, err := sanitizeRelPath(relPath)
	if err != nil {
		return "", err
	}

	fullPath := filepath.Clean(filepath.Join(s.baseDir, filepath.FromSlash(cleanRel)))
	relCheck, err := filepath.Rel(s.baseDir, fullPath)
	if err != nil {
		return "", ErrInvalidPath
	}
	if relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}

	return fullPath, nil
}

func sanitizeSegment(seg string) (string, error) {
	trimmed := strings.TrimSpace(seg)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", ErrInvalidPath
	}
	if strings.ContainsAny(trimmed, "/\\\x00") {
		return "", ErrInvalidPath
	}
	return trimmed, nil
}

func sanitizeRelPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') {
		return "", ErrInvalidPath
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "/")
	cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(normalized)))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}
