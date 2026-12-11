package bind

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// parseTestFile parses a single-file multipart form and returns the upstream
// file header.
func parseTestFile(t *testing.T, field, filename, content string) *multipart.FileHeader {
	t.Helper()
	return parseTestFileWithMemory(t, field, filename, content, 32<<20)
}

func parseTestFileWithMemory(t *testing.T, field, filename, content string, maxMemory int64) *multipart.FileHeader {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fileWriter, err := writer.CreateFormFile(field, filename)
	zhtest.AssertNoError(t, err)
	_, err = fileWriter.Write([]byte(content))
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	zhtest.AssertNoError(t, req.ParseMultipartForm(maxMemory))
	t.Cleanup(func() { _ = req.MultipartForm.RemoveAll() })

	files := req.MultipartForm.File[field]
	zhtest.AssertGreater(t, len(files), 0)
	return files[0]
}

func TestFileHeader_Open(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello")
	fh := NewFileHeader(src)

	file, err := fh.Open()
	zhtest.AssertNoError(t, err)
	defer func() { _ = file.Close() }()

	content, err := io.ReadAll(file)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "Hello", string(content))
}

func TestFileHeader_ReadAll(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello, World!")
	fh := NewFileHeader(src)

	content, err := fh.ReadAll()
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "Hello, World!", string(content))
}

func TestFileHeader_ReadAll_DoesNotClose(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello")
	fh := NewFileHeader(src)

	first, err := fh.ReadAll()
	zhtest.AssertNoError(t, err)
	second, err := fh.ReadAll()
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, string(first), string(second))
}

func TestFileHeader_ReadAll_SizeOverflow(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello, World!")
	// Declare a smaller size than the content to simulate a forged or
	// mismatched size.
	src.Size = 5
	fh := NewFileHeader(src)

	_, err := fh.ReadAll()
	zhtest.AssertError(t, err)
	zhtest.AssertContains(t, err.Error(), "exceeds declared size")
}

func TestFileHeader_ReadAll_InvalidSize(t *testing.T) {
	fh := &FileHeader{Filename: "test.txt", Size: -1}

	_, err := fh.ReadAll()
	zhtest.AssertError(t, err)
	zhtest.AssertContains(t, err.Error(), "invalid size")
}

func TestFileHeader_Close(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello")
	fh := NewFileHeader(src)

	zhtest.AssertNoError(t, fh.Close())
	zhtest.AssertNoError(t, fh.Close()) // idempotent

	_, err := fh.Open()
	zhtest.AssertError(t, err)
	zhtest.AssertTrue(t, errors.Is(err, ErrFileClosed))

	_, err = fh.ReadAll()
	zhtest.AssertError(t, err)
	zhtest.AssertTrue(t, errors.Is(err, ErrFileClosed))
}

func TestFileHeader_CloseClosesOpenedFiles(t *testing.T) {
	// Force the file onto disk so closing the underlying handle is observable;
	// in-memory multipart files have a no-op Close.
	src := parseTestFileWithMemory(t, "test", "hello.txt", "Hello", 0)
	fh := NewFileHeader(src)

	file, err := fh.Open()
	zhtest.AssertNoError(t, err)

	zhtest.AssertNoError(t, fh.Close())

	_, err = io.ReadAll(file)
	zhtest.AssertError(t, err)
}

func TestFileHeader_CallerCloseThenFileHeaderClose(t *testing.T) {
	src := parseTestFile(t, "test", "hello.txt", "Hello")
	fh := NewFileHeader(src)

	file, err := fh.Open()
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, file.Close())

	// The handle was already closed by the caller, so closing the FileHeader
	// must not report an error or double close it.
	zhtest.AssertNoError(t, fh.Close())
}

func TestFileHeader_Open_NoSource(t *testing.T) {
	fh := &FileHeader{Filename: "test.txt", Size: 5}

	_, err := fh.Open()
	zhtest.AssertError(t, err)
	zhtest.AssertContains(t, err.Error(), "no content available")
}
