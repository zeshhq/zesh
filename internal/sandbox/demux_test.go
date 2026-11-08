package sandbox

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func encodeFrame(streamType byte, payload []byte) []byte {
	header := make([]byte, headerSize)
	header[0] = streamType
	binary.BigEndian.PutUint32(header[4:8], uint32(len(payload)))
	return append(header, payload...)
}

func TestDemuxDockerStream(t *testing.T) {
	t.Run("interleaved stdout and stderr", func(t *testing.T) {
		var stream bytes.Buffer
		stream.Write(encodeFrame(StreamStdout, []byte("Hello ")))
		stream.Write(encodeFrame(StreamStderr, []byte("Warning: low memory\n")))
		stream.Write(encodeFrame(StreamStdout, []byte("World!\n")))

		var liveOut bytes.Buffer
		var liveErr bytes.Buffer

		res, err := DemuxDockerStream(&stream, &liveOut, &liveErr, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got := res.Stdout.String(); got != "Hello World!\n" {
			t.Errorf("expected stdout %q, got %q", "Hello World!\n", got)
		}
		if got := res.Stderr.String(); got != "Warning: low memory\n" {
			t.Errorf("expected stderr %q, got %q", "Warning: low memory\n", got)
		}

		if got := liveOut.String(); got != "Hello World!\n" {
			t.Errorf("expected live stdout %q, got %q", "Hello World!\n", got)
		}
		if got := liveErr.String(); got != "Warning: low memory\n" {
			t.Errorf("expected live stderr %q, got %q", "Warning: low memory\n", got)
		}
	})

	t.Run("empty stream", func(t *testing.T) {
		res, err := DemuxDockerStream(strings.NewReader(""), nil, nil, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout.Len() != 0 || res.Stderr.Len() != 0 {
			t.Errorf("expected empty buffers, got stdout=%d, stderr=%d", res.Stdout.Len(), res.Stderr.Len())
		}
	})

	t.Run("unknown stream frame ignored", func(t *testing.T) {
		var stream bytes.Buffer
		stream.Write(encodeFrame(StreamStdin, []byte("ignored input echo")))
		stream.Write(encodeFrame(StreamStdout, []byte("success")))

		res, err := DemuxDockerStream(&stream, nil, nil, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := res.Stdout.String(); got != "success" {
			t.Errorf("expected %q, got %q", "success", got)
		}
	})

	t.Run("max capture bytes enforced", func(t *testing.T) {
		var stream bytes.Buffer
		stream.Write(encodeFrame(StreamStdout, []byte("1234567890")))

		res, err := DemuxDockerStream(&stream, nil, nil, 5)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout.Len() > 5 {
			t.Errorf("expected capped length <= 5, got %d", res.Stdout.Len())
		}
	})
}

