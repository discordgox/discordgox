// Package gateway implements a shard-aware Discord Gateway v10 WebSocket client
// using coder/websocket with zstd-stream and zlib-stream transport compression.
package gateway

import (
	"compress/zlib"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/types"
	"github.com/klauspost/compress/zstd"
)

// MaxGatewayFrameBytes is the maximum compressed/decompressed single Gateway message size (64 MiB).
const MaxGatewayFrameBytes = 64 << 20

// ErrFrameTooLarge indicates a Gateway payload exceeded the allowed frame size budget.
var ErrFrameTooLarge = errors.New("gateway: frame exceeds maximum allowed bytes")

type limitedDecompReader struct {
	r         io.Reader
	remaining int64
}

func (l *limitedDecompReader) Read(p []byte) (int, error) {
	if l.remaining < 0 {
		return 0, ErrFrameTooLarge
	}
	if len(p) == 0 {
		return 0, nil
	}
	if l.remaining < math.MaxInt64 && int64(len(p)) > l.remaining+1 {
		p = p[:l.remaining+1]
	}
	n, err := l.r.Read(p)
	if int64(n) > l.remaining {
		allowed := int(l.remaining)
		l.remaining = -1
		return allowed, ErrFrameTooLarge
	}
	l.remaining -= int64(n)
	return n, err
}

// CompressionMode selects the Discord Gateway transport compression algorithm.
type CompressionMode string

const (
	// CompressionNone disables Gateway WebSocket transport compression.
	CompressionNone CompressionMode = ""
	// CompressionZlibStream enables zlib-stream Gateway transport compression.
	CompressionZlibStream CompressionMode = "zlib-stream"
	// CompressionZstdStream enables zstd-stream Gateway transport compression.
	CompressionZstdStream CompressionMode = "zstd-stream"
)

// wsBinaryStream presents a continuous io.Reader stream over consecutive WebSocket
// binary messages from a *websocket.Conn, respecting per-read contexts.
type wsBinaryStream struct {
	conn     *websocket.Conn
	ctx      context.Context
	curFrame []byte
}

func (s *wsBinaryStream) Read(p []byte) (int, error) {
	for len(s.curFrame) == 0 {
		msgType, data, err := s.conn.Read(s.ctx)
		if err != nil {
			return 0, err
		}
		if msgType != websocket.MessageBinary {
			return 0, fmt.Errorf("gateway: expected binary compressed frame, got %v (%q)", msgType, string(data))
		}
		s.curFrame = data
	}

	n := copy(p, s.curFrame)
	s.curFrame = s.curFrame[n:]
	return n, nil
}

type payloadReader struct {
	conn           *websocket.Conn
	mode           CompressionMode
	maxDecompBytes int64
	stream         *wsBinaryStream
	limited        *limitedDecompReader
	closer         io.Closer
	dec            *jsontext.Decoder
}

func newPayloadReader(conn *websocket.Conn, mode CompressionMode) *payloadReader {
	conn.SetReadLimit(MaxGatewayFrameBytes)
	return &payloadReader{
		conn:           conn,
		mode:           mode,
		maxDecompBytes: MaxGatewayFrameBytes,
	}
}

func (pr *payloadReader) initStream(ctx context.Context) error {
	pr.stream = &wsBinaryStream{
		conn: pr.conn,
		ctx:  ctx,
	}
	var decomp io.Reader
	switch pr.mode {
	case CompressionZlibStream:
		zr, err := zlib.NewReader(pr.stream)
		if err != nil {
			return fmt.Errorf("gateway: init zlib-stream reader: %w", err)
		}
		pr.closer = zr
		decomp = zr
	case CompressionZstdStream:
		zr, err := zstd.NewReader(pr.stream, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return fmt.Errorf("gateway: init zstd-stream reader: %w", err)
		}
		pr.closer = zr.IOReadCloser()
		decomp = zr
	default:
		return fmt.Errorf("gateway: unsupported compression mode %q", pr.mode)
	}
	pr.limited = &limitedDecompReader{
		r:         decomp,
		remaining: pr.maxDecompBytes,
	}
	pr.dec = jsontext.NewDecoder(pr.limited)
	return nil
}

// Next reads and decodes the next GatewayPayload from the WebSocket connection.
func (pr *payloadReader) Next(ctx context.Context) (types.GatewayPayload, error) {
	var payload types.GatewayPayload

	if pr.mode == CompressionNone {
		_, raw, err := pr.conn.Read(ctx)
		if err != nil {
			return payload, err
		}
		if err := jsonv2.Unmarshal(raw, &payload); err != nil {
			return payload, fmt.Errorf("gateway: unmarshal payload: %w", err)
		}
		return payload, nil
	}

	if pr.dec == nil {
		if err := pr.initStream(ctx); err != nil {
			return payload, err
		}
	}
	pr.stream.ctx = ctx
	pr.limited.remaining = pr.maxDecompBytes

	val, err := pr.dec.ReadValue()
	if err != nil {
		return payload, err
	}
	if err := jsonv2.Unmarshal(val, &payload); err != nil {
		return payload, fmt.Errorf("gateway: unmarshal compressed payload: %w", err)
	}
	return payload, nil
}

func (pr *payloadReader) Close() error {
	if pr.closer != nil {
		err := pr.closer.Close()
		pr.closer = nil
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	return nil
}
