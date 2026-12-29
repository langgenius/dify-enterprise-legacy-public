package apprunner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDSLStoreWriteAndRemove(t *testing.T) {
	store := newDSLStore(t.TempDir())

	path, err := store.Write("revision-1", []byte("kind: app\n"))
	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "kind: app\n", string(content))

	require.NoError(t, store.Remove("revision-1"))
	require.NoFileExists(t, path)
}

func TestDSLStoreRejectsInvalidKeys(t *testing.T) {
	store := newDSLStore(t.TempDir())

	for _, key := range []string{"", "../revision", ".hidden", " revision", "revision "} {
		_, err := store.Write(key, nil)
		require.ErrorIs(t, err, errInvalidDSLKey, "key %q", key)
	}
}

func TestDSLStoreSweepRemovesOnlyStaleEntries(t *testing.T) {
	dir := t.TempDir()
	store := newDSLStore(dir)
	_, err := store.Write("keep", nil)
	require.NoError(t, err)
	_, err = store.Write("stale", nil)
	require.NoError(t, err)
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "stale"), old, old))

	require.NoError(t, store.Sweep(map[string]struct{}{"keep": {}}, time.Minute))

	require.DirExists(t, filepath.Join(dir, "keep"))
	require.NoDirExists(t, filepath.Join(dir, "stale"))
}
