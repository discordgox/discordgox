package gateway

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func FuzzLimitedDecompReader(f *testing.F) {
	f.Add([]byte("hello world"), int64(64))
	f.Add([]byte("exact"), int64(5))
	f.Add([]byte("too-long-payload"), int64(4))
	f.Add([]byte("anything"), int64(0))
	f.Add([]byte(""), int64(10))
	f.Add(bytes.Repeat([]byte("A"), 4096), int64(1024))

	f.Fuzz(func(t *testing.T, data []byte, limit int64) {
		if limit < -1 {
			limit = -1
		}
		if limit > 64<<10 {
			limit = 64 << 10
		}

		lr := &limitedDecompReader{
			r:         bytes.NewReader(data),
			remaining: limit,
		}
		out, err := io.ReadAll(lr)

		if limit < 0 {
			if !errors.Is(err, ErrFrameTooLarge) || len(out) != 0 {
				t.Fatalf("limit=%d: got len=%d err=%v, want ErrFrameTooLarge", limit, len(out), err)
			}
			return
		}
		if int64(len(out)) > limit {
			t.Fatalf("read %d bytes exceeding limit %d", len(out), limit)
		}
		if int64(len(data)) > limit {
			if !errors.Is(err, ErrFrameTooLarge) {
				t.Fatalf("len(data)=%d > limit=%d: expected ErrFrameTooLarge, got %v", len(data), limit, err)
			}
		} else {
			if err != nil || !bytes.Equal(out, data) {
				t.Fatalf("len(data)=%d <= limit=%d: got len=%d err=%v", len(data), limit, len(out), err)
			}
		}
	})
}

func FuzzCompressedStreamBounds(f *testing.F) {
	compressZlib := func(in []byte) []byte {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, _ = w.Write(in)
		_ = w.Close()
		return buf.Bytes()
	}
	compressZstd := func(in []byte) []byte {
		var buf bytes.Buffer
		w, _ := zstd.NewWriter(&buf)
		_, _ = w.Write(in)
		_ = w.Close()
		return buf.Bytes()
	}

	sample := []byte(`{"op":0,"t":"READY","s":1,"d":{"v":10}}`)
	bomb := bytes.Repeat([]byte("0"), 128<<10)

	f.Add(uint8(0), compressZstd(sample))
	f.Add(uint8(1), compressZlib(sample))
	f.Add(uint8(0), compressZstd(bomb))
	f.Add(uint8(1), compressZlib(bomb))
	f.Add(uint8(0), []byte("corrupted-zstd"))
	f.Add(uint8(1), []byte("corrupted-zlib"))

	const capBytes = 32 << 10
	f.Fuzz(func(t *testing.T, mode byte, wire []byte) {
		var decomp io.Reader
		switch mode % 2 {
		case 0:
			zr, err := zstd.NewReader(bytes.NewReader(wire), zstd.WithDecoderConcurrency(1))
			if err != nil {
				return
			}
			defer zr.Close()
			decomp = zr
		default:
			zr, err := zlib.NewReader(bytes.NewReader(wire))
			if err != nil {
				return
			}
			defer zr.Close()
			decomp = zr
		}

		lr := &limitedDecompReader{r: decomp, remaining: capBytes}
		out, _ := io.ReadAll(lr)
		if int64(len(out)) > capBytes {
			t.Fatalf("decompressed output %d exceeded cap %d", len(out), capBytes)
		}
	})
}
