package sandbox

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	StreamStdin  byte = 0
	StreamStdout byte = 1
	StreamStderr byte = 2

	headerSize = 8
)

// DemuxResult contains the demultiplexed stdout and stderr streams.
type DemuxResult struct {
	Stdout bytes.Buffer
	Stderr bytes.Buffer
}

// DemuxDockerStream decodes Docker's multiplexed stdout/stderr binary stream into separate writers.
// If stdoutWriter or stderrWriter is non-nil, data is streamed directly to them as frames arrive.
// It also accumulates the complete output into DemuxResult up to maxCaptureBytes (0 = unlimited).
func DemuxDockerStream(r io.Reader, stdoutWriter, stderrWriter io.Writer, maxCaptureBytes int64) (*DemuxResult, error) {
	result := &DemuxResult{}
	header := make([]byte, headerSize)

	for {
		_, err := io.ReadFull(r, header)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, fmt.Errorf("read multiplexed header: %w", err)
		}

		streamType := header[0]
		frameSize := binary.BigEndian.Uint32(header[4:8])
		if frameSize == 0 {
			continue
		}

		frameReader := io.LimitReader(r, int64(frameSize))
		var targetWriter io.Writer
		var captureBuffer *bytes.Buffer

		switch streamType {
		case StreamStdout:
			targetWriter = stdoutWriter
			captureBuffer = &result.Stdout
		case StreamStderr:
			targetWriter = stderrWriter
			captureBuffer = &result.Stderr
		default:
			// Unrecognized or stdin echo frame: discard frame content.
			if _, err := io.Copy(io.Discard, frameReader); err != nil {
				return nil, fmt.Errorf("discard unknown stream frame: %w", err)
			}
			continue
		}

		buf := make([]byte, 32*1024)
		for {
			n, readErr := frameReader.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if targetWriter != nil {
					if _, err := targetWriter.Write(chunk); err != nil {
						return nil, fmt.Errorf("write stream output: %w", err)
					}
				}
				if maxCaptureBytes <= 0 || int64(captureBuffer.Len()+n) <= maxCaptureBytes {
					captureBuffer.Write(chunk)
				}
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					break
				}
				return nil, fmt.Errorf("read frame payload: %w", readErr)
			}
		}
	}

	return result, nil
}

