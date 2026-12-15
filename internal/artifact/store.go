package artifact

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

const (
	TypeDiff       = "diff"
	TypeLog        = "log"
	TypeScreenshot = "screenshot"
	TypeTestReport = "test_report"
	TypeOther      = "other"
)

var (
	ErrNotFound    = errors.New("artifact: not found")
	ErrInvalidPath = errors.New("artifact: invalid path")
)

// Meta describes a persisted artifact file on storage.
type Meta struct {
	Name      string
	Path      string
	SizeBytes int64
	MimeType  string
}

// Store abstracts persistence for execution evidence (screenshots, logs, reports, diffs).
type Store interface {
	Save(ctx context.Context, executionID string, name string, data []byte) (string, error)
	Get(ctx context.Context, relPath string) ([]byte, error)
	List(ctx context.Context, executionID string) ([]Meta, error)
}

// DetectTypeAndMIME infers the database artifact type and MIME content type from
// the file name and payload bytes.
func DetectTypeAndMIME(name string, data []byte) (artifactType, mimeType string) {
	ext := strings.ToLower(filepath.Ext(name))
	lower := strings.ToLower(name)

	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		artifactType = TypeScreenshot
	case ".diff", ".patch":
		artifactType = TypeDiff
	case ".log", ".txt":
		artifactType = TypeLog
	case ".json", ".xml", ".html":
		if strings.Contains(lower, "report") || strings.Contains(lower, "playwright") || strings.Contains(lower, "junit") || strings.Contains(lower, "test") {
			artifactType = TypeTestReport
		} else {
			artifactType = TypeOther
		}
	default:
		artifactType = TypeOther
	}

	if ext != "" {
		mimeType = mime.TypeByExtension(ext)
	}
	if mimeType == "" && len(data) > 0 {
		mimeType = http.DetectContentType(data)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if semi := strings.Index(mimeType, ";"); semi != -1 {
		mimeType = strings.TrimSpace(mimeType[:semi])
	}

	return artifactType, mimeType
}
