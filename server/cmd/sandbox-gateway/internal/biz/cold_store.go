package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/langgenius/dify-cloud-kit/oss"

	"github.com/langgenius/dify-enterprise/pkg/objstore"
)

const (
	coldPartSize           = 16 << 20
	coldManifestName       = "manifest.json"
	coldManifestVersion    = 1
	coldAttemptsDir        = "attempts/"
	minColdStoreIORequests = 32
)

// ColdManifest publishes a complete generation of the compressed state stream.
// Part names are relative to the logical sandbox's prefix.
// Version stays 1; TenantID and ExpiresAt are omitempty for compatibility with
// existing archives written before those fields were introduced.
type ColdManifest struct {
	Version     int        `json:"version"`
	Template    string     `json:"template"`
	TenantID    string     `json:"tenant_id,omitempty"`
	Generation  int64      `json:"generation"`
	Attempt     string     `json:"attempt,omitempty"`
	Parts       []string   `json:"parts"`
	TotalBytes  int64      `json:"total_bytes"`
	SHA256      string     `json:"sha256"`
	SuspendedAt time.Time  `json:"suspended_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

func (m *ColdManifest) validate() error {
	if m.Version != coldManifestVersion || m.Template == "" || m.Generation < 1 || m.TotalBytes < 1 ||
		(m.Attempt != "" && !validColdAttemptToken(m.Attempt)) {
		return fmt.Errorf("%w: invalid cold manifest metadata", errColdRestoreFailed)
	}
	if _, err := hex.DecodeString(m.SHA256); err != nil || len(m.SHA256) != 64 {
		return fmt.Errorf("%w: invalid cold manifest checksum", errColdRestoreFailed)
	}
	if int64(len(m.Parts)) != (m.TotalBytes-1)/coldPartSize+1 {
		return fmt.Errorf("%w: invalid cold manifest part count", errColdRestoreFailed)
	}
	for i, name := range m.Parts {
		if name != m.attempt().partName(i) {
			return fmt.Errorf("%w: invalid cold manifest part %q", errColdRestoreFailed, name)
		}
	}
	return nil
}

// A configured store can start without a client when suspension is disabled.
// Only a successful initialization is cached.
//
// Because dify-cloud-kit/oss.OSS does not accept context.Context, coldStore
// bounds all Save/Load/List/Delete calls through an internal semaphore and
// goroutine wrapper so caller deadlines and cancellations take effect
// immediately without blocking lifecycle locks or unboundedly spawning SDK
// goroutines.
type coldStore struct {
	keyPrefix string
	open      func() (oss.OSS, error)
	mu        sync.Mutex
	storage   oss.OSS
	init      *coldStoreInit
	ioSem     chan struct{}
}

type coldStoreInit struct {
	done    chan struct{}
	storage oss.OSS
	err     error
}

func (s *coldStore) semaphore() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ioSem == nil {
		s.ioSem = make(chan struct{}, minColdStoreIORequests)
	}
	return s.ioSem
}

func callColdIO[T any](ctx context.Context, sem chan struct{}, fn func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}

	type result struct {
		val T
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-sem }()
		val, err := fn()
		done <- result{val: val, err: err}
	}()

	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case res := <-done:
		return res.val, res.err
	}
}

func (s *coldStore) saveObject(ctx context.Context, storage oss.OSS, key string, data []byte) error {
	_, err := callColdIO(ctx, s.semaphore(), func() (struct{}, error) {
		return struct{}{}, storage.Save(key, data)
	})
	if err != nil {
		return fmt.Errorf("%w: %w", errColdStorage, err)
	}
	return nil
}

func (s *coldStore) loadObject(ctx context.Context, storage oss.OSS, key string) ([]byte, error) {
	data, err := callColdIO(ctx, s.semaphore(), func() ([]byte, error) {
		return storage.Load(key)
	})
	if err != nil {
		if objstore.IsObjectMissing(err) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", errColdStorage, err)
	}
	return data, nil
}

func (s *coldStore) listObjects(ctx context.Context, storage oss.OSS, prefix string) ([]oss.OSSPath, error) {
	paths, err := callColdIO(ctx, s.semaphore(), func() ([]oss.OSSPath, error) {
		return storage.List(prefix)
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errColdStorage, err)
	}
	return paths, nil
}

func (s *coldStore) deleteObject(ctx context.Context, storage oss.OSS, key string) error {
	_, err := callColdIO(ctx, s.semaphore(), func() (struct{}, error) {
		return struct{}{}, storage.Delete(key)
	})
	if err == nil || objstore.IsObjectMissing(err) {
		return nil
	}
	return fmt.Errorf("%w: %w", errColdStorage, err)
}

func (s *coldStore) ensureStorage(ctx context.Context) (oss.OSS, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", errColdStorage, err)
	}
	s.mu.Lock()
	if storage := s.storage; storage != nil {
		s.mu.Unlock()
		return storage, nil
	}
	if s.init == nil {
		s.init = &coldStoreInit{done: make(chan struct{})}
		go s.initializeStorage(s.init)
	}
	attempt := s.init
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errColdStorage, ctx.Err())
	case <-attempt.done:
		if attempt.err != nil {
			return nil, fmt.Errorf("%w: %w", errColdStorage, attempt.err)
		}
		return attempt.storage, nil
	}
}

func (s *coldStore) initializeStorage(attempt *coldStoreInit) {
	// Initialization is shared. Each waiter enforces its own request deadline.
	storage, err := s.open()
	if err != nil {
		attempt.err = fmt.Errorf("workspace cold storage: %w", err)
	}
	attempt.storage = storage
	s.mu.Lock()
	if err == nil {
		s.storage = storage
	}
	s.init = nil
	s.mu.Unlock()
	close(attempt.done)
}

func (s *coldStore) sandboxPrefix(id string) string { return s.keyPrefix + id + "/" }

type coldAttempt struct {
	generation int64
	token      string
}

func (m *ColdManifest) attempt() coldAttempt {
	return coldAttempt{generation: m.Generation, token: m.Attempt}
}

func (a coldAttempt) name() string {
	base := fmt.Sprintf("gen-%d", a.generation)
	if a.token != "" {
		return base + "-" + a.token
	}
	return base
}

func (a coldAttempt) partName(index int) string {
	return fmt.Sprintf("%s/part-%04d.zst", a.name(), index)
}

func (a coldAttempt) manifestKey() string {
	if a.token == "" {
		return coldManifestName
	}
	return coldAttemptsDir + a.name() + ".json"
}

func (a coldAttempt) reservationKey() string { return coldAttemptsDir + a.name() + ".reserved" }

func validColdAttemptToken(token string) bool {
	return len(token) == 26 && strings.Trim(token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func parseColdReservation(name string) (coldAttempt, bool) {
	stem, reserved := strings.CutSuffix(name, ".reserved")
	if !reserved {
		return coldAttempt{}, false
	}
	return parseColdAttemptName(stem)
}

func parseColdAttemptName(name string) (coldAttempt, bool) {
	stem, prefixed := strings.CutPrefix(name, "gen-")
	number, token, found := strings.Cut(stem, "-")
	if !prefixed || !found || !validColdAttemptToken(token) {
		return coldAttempt{}, false
	}
	generation, err := strconv.ParseInt(number, 10, 64)
	attempt := coldAttempt{generation: generation, token: token}
	return attempt, err == nil && generation > 0 && attempt.name() == name
}

// ReserveAttempt records the generation before any part or manifest can be
// written. A manifest is visible only alongside its own reservation. Delete
// removes the reservation, fencing even a Put that finishes after lease loss.
func (s *coldStore) ReserveAttempt(ctx context.Context, sandboxID string, attempt coldAttempt) error {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return err
	}
	return s.saveObject(ctx, storage, s.sandboxPrefix(sandboxID)+attempt.reservationKey(), []byte("1"))
}

func (s *coldStore) ReadManifest(ctx context.Context, sandboxID string) (*ColdManifest, bool, error) {
	manifest, _, err := s.readArchiveIndex(ctx, sandboxID)
	return manifest, manifest != nil, err
}

// readArchiveIndex returns the newest complete attempt and the greatest
// reserved generation. Reserving from that high-water mark makes a subsequent
// writer outrank any already-dispatched manifest Put from an expired holder.
func (s *coldStore) readArchiveIndex(ctx context.Context, sandboxID string) (*ColdManifest, int64, error) {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return nil, 0, err
	}
	prefix := s.sandboxPrefix(sandboxID)
	objects, err := s.listObjects(ctx, storage, prefix+coldAttemptsDir)
	if err != nil {
		return nil, 0, err
	}
	files := make(map[string]struct{}, len(objects))
	for _, object := range objects {
		if !object.IsDir {
			files[object.Path] = struct{}{}
		}
	}
	var latest coldAttempt
	var generation int64
	for name := range files {
		attempt, ok := parseColdReservation(name)
		if !ok {
			continue
		}
		generation = max(generation, attempt.generation)
		if _, complete := files[attempt.name()+".json"]; complete &&
			(attempt.generation > latest.generation || (attempt.generation == latest.generation && attempt.token > latest.token)) {
			latest = attempt
		}
	}
	manifest, err := s.loadColdManifest(ctx, storage, prefix+latest.manifestKey())
	if err != nil {
		return nil, 0, err
	}
	if latest.token != "" {
		if manifest == nil {
			return nil, 0, fmt.Errorf("%w: cold manifest disappeared during lookup", errColdStorage)
		}
		if manifest.attempt() != latest {
			return nil, 0, fmt.Errorf("%w: cold manifest does not match its reservation", errColdRestoreFailed)
		}
	} else if manifest != nil {
		if manifest.Attempt != "" {
			return nil, 0, fmt.Errorf("%w: unexpected attempt in legacy cold manifest", errColdRestoreFailed)
		}
		generation = max(generation, manifest.Generation)
	}
	return manifest, generation, nil
}

func (s *coldStore) loadColdManifest(ctx context.Context, storage oss.OSS, key string) (*ColdManifest, error) {
	data, err := s.loadObject(ctx, storage, key)
	if objstore.IsObjectMissing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var manifest ColdManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%w: decode cold manifest: %w", errColdRestoreFailed, err)
	}
	if err := manifest.validate(); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func (s *coldStore) WriteManifest(ctx context.Context, sandboxID string, manifest *ColdManifest) error {
	if err := manifest.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	key := s.sandboxPrefix(sandboxID) + manifest.attempt().manifestKey()
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return err
	}
	return s.saveObject(ctx, storage, key, data)
}

func (s *coldStore) NewChunkWriter(ctx context.Context, sandboxID string, attempt coldAttempt) (*chunkedOSSWriter, error) {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return nil, err
	}
	return &chunkedOSSWriter{
		ctx: ctx, store: s, storage: storage, prefix: s.sandboxPrefix(sandboxID), attempt: attempt,
		buffer: make([]byte, 0, coldPartSize),
	}, nil
}

type chunkedOSSWriter struct {
	ctx     context.Context
	store   *coldStore
	storage oss.OSS
	prefix  string
	attempt coldAttempt
	buffer  []byte
	parts   []string
	errMu   sync.Mutex
	err     error
}

func (w *chunkedOSSWriter) recordErr(err error) error {
	if err == nil {
		return nil
	}
	w.errMu.Lock()
	if w.err == nil {
		w.err = err
	}
	w.errMu.Unlock()
	return err
}

// Err returns the first storage or context error encountered while streaming
// archive parts, preserving error classification across runtime HTTP adapters.
func (w *chunkedOSSWriter) Err() error {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	return w.err
}

func (w *chunkedOSSWriter) Write(p []byte) (int, error) {
	written := 0
	for written < len(p) {
		n := min(len(p)-written, coldPartSize-len(w.buffer))
		w.buffer = append(w.buffer, p[written:written+n]...)
		written += n
		if len(w.buffer) == coldPartSize {
			if err := w.flush(); err != nil {
				return written, err
			}
		}
	}
	return written, nil
}

func (w *chunkedOSSWriter) Close() error {
	if len(w.buffer) == 0 {
		return nil
	}
	return w.flush()
}

func (w *chunkedOSSWriter) flush() error {
	if err := w.ctx.Err(); err != nil {
		return w.recordErr(err)
	}
	name := w.attempt.partName(len(w.parts))
	if err := w.store.saveObject(w.ctx, w.storage, w.prefix+name, w.buffer); err != nil {
		return w.recordErr(fmt.Errorf("save cold archive part %s: %w", name, err))
	}
	w.parts = append(w.parts, name)
	w.buffer = w.buffer[:0]
	return nil
}

func (s *coldStore) NewChunkReader(ctx context.Context, sandboxID string, manifest *ColdManifest) (*chunkedOSSReader, error) {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return nil, err
	}
	return &chunkedOSSReader{
		ctx: ctx, store: s, storage: storage, prefix: s.sandboxPrefix(sandboxID),
		parts: manifest.Parts, remaining: manifest.TotalBytes,
		hasher: sha256.New(), checksum: manifest.SHA256,
	}, nil
}

type chunkedOSSReader struct {
	ctx       context.Context
	store     *coldStore
	storage   oss.OSS
	prefix    string
	parts     []string
	buffer    []byte
	remaining int64
	hasher    hash.Hash
	checksum  string
	verified  atomic.Bool
	errMu     sync.Mutex
	err       error
}

func (r *chunkedOSSReader) recordErr(err error) error {
	if err == nil {
		return nil
	}
	r.errMu.Lock()
	if r.err == nil {
		r.err = err
	}
	r.errMu.Unlock()
	return err
}

// Err returns the first storage or integrity error encountered while streaming
// archive parts, preserving error classification across http.Client / runtime adapters.
func (r *chunkedOSSReader) Err() error {
	r.errMu.Lock()
	defer r.errMu.Unlock()
	return r.err
}

func (r *chunkedOSSReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, r.recordErr(err)
	}
	if len(r.buffer) == 0 {
		if len(r.parts) == 0 {
			if r.remaining != 0 || hex.EncodeToString(r.hasher.Sum(nil)) != r.checksum {
				return 0, r.recordErr(fmt.Errorf("%w: cold archive stream failed integrity verification", errColdRestoreFailed))
			}
			r.verified.Store(true)
			return 0, io.EOF
		}
		r.buffer = nil
		part := r.parts[0]
		data, err := r.store.loadObject(r.ctx, r.storage, r.prefix+part)
		if err != nil {
			if objstore.IsObjectMissing(err) {
				return 0, r.recordErr(fmt.Errorf("%w: load cold archive part %s: %w", errColdStorage, part, err))
			}
			return 0, r.recordErr(fmt.Errorf("load cold archive part %s: %w", part, err))
		}
		if int64(len(data)) != min(r.remaining, coldPartSize) {
			return 0, r.recordErr(fmt.Errorf("%w: incorrect length for cold archive part %s", errColdRestoreFailed, part))
		}
		r.remaining -= int64(len(data))
		r.buffer, r.parts = data, r.parts[1:]
	}
	n := copy(p, r.buffer)
	_, _ = r.hasher.Write(p[:n])
	r.buffer = r.buffer[n:]
	return n, nil
}

func (s *coldStore) DeletePrefix(ctx context.Context, sandboxID string) error {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return err
	}
	prefix := s.sandboxPrefix(sandboxID)
	// Unpublish the manifest before deleting any referenced parts. A retry
	// can still discover and collect the leftover parts by prefix.
	if err := s.deleteColdObject(ctx, storage, prefix+coldManifestName); err != nil {
		return err
	}
	if err := s.deleteColdPrefix(ctx, storage, prefix+coldAttemptsDir); err != nil {
		return err
	}
	return s.deleteColdPrefix(ctx, storage, prefix)
}

func (s *coldStore) DeleteAttempt(ctx context.Context, sandboxID string, attempt coldAttempt) error {
	storage, err := s.ensureStorage(ctx)
	if err != nil {
		return err
	}
	prefix := s.sandboxPrefix(sandboxID)
	if attempt.token != "" {
		if err := s.deleteColdObject(ctx, storage, prefix+attempt.reservationKey()); err != nil {
			return err
		}
	}
	if err := s.deleteColdObject(ctx, storage, prefix+attempt.manifestKey()); err != nil {
		return err
	}
	return s.deleteColdPrefix(ctx, storage, prefix+attempt.name()+"/")
}

func (s *coldStore) deleteColdObject(ctx context.Context, storage oss.OSS, key string) error {
	if err := s.deleteObject(ctx, storage, key); err != nil {
		return fmt.Errorf("delete cold archive object %s: %w", key, err)
	}
	return nil
}

func (s *coldStore) deleteColdPrefix(ctx context.Context, storage oss.OSS, prefix string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if storage.Type() == oss.OSS_TYPE_LOCAL {
		// Local storage deletes directories recursively.
		return s.deleteObject(ctx, storage, prefix)
	}
	paths, err := s.listObjects(ctx, storage, prefix)
	if err != nil {
		return err
	}
	cos := storage.Type() == oss.OSS_TYPE_TENCENT_COS
	for _, object := range paths {
		if object.IsDir {
			// COS returns absolute directory names. Re-list each generation
			// because its implementation silently drops nested List errors.
			if cos && strings.HasPrefix(object.Path, prefix) && object.Path != prefix {
				if err := s.deleteColdPrefix(ctx, storage, object.Path); err != nil {
					return err
				}
			}
		} else if !cos || !strings.Contains(object.Path, "/") {
			if err := s.deleteColdObject(ctx, storage, prefix+object.Path); err != nil {
				return err
			}
		}
	}
	return nil
}
