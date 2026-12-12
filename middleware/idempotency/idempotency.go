package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"math/rand"
	"net/http"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates an idempotency middleware with the provided configuration that handles
// idempotent requests. It caches responses for state-changing operations and replays
// them for identical requests.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("idempotency.New", cfg); ok {
		c = user.withDefaults()
	}

	if c.MaxBodySize != nil && *c.MaxBodySize < 0 {
		panic("idempotency: MaxBodySize must not be negative")
	}
	if c.MaxResponseSize != nil && *c.MaxResponseSize < 0 {
		panic("idempotency: MaxResponseSize must not be negative")
	}
	if c.MaxKeys != nil && *c.MaxKeys < 0 {
		panic("idempotency: MaxKeys must not be negative")
	}

	var store Store
	if c.Store != nil {
		store = c.Store
	} else {
		store = NewMemoryStore(*c.MaxKeys)
	}

	stateChangingMethods := map[string]bool{
		http.MethodPost:   true,
		http.MethodPut:    true,
		http.MethodPatch:  true,
		http.MethodDelete: true,
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "idempotency")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !stateChangingMethods[r.Method] {
				next.ServeHTTP(w, r)
				return
			}

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			idempotencyKey := r.Header.Get(c.HeaderName)

			if c.Required && idempotencyKey == "" {
				detail := problem.NewDetail(http.StatusBadRequest, "Idempotency-Key header is required")
				_ = detail.RenderAuto(w, r)
				return
			}

			if idempotencyKey == "" {
				next.ServeHTTP(w, r)
				return
			}

			body, tooLarge, err := readRequestBody(r, *c.MaxBodySize)
			if err != nil {
				if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
					detail := problem.NewDetail(http.StatusRequestEntityTooLarge, "Request body exceeds maximum allowed size")
					_ = detail.RenderAuto(w, r)
					return
				}
				log.FromContext(r.Context()).Error("Failed to read request body for idempotency", "error", err)
				detail := problem.NewDetail(http.StatusInternalServerError, "Failed to read request body")
				_ = detail.RenderAuto(w, r)
				return
			}

			if tooLarge {
				// The body exceeds the hash limit, so it is not cached. The
				// full stream is restored for the handler; nothing was lost.
				next.ServeHTTP(w, r)
				return
			}

			bodyHash := sha256.Sum256(body)
			fingerprint := hex.EncodeToString(bodyHash[:])
			cacheKey := idempotencyCacheKey(idempotencyKey, r)

			record, found, err := store.Get(r.Context(), cacheKey)
			if err != nil {
				// Log error and continue (fail open)
				log.FromContext(r.Context()).Error("Idempotency store get failed", "error", err)
				found = false
			}
			if found && !validStoredStatus(record.StatusCode) {
				// A record written with an incompatible schema can decode
				// without a status. Replaying it would call WriteHeader(0) and
				// panic, so treat it as a miss.
				found = false
			}
			if found {
				if !fingerprintMatches(record, fingerprint) {
					renderFingerprintMismatch(w, r)
					return
				}
				// Replay headers from cached record, avoiding duplicates from other middleware
				replayHeaders(w, record.Headers)
				w.Header().Set(httpx.HeaderXIdempotencyReplay, "true")
				w.WriteHeader(record.StatusCode)
				_, _ = w.Write(record.Body)
				return
			}

			lockToken, locked, err := store.Lock(r.Context(), cacheKey)
			if err != nil {
				log.FromContext(r.Context()).Error("Idempotency store lock failed", "error", err)
				next.ServeHTTP(w, r)
				return
			}
			if !locked {
				// Another request is in-flight, wait for it to complete with exponential backoff and jitter
				sleepInterval := c.LockRetryInterval
				for retries := 0; retries < c.LockMaxRetries; retries++ {
					jitteredInterval := addJitter(sleepInterval)

					select {
					case <-time.After(jitteredInterval):
					case <-r.Context().Done():
						detail := problem.NewDetail(http.StatusServiceUnavailable, "Request cancelled")
						_ = detail.RenderAuto(w, r)
						return
					}

					sleepInterval = time.Duration(math.Min(
						float64(sleepInterval)*c.LockBackoffMultiplier,
						float64(c.LockMaxInterval),
					))

					record, found, err = store.Get(r.Context(), cacheKey)
					if err != nil {
						log.FromContext(r.Context()).Error("Idempotency store get failed while waiting", "error", err)
						next.ServeHTTP(w, r)
						return
					}
					if found && validStoredStatus(record.StatusCode) {
						if !fingerprintMatches(record, fingerprint) {
							renderFingerprintMismatch(w, r)
							return
						}
						// Replay headers from cached record, avoiding duplicates from other middleware
						replayHeaders(w, record.Headers)
						w.Header().Set(httpx.HeaderXIdempotencyReplay, "true")
						w.WriteHeader(record.StatusCode)
						_, _ = w.Write(record.Body)
						return
					}
				}
				// Max retries exhausted, another request is still in-flight
				detail := problem.NewDetail(http.StatusConflict, "Idempotent request is still being processed")
				_ = detail.RenderAuto(w, r)
				return
			}

			// The response may already be committed when the handler returns, so
			// the record write and the unlock must still run after the client
			// disconnects or the request deadline expires. Values on the request
			// context, including the logger, are retained.
			storeCtx := context.WithoutCancel(r.Context())

			// Ensure unlock happens even if handler panics
			defer func() {
				if err := store.Unlock(storeCtx, cacheKey, lockToken); err != nil {
					log.FromContext(storeCtx).Error("Idempotency store unlock failed", "error", err)
				}
			}()

			maxResponseSize := *c.MaxResponseSize
			recorder := &idempotencyResponseRecorder{
				ResponseBuffer:  rwutil.NewResponseBuffer(w, maxResponseSize),
				maxResponseSize: maxResponseSize,
				cacheable:       true,
			}

			next.ServeHTTP(recorder, r)

			if recorder.Hijacked {
				return
			}

			if recorder.cacheable && recorder.HasWritten && recorder.Status >= 200 && recorder.Status < 300 {
				record := Record{
					StatusCode: recorder.Status,
					Headers:    recorder.headers,
					Body:       recorder.Buf.Bytes(),
					BodyHash:   fingerprint,
					CreatedAt:  time.Now().UTC(),
				}

				if err := store.Set(storeCtx, cacheKey, record, c.TTL); err != nil {
					log.FromContext(storeCtx).Error("Idempotency store set failed", "error", err)
				}
			}

			// Persist before the client sees a success response. Responses that
			// streamed because they exceeded MaxResponseSize were already sent.
			if recorder.HasWritten {
				recorder.Commit()
			}
		})
	}
}

// idempotencyResponseRecorder captures response data for idempotency caching.
type idempotencyResponseRecorder struct {
	*rwutil.ResponseBuffer
	headers         []string // flat slice: [key1, val1, key2, val2, ...]
	maxResponseSize int64
	cacheable       bool
}

// skippedReplayHeaders are hop-by-hop or sensitive response headers that must
// not be replayed from an idempotency record.
var skippedReplayHeaders = map[string]struct{}{
	httpx.HeaderConnection:         {},
	httpx.HeaderKeepAlive:          {},
	httpx.HeaderSetCookie:          {},
	httpx.HeaderDate:               {},
	httpx.HeaderProxyAuthenticate:  {},
	httpx.HeaderProxyAuthorization: {},
	httpx.HeaderTE:                 {},
	httpx.HeaderTrailer:            {},
	httpx.HeaderTransferEncoding:   {},
	httpx.HeaderUpgrade:            {},
}

func (i *idempotencyResponseRecorder) WriteHeader(statusCode int) {
	// Informational responses are forwarded once and never become the cached
	// final status or headers of the idempotency record.
	if rwutil.IsInformational(statusCode) {
		i.ResponseWriter.WriteHeader(statusCode)
		return
	}

	if i.HasWritten {
		return
	}
	i.ResponseBuffer.WriteHeader(statusCode)

	// Build flat header slice for efficient storage and replay
	for k, v := range i.Header() {
		if _, skip := skippedReplayHeaders[k]; skip {
			continue
		}
		for _, val := range v {
			i.headers = append(i.headers, k, val)
		}
	}
}

// ReadFrom implements io.ReaderFrom through Write so the response size limit
// and cacheability rules apply to io.Copy-based handlers too. The promoted
// ResponseBuffer.ReadFrom would bypass them.
func (i *idempotencyResponseRecorder) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{i}, r)
}

// Write buffers the response so the record can be persisted before the client
// sees it, then relays it. The writes go through an io.Writer view because the
// middleware only relays bytes produced by the handler; keeping the static
// type free of http.ResponseWriter makes that relay explicit and avoids
// false-positive XSS reports from taint analysis.
func (i *idempotencyResponseRecorder) Write(p []byte) (int, error) {
	if !i.HasWritten {
		i.WriteHeader(http.StatusOK)
	}
	if i.Hijacked || !i.Buffering {
		return io.Writer(i.ResponseWriter).Write(p)
	}
	// Once the response exceeds MaxResponseSize, stop buffering and stream it
	// without caching.
	if i.maxResponseSize > 0 && int64(i.Buf.Len()+len(p)) > i.maxResponseSize {
		i.cacheable = false
		i.Buffering = false
		i.CommitHeader()
		if i.Buf.Len() > 0 {
			_, _ = io.Writer(i.ResponseWriter).Write(i.Buf.Bytes())
			i.Buf.Reset()
		}
		return io.Writer(i.ResponseWriter).Write(p)
	}
	return i.Buf.Write(p)
}

// Flush commits the buffered response and flushes the underlying writer. A
// flushed response is streamed and is not recorded for replay.
func (i *idempotencyResponseRecorder) Flush() {
	if i.Buffering {
		i.cacheable = false
		i.Commit()
	}
	if f, ok := i.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// idempotencyCacheKey builds a length-prefixed digest of the request identity.
// Length prefixes keep the components injective, and the host and query string
// are part of the identity so different targets cannot share a record.
//
// The request body is deliberately not part of the key. Reusing a key with a
// different payload must be detected against the stored record so the caller
// gets an explicit mismatch error instead of a silent second execution.
func idempotencyCacheKey(key string, r *http.Request) string {
	h := sha256.New()
	for _, part := range []string{
		key,
		r.Host,
		r.Method,
		r.URL.EscapedPath(),
		r.URL.RawQuery,
	} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write([]byte(part))
	}
	return key + ":" + hex.EncodeToString(h.Sum(nil))
}

// fingerprintMatches reports whether a stored record was created from the same
// request body as the current request. An empty stored hash means the record
// predates fingerprinting or was written by a custom store; those records are
// replayed for backward compatibility.
func fingerprintMatches(record Record, fingerprint string) bool {
	return record.BodyHash == "" || record.BodyHash == fingerprint
}

func renderFingerprintMismatch(w http.ResponseWriter, r *http.Request) {
	detail := problem.NewDetail(http.StatusUnprocessableEntity, "Idempotency-Key was reused with a different request body")
	_ = detail.RenderAuto(w, r)
}

func validStoredStatus(code int) bool {
	return code >= 100 && code <= 999
}

// replayHeaders writes cached headers to the response, skipping headers
// that may already be present from other middleware (e.g., security headers).
// Headers are stored as a flat slice [key1, val1, key2, val2, ...].
func replayHeaders(w http.ResponseWriter, headers []string) {
	// Check which header keys are already present (set by other middleware)
	// We do this once before replay to avoid duplicates while still allowing
	// multi-value headers to be replayed correctly.
	existingKeys := make(map[string]bool, len(headers)/2)
	for i := 0; i < len(headers)-1; i += 2 {
		key := headers[i]
		if !existingKeys[key] {
			if w.Header().Get(key) != "" {
				existingKeys[key] = true
			}
		}
	}

	// Replay all headers, skipping keys that were already set by middleware
	for i := 0; i < len(headers)-1; i += 2 {
		key := headers[i]
		if existingKeys[key] {
			continue
		}
		if _, skip := skippedReplayHeaders[key]; skip {
			continue
		}
		w.Header().Add(key, headers[i+1])
	}
}

// addJitter returns a duration with random jitter between 0.5x and 1.5x the base duration.
// This helps prevent thundering herd problems when many requests wait for the same lock.
// Uses math/rand (not crypto/rand) since jitter doesn't need cryptographic randomness.
func addJitter(base time.Duration) time.Duration {
	// Random value between 0.5 and 1.5 (represents +/- 50% jitter)
	jitter := 0.5 + rand.Float64()
	return time.Duration(float64(base) * jitter)
}

// prefixReadCloser exposes buffered bytes followed by the unread remainder of
// the original body, and closes the original body once.
type prefixReadCloser struct {
	io.Reader
	io.Closer
}

// readRequestBody buffers up to maxSize bytes of the request body so it can be
// hashed. A body larger than maxSize is not truncated for the handler: the
// buffered prefix and the unread remainder are restored as one stream.
// Errors from the underlying reader, including *http.MaxBytesError from an
// inner body-size limit, are returned unchanged.
func readRequestBody(r *http.Request, maxSize int64) ([]byte, bool, error) {
	if r.Body == nil {
		r.Body = http.NoBody
		return nil, false, nil
	}
	if r.Body == http.NoBody {
		return nil, false, nil
	}

	if maxSize == 0 {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return body, false, err
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		return body, false, nil
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxSize+1))
	if err != nil {
		return body, false, err
	}

	if int64(len(body)) > maxSize {
		r.Body = &prefixReadCloser{
			Reader: io.MultiReader(bytes.NewReader(body), r.Body),
			Closer: r.Body,
		}
		return body, true, nil
	}

	// The entire body was read, so reading from a buffer is equivalent for the
	// handler and keeps the bytes available for it.
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, false, nil
}
