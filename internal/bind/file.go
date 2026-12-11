package bind

import (
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"sync"
)

// ErrFileClosed is returned by [FileHeader.Open] and [FileHeader.ReadAll]
// after the file has been closed.
var ErrFileClosed = errors.New("file closed")

// FileHeader represents an uploaded file in a multipart form.
// It provides access to the file's metadata and opens the content lazily.
// Files are opened only when Open or ReadAll is called. Call Close to release
// open handles early; the HTTP server also removes the temporary files when
// the request finishes.
type FileHeader struct {
	Filename string
	Size     int64
	Header   map[string][]string

	src    *multipart.FileHeader
	mu     sync.Mutex
	opened []*trackedFile
	closed bool
}

// NewFileHeader wraps a parsed multipart file header without opening it.
// The content is opened on demand by Open and ReadAll.
func NewFileHeader(src *multipart.FileHeader) *FileHeader {
	return &FileHeader{
		Filename: src.Filename,
		Size:     src.Size,
		Header:   src.Header,
		src:      src,
	}
}

// Open opens the uploaded file for reading. Each call returns a new handle,
// matching multipart.FileHeader.Open, so callers may read concurrently. The
// caller is responsible for closing the returned file, or may call
// FileHeader.Close to close every handle opened through this FileHeader.
// Returns [ErrFileClosed] if Close was called.
func (fh *FileHeader) Open() (multipart.File, error) {
	fh.mu.Lock()
	defer fh.mu.Unlock()

	if fh.closed {
		return nil, fmt.Errorf("%w: %s", ErrFileClosed, fh.Filename)
	}
	if fh.src == nil {
		return nil, fmt.Errorf("file %s: no content available", fh.Filename)
	}

	file, err := fh.src.Open()
	if err != nil {
		return nil, err
	}

	tracked := &trackedFile{File: file, owner: fh}
	fh.opened = append(fh.opened, tracked)
	return tracked, nil
}

// ReadAll reads the entire file content into a byte slice. The file is not
// closed, so Open and ReadAll may be called again afterwards.
// It returns an error if the content is larger than Size, which prevents a
// mismatched or forged size from hiding an oversized upload from the caller.
// Note: this loads the entire file into memory; use Open for large files.
func (fh *FileHeader) ReadAll() (data []byte, err error) {
	if fh.Size < 0 {
		return nil, fmt.Errorf("file %s: invalid size %d", fh.Filename, fh.Size)
	}

	file, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		if cErr := file.Close(); cErr != nil && err == nil {
			err = cErr
		}
	}()

	// Read one byte past the declared size to detect an overflow without
	// buffering more than Size+1 bytes.
	limit := fh.Size
	if limit < math.MaxInt64 {
		limit++
	}
	data, err = io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > fh.Size {
		return nil, fmt.Errorf("file %s: size exceeds declared size of %d bytes", fh.Filename, fh.Size)
	}
	return data, nil
}

// Close closes every file handle opened through this FileHeader and marks it
// closed, so later calls to Open return [ErrFileClosed]. It is safe to call
// Close more than once and to call it after the caller has already closed a
// handle returned by Open.
func (fh *FileHeader) Close() error {
	fh.mu.Lock()
	if fh.closed {
		fh.mu.Unlock()
		return nil
	}
	fh.closed = true
	opened := fh.opened
	fh.opened = nil
	fh.mu.Unlock()

	var errs []error
	for _, file := range opened {
		if err := file.closeInternal(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// release removes a handle from the open set once it has been closed.
func (fh *FileHeader) release(file *trackedFile) {
	fh.mu.Lock()
	defer fh.mu.Unlock()

	for i, opened := range fh.opened {
		if opened == file {
			fh.opened = append(fh.opened[:i], fh.opened[i+1:]...)
			return
		}
	}
}

// trackedFile is a multipart.File that unregisters itself from its owner when
// closed, so FileHeader.Close never double-closes a handle.
type trackedFile struct {
	multipart.File
	owner *FileHeader
	once  sync.Once
}

func (f *trackedFile) Close() error {
	return f.closeInternal()
}

func (f *trackedFile) closeInternal() error {
	var err error
	f.once.Do(func() {
		err = f.File.Close()
		f.owner.release(f)
	})
	return err
}
