package rest

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrBodyNotRewindable is returned when an HTTP retry (such as 429 or 502) is triggered
// on a streaming multipart upload whose File lacks Bytes, GetBody, and io.Seeker.
var ErrBodyNotRewindable = errors.New("rest: streaming request body cannot be rewound for retry")

// File describes a binary attachment uploaded via Discord's multipart/form-data protocol.
// Provide Bytes, Reader, or GetBody (FileFromPath configures GetBody + Stream automatically).
type File struct {
	Name        string
	ContentType string
	FieldName   string // Optional form field override (defaults to files[%d])
	Bytes       []byte
	Reader      io.Reader
	GetBody     func() (io.ReadCloser, error)
	Stream      bool
}

// FileFromPath constructs a rewind-safe streaming File backed by an OS file path.
// On retries (e.g. HTTP 429 or 5xx), Client.Do opens a fresh *os.File reader without
// buffering the full payload in memory.
func FileFromPath(path string) File {
	return File{
		Name:   filepath.Base(path),
		Stream: true,
		GetBody: func() (io.ReadCloser, error) {
			return os.Open(path)
		},
	}
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "%0D", "\n", "%0A")

var headerSanitizer = strings.NewReplacer("\r", "", "\n", "")

func escapeQuotes(s string) string {
	return quoteEscaper.Replace(s)
}

func sanitizeHeaderValue(v string) string {
	return headerSanitizer.Replace(v)
}

type streamPipeReader struct {
	*io.PipeReader
	done <-chan struct{}
}

func (r *streamPipeReader) Close() error {
	err := r.PipeReader.Close()
	<-r.done
	return err
}

func filesUseStreaming(files []File) bool {
	for _, f := range files {
		if f.Stream || (f.Bytes == nil && f.Reader == nil && f.GetBody != nil) {
			return true
		}
	}
	return false
}

func rewindStreamingFiles(files []File) error {
	for _, f := range files {
		if f.Bytes != nil || f.GetBody != nil {
			continue
		}
		if f.Reader == nil {
			continue
		}
		seeker, ok := f.Reader.(io.Seeker)
		if !ok {
			return ErrBodyNotRewindable
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("%w: %v", ErrBodyNotRewindable, err)
		}
	}
	return nil
}

// EncodeMultipart serializes a JSON payload and binary files into a Discord
// multipart/form-data body, returning the raw body and Content-Type header value.
func EncodeMultipart(payload any, files []File) ([]byte, string, error) {
	return encodeMultipart(payload, nil, files)
}

func encodeMultipart(payload any, formFields map[string]string, files []File) ([]byte, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	if err := writeFormFields(mw, formFields); err != nil {
		return nil, "", err
	}

	if payload != nil {
		jsonBytes, err := jsonv2.Marshal(payload)
		if err != nil {
			return nil, "", fmt.Errorf("rest: marshal payload_json: %w", err)
		}
		if err := writeJSONPayloadPart(mw, jsonBytes); err != nil {
			return nil, "", err
		}
	}

	for i, f := range files {
		var data []byte
		switch {
		case f.Bytes != nil:
			data = f.Bytes
		case f.GetBody != nil:
			rc, err := f.GetBody()
			if err != nil {
				return nil, "", fmt.Errorf("rest: open file[%d] (%s): %w", i, f.Name, err)
			}
			data, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, "", fmt.Errorf("rest: read file[%d] (%s): %w", i, f.Name, err)
			}
		case f.Reader != nil:
			var err error
			data, err = io.ReadAll(f.Reader)
			if err != nil {
				return nil, "", fmt.Errorf("rest: read file[%d] (%s): %w", i, f.Name, err)
			}
		}

		name, fieldName, ct := resolveFileHeaders(i, f, data)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, escapeQuotes(fieldName), escapeQuotes(name)))
		h.Set("Content-Type", sanitizeHeaderValue(ct))
		pw, err := mw.CreatePart(h)
		if err != nil {
			return nil, "", fmt.Errorf("rest: create file part %d: %w", i, err)
		}
		if len(data) > 0 {
			if _, err := pw.Write(data); err != nil {
				return nil, "", fmt.Errorf("rest: write file part %d: %w", i, err)
			}
		}
	}

	if err := mw.Close(); err != nil {
		return nil, "", fmt.Errorf("rest: close multipart writer: %w", err)
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// StreamMultipart streams payload, optional form fields, and files through an io.Pipe
// without buffering entire attachments in memory.
func StreamMultipart(payload any, files []File) (io.ReadCloser, string, error) {
	return streamMultipart(payload, nil, files)
}

func streamMultipart(payload any, formFields map[string]string, files []File) (io.ReadCloser, string, error) {
	var jsonBytes []byte
	if payload != nil {
		var err error
		jsonBytes, err = jsonv2.Marshal(payload)
		if err != nil {
			return nil, "", fmt.Errorf("rest: marshal payload_json: %w", err)
		}
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	ct := mw.FormDataContentType()
	done := make(chan struct{})

	go func() {
		defer close(done)
		var writeErr error
		defer func() {
			if writeErr != nil {
				_ = pw.CloseWithError(writeErr)
				return
			}
			if closeErr := mw.Close(); closeErr != nil {
				_ = pw.CloseWithError(fmt.Errorf("rest: close multipart writer: %w", closeErr))
				return
			}
			_ = pw.Close()
		}()

		if err := writeFormFields(mw, formFields); err != nil {
			writeErr = err
			return
		}
		if jsonBytes != nil {
			if err := writeJSONPayloadPart(mw, jsonBytes); err != nil {
				writeErr = err
				return
			}
		}

		for i, f := range files {
			if err := writeStreamingFilePart(mw, i, f); err != nil {
				writeErr = err
				return
			}
		}
	}()

	return &streamPipeReader{PipeReader: pr, done: done}, ct, nil
}

func writeFormFields(mw *multipart.Writer, formFields map[string]string) error {
	if len(formFields) == 0 {
		return nil
	}
	keys := make([]string, 0, len(formFields))
	for k := range formFields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fw, err := mw.CreateFormField(k)
		if err != nil {
			return fmt.Errorf("rest: create form field %q: %w", k, err)
		}
		if _, err := io.WriteString(fw, formFields[k]); err != nil {
			return fmt.Errorf("rest: write form field %q: %w", k, err)
		}
	}
	return nil
}

func writeJSONPayloadPart(mw *multipart.Writer, jsonBytes []byte) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="payload_json"`)
	h.Set("Content-Type", "application/json")
	pw, err := mw.CreatePart(h)
	if err != nil {
		return fmt.Errorf("rest: create payload_json part: %w", err)
	}
	if _, err := pw.Write(jsonBytes); err != nil {
		return fmt.Errorf("rest: write payload_json: %w", err)
	}
	return nil
}

func writeStreamingFilePart(mw *multipart.Writer, idx int, f File) error {
	var src io.Reader
	var closer io.Closer

	switch {
	case f.Bytes != nil:
		src = bytes.NewReader(f.Bytes)
	case f.GetBody != nil:
		rc, err := f.GetBody()
		if err != nil {
			return fmt.Errorf("rest: open file[%d] (%s): %w", idx, f.Name, err)
		}
		src = rc
		closer = rc
	case f.Reader != nil:
		src = f.Reader
	default:
		src = bytes.NewReader(nil)
	}
	if closer != nil {
		defer closer.Close()
	}

	var sniffBuf [512]byte
	var sniffed []byte
	if f.ContentType == "" {
		n, err := io.ReadFull(src, sniffBuf[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return fmt.Errorf("rest: sniff file[%d] (%s): %w", idx, f.Name, err)
		}
		sniffed = sniffBuf[:n]
	}

	name, fieldName, ct := resolveFileHeaders(idx, f, sniffed)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, escapeQuotes(fieldName), escapeQuotes(name)))
	h.Set("Content-Type", sanitizeHeaderValue(ct))
	partWriter, err := mw.CreatePart(h)
	if err != nil {
		return fmt.Errorf("rest: create file part %d: %w", idx, err)
	}

	if len(sniffed) > 0 {
		if _, err := partWriter.Write(sniffed); err != nil {
			return fmt.Errorf("rest: write file part %d: %w", idx, err)
		}
	}
	if _, err := io.Copy(partWriter, src); err != nil {
		return fmt.Errorf("rest: stream file part %d: %w", idx, err)
	}
	return nil
}

func resolveFileHeaders(idx int, f File, sample []byte) (name, fieldName, contentType string) {
	name = f.Name
	if name == "" {
		name = "file" + strconv.Itoa(idx)
	}
	fieldName = f.FieldName
	if fieldName == "" {
		fieldName = "files[" + strconv.Itoa(idx) + "]"
	}
	contentType = f.ContentType
	if contentType == "" {
		if len(sample) > 0 {
			contentType = http.DetectContentType(sample)
		} else if ext := filepath.Ext(name); ext != "" {
			contentType = mime.TypeByExtension(ext)
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
	}
	return name, fieldName, contentType
}
