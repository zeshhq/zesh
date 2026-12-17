package artifact

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/zeshhq/zesh/internal/config"
)

func TestLocalStoreSaveGetList(t *testing.T) {
	store, err := NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	ctx := context.Background()
	pngPayload := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	reportPayload := []byte(`{"status":"passed"}`)

	imgPath, err := store.Save(ctx, "exec-123", "test-results/login-chromium/screenshot.png", pngPayload)
	if err != nil {
		t.Fatalf("Save(png) error = %v", err)
	}
	if imgPath != "exec-123/test-results/login-chromium/screenshot.png" {
		t.Fatalf("unexpected imgPath %q", imgPath)
	}

	repPath, err := store.Save(ctx, "exec-123", "playwright-report.json", reportPayload)
	if err != nil {
		t.Fatalf("Save(report) error = %v", err)
	}

	gotImg, err := store.Get(ctx, imgPath)
	if err != nil {
		t.Fatalf("Get(imgPath) error = %v", err)
	}
	if !bytes.Equal(gotImg, pngPayload) {
		t.Fatalf("Get(imgPath) mismatch: got %q, want %q", gotImg, pngPayload)
	}

	gotRep, err := store.Get(ctx, repPath)
	if err != nil {
		t.Fatalf("Get(repPath) error = %v", err)
	}
	if !bytes.Equal(gotRep, reportPayload) {
		t.Fatalf("Get(repPath) mismatch: got %q, want %q", gotRep, reportPayload)
	}

	metas, err := store.List(ctx, "exec-123")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(metas) != 2 {
		t.Fatalf("expected 2 artifacts, got %d", len(metas))
	}
	if metas[0].Name != "playwright-report.json" || metas[0].SizeBytes != int64(len(reportPayload)) {
		t.Fatalf("unexpected first meta: %+v", metas[0])
	}
	if metas[1].Name != "test-results/login-chromium/screenshot.png" || metas[1].MimeType != "image/png" {
		t.Fatalf("unexpected second meta: %+v", metas[1])
	}

	emptyMetas, err := store.List(ctx, "non-existent")
	if err != nil {
		t.Fatalf("List(non-existent) error = %v", err)
	}
	if len(emptyMetas) != 0 {
		t.Fatalf("expected 0 artifacts for non-existent execution, got %d", len(emptyMetas))
	}
}

func TestLocalStoreRejectsTraversalAndMissing(t *testing.T) {
	store, err := NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	ctx := context.Background()

	if _, err := store.Save(ctx, "../escape", "file.txt", []byte("x")); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for traversal executionID, got %v", err)
	}
	if _, err := store.Save(ctx, "exec-1", "../../etc/passwd", []byte("x")); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for traversal name, got %v", err)
	}
	if _, err := store.Get(ctx, "../escape.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath on Get traversal, got %v", err)
	}
	if _, err := store.Get(ctx, "exec-1/missing.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on missing file, got %v", err)
	}
}

func TestDetectTypeAndMIME(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		data     []byte
		wantType string
		wantMIME string
	}{
		{name: "png screenshot", file: "test-results/home.png", wantType: TypeScreenshot, wantMIME: "image/png"},
		{name: "playwright report", file: "playwright-report.json", wantType: TypeTestReport, wantMIME: "application/json"},
		{name: "verification log", file: "verify.log", wantType: TypeLog, wantMIME: "text/plain"},
		{name: "git diff", file: "changes.diff", wantType: TypeDiff, wantMIME: "text/plain"},
		{name: "git patch", file: "changes.patch", wantType: TypeDiff, wantMIME: "text/plain"},
		{name: "trace zip", file: "trace.zip", wantType: TypeOther, wantMIME: "application/zip"},
		{name: "webm video", file: "video.webm", wantType: TypeOther, wantMIME: "video/webm"},
		{name: "unknown extension fallback", file: "artifact.zeshbin", wantType: TypeOther, wantMIME: "application/octet-stream"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, gotMIME := DetectTypeAndMIME(tt.file, tt.data)
			if gotType != tt.wantType {
				t.Errorf("type = %q, want %q", gotType, tt.wantType)
			}
			if gotMIME != tt.wantMIME {
				t.Errorf("mime = %q, want %q", gotMIME, tt.wantMIME)
			}
		})
	}
}
