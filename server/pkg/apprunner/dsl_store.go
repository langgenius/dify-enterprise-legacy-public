package apprunner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	errInvalidDSLKey  = errors.New("invalid DSL key")
	errDSLWriteFailed = errors.New("write DSL")
)

// Workers re-read the DSL file when replaying LOAD after a restart, so an entry
// must live as long as its revision stays loaded.
type dslStore struct {
	dir string
	mu  sync.Mutex
}

func newDSLStore(dir string) *dslStore {
	return &dslStore{dir: dir}
}

func (s *dslStore) Write(revisionID string, dsl []byte) (string, error) {
	return s.write(revisionID, "main.yaml", dsl)
}

// WriteTemplate materializes one of the workflows a revision's tool nodes call,
// beside the root DSL so that unloading the revision takes them all with it.
func (s *dslStore) WriteTemplate(revisionID, templateID string, dsl []byte) (string, error) {
	if !validDSLKey(templateID) {
		return "", errInvalidDSLKey
	}
	return s.write(revisionID, filepath.Join("templates", templateID+".yaml"), dsl)
}

func (s *dslStore) write(revisionID, name string, dsl []byte) (string, error) {
	if !validDSLKey(revisionID) {
		return "", errInvalidDSLKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dir, revisionID, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("%w: %w", errDSLWriteFailed, err)
	}
	if err := writeDSLFile(path, dsl); err != nil {
		return "", fmt.Errorf("%w: %w", errDSLWriteFailed, err)
	}
	return path, nil
}

func (s *dslStore) Remove(revisionID string) error {
	if !validDSLKey(revisionID) {
		return errInvalidDSLKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(filepath.Join(s.dir, revisionID)); err != nil {
		return fmt.Errorf("remove DSL %q: %w", revisionID, err)
	}
	return nil
}

func (s *dslStore) Sweep(keep map[string]struct{}, grace time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read DSL store: %w", err)
	}
	cutoff := time.Now().Add(-grace)
	for _, entry := range entries {
		if _, ok := keep[entry.Name()]; ok {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.dir, entry.Name())); err != nil {
			return fmt.Errorf("remove stale DSL %q: %w", entry.Name(), err)
		}
	}
	return nil
}

func validDSLKey(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || strings.HasPrefix(value, ".") {
		return false
	}
	if strings.ContainsAny(value, `/\`) {
		return false
	}
	return filepath.Base(value) == value
}

func writeDSLFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
