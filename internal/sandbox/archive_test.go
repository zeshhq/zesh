package sandbox

import (
	"archive/tar"
	"bytes"
	"io"
	"testing"
)

func TestBuildTarArchive(t *testing.T) {
	t.Run("single file with intermediate directories", func(t *testing.T) {
		content := []byte("package main\n\nfunc main() {}\n")
		target := "/workspace/cmd/zesh/main.go"

		r, err := buildTarArchive(target, content)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		tr := tar.NewReader(r)
		var entries []string
		var foundFile bool

		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("reading tar failed: %v", err)
			}
			entries = append(entries, hdr.Name)
			if hdr.Name == "workspace/cmd/zesh/main.go" {
				foundFile = true
				data, err := io.ReadAll(tr)
				if err != nil {
					t.Fatalf("read content: %v", err)
				}
				if !bytes.Equal(data, content) {
					t.Errorf("content mismatch")
				}
			}
		}

		if !foundFile {
			t.Errorf("expected file entry not found, got entries: %v", entries)
		}
	})

	t.Run("extract single file", func(t *testing.T) {
		content := []byte("hello world")
		r, err := buildTarArchive("/foo/bar.txt", content)
		if err != nil {
			t.Fatalf("unexpected build error: %v", err)
		}

		extracted, err := extractSingleFileFromTar(r)
		if err != nil {
			t.Fatalf("unexpected extract error: %v", err)
		}

		if !bytes.Equal(extracted, content) {
			t.Errorf("expected %q, got %q", string(content), string(extracted))
		}
	})
}

