package sandbox

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

// buildTarArchive packs a single file along with any parent directories into a tar stream.
// targetPath should be an absolute path (e.g. "/workspace/src/main.go").
func buildTarArchive(targetPath string, data []byte) (io.Reader, error) {
	cleanPath := path.Clean(targetPath)
	trimmed := strings.TrimPrefix(cleanPath, "/")
	if trimmed == "" || trimmed == "." {
		return nil, errors.New("invalid target file path")
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	now := time.Now()

	// Add intermediate parent directories if present.
	parts := strings.Split(path.Dir(trimmed), "/")
	var currentDir string
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if currentDir == "" {
			currentDir = p
		} else {
			currentDir = currentDir + "/" + p
		}
		dirHeader := &tar.Header{
			Name:     currentDir + "/",
			Mode:     0755,
			Typeflag: tar.TypeDir,
			ModTime:  now,
		}
		if err := tw.WriteHeader(dirHeader); err != nil {
			return nil, fmt.Errorf("write tar dir header %q: %w", currentDir, err)
		}
	}

	fileHeader := &tar.Header{
		Name:     trimmed,
		Mode:     0644,
		Size:     int64(len(data)),
		Typeflag: tar.TypeReg,
		ModTime:  now,
	}
	if err := tw.WriteHeader(fileHeader); err != nil {
		return nil, fmt.Errorf("write tar file header: %w", err)
	}

	if _, err := tw.Write(data); err != nil {
		return nil, fmt.Errorf("write tar file content: %w", err)
	}

	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("close tar writer: %w", err)
	}

	return &buf, nil
}

// extractSingleFileFromTar extracts the first regular file found inside a tar stream.
func extractSingleFileFromTar(r io.Reader) ([]byte, error) {
	tr := tar.NewReader(r)

	for {
		hdr, err := tr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("read tar entry: %w", err)
		}

		if hdr.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, fmt.Errorf("read tar file content: %w", err)
			}
			return data, nil
		}
	}

	return nil, errors.New("no regular file found in tar stream")
}
