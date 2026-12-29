package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/stretchr/testify/require"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/objstore"
)

func TestColdArchiveStreamsPartsInOrder(t *testing.T) {
	const sandboxID = "sbx-0123456789abcdef"
	root := t.TempDir()
	ctx := t.Context()
	store, err := objstore.Load(&common.ObjectStorage{
		Type: oss.OSS_TYPE_LOCAL, Local: &common.ObjectStorage_Local{Path: root},
	})
	require.NoError(t, err)
	cold := &coldStore{storage: store, keyPrefix: "cold/"}

	attempt := coldAttempt{generation: 2, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	require.NoError(t, cold.ReserveAttempt(ctx, sandboxID, attempt))
	writer, err := cold.NewChunkWriter(ctx, sandboxID, attempt)
	require.NoError(t, err)
	hasher := sha256.New()
	firstPart := make([]byte, coldPartSize)
	for i := range firstPart {
		firstPart[i] = byte(i ^ (i >> 8) ^ (i >> 16))
	}
	stream := io.MultiReader(bytes.NewReader(firstPart), strings.NewReader("end"))
	n, err := io.Copy(io.MultiWriter(writer, hasher), stream)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	manifest := &ColdManifest{
		Version: coldManifestVersion, Template: "default", Generation: 2, Attempt: attempt.token,
		Parts: writer.parts, TotalBytes: n, SHA256: hex.EncodeToString(hasher.Sum(nil)), SuspendedAt: time.Now(),
	}
	require.Equal(t, []string{
		"gen-2-ABCDEFGHIJKLMNOPQRSTUVWXYZ/part-0000.zst",
		"gen-2-ABCDEFGHIJKLMNOPQRSTUVWXYZ/part-0001.zst",
	}, manifest.Parts)
	require.NoError(t, cold.WriteManifest(ctx, sandboxID, manifest))

	saved, exists, err := cold.ReadManifest(ctx, sandboxID)
	require.NoError(t, err)
	require.True(t, exists)
	reader, err := cold.NewChunkReader(ctx, sandboxID, saved)
	require.NoError(t, err)
	received := sha256.New()
	n, err = io.Copy(received, reader)
	require.NoError(t, err)
	require.Equal(t, int64(coldPartSize+3), n)
	require.Equal(t, manifest.SHA256, hex.EncodeToString(received.Sum(nil)))

	require.NoError(t, cold.DeletePrefix(ctx, sandboxID))
	deleted, err := store.List(cold.sandboxPrefix(sandboxID))
	require.NoError(t, err)
	require.Empty(t, deleted)
}

// listingTestStore forces the generic List/Delete cleanup path instead of a
// backend-specific fast path.
type listingTestStore struct{ oss.OSS }

func (listingTestStore) Type() string { return "test" }

func TestColdDeleteUsesListAndKeepsNeighbor(t *testing.T) {
	const sandboxID, neighborID = "sbx-0123456789abcdef", "sbx-neighbor"
	ctx := t.Context()
	cold := &coldStore{storage: listingTestStore{newLifecycleObjectStore(t)}, keyPrefix: "cold/"}
	prefix := cold.sandboxPrefix(sandboxID)
	previous := coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	current := coldAttempt{generation: 2, token: "ZYXWVUTSRQPONMLKJIHGFEDCBA"}
	seed := func(attempt coldAttempt) []string {
		var keys []string
		for _, relative := range []string{attempt.reservationKey(), attempt.manifestKey(), attempt.partName(0)} {
			require.NoError(t, cold.storage.Save(prefix+relative, []byte("content")))
			keys = append(keys, prefix+relative)
		}
		return keys
	}
	previousKeys := seed(previous)
	currentKeys := seed(current)
	neighborKey := cold.sandboxPrefix(neighborID) + "gen-1/part-0000.zst"
	require.NoError(t, cold.storage.Save(neighborKey, []byte("neighbor")))

	require.NoError(t, cold.DeleteAttempt(ctx, sandboxID, previous))
	for _, key := range previousKeys {
		_, err := cold.storage.Load(key)
		require.ErrorIs(t, err, os.ErrNotExist, "superseded attempt object %s", key)
	}
	for _, key := range currentKeys {
		_, err := cold.storage.Load(key)
		require.NoError(t, err, "current attempt object %s", key)
	}

	require.NoError(t, cold.DeletePrefix(ctx, sandboxID))
	for _, key := range currentKeys {
		_, err := cold.storage.Load(key)
		require.ErrorIs(t, err, os.ErrNotExist, "leftover object %s", key)
	}
	data, err := cold.storage.Load(neighborKey)
	require.NoError(t, err)
	require.Equal(t, "neighbor", string(data))
}

func TestColdStorePropagatesStorageErrors(t *testing.T) {
	const sandboxID = "sbx-0123456789abcdef"
	ctx := t.Context()
	store := newLifecycleObjectStore(t)
	cold := &coldStore{
		keyPrefix: "cold/",
		storage: interceptedOSS{OSS: store, load: func(string) ([]byte, error) {
			return nil, errors.New("storage unavailable")
		}},
	}
	manifest, exists, err := cold.ReadManifest(ctx, sandboxID)
	require.ErrorContains(t, err, "storage unavailable")
	require.ErrorIs(t, err, errColdStorage)
	require.Nil(t, manifest)
	require.False(t, exists)

	attempt := coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	cold.storage = interceptedOSS{OSS: store, remove: func(string) error {
		return errors.New("delete failed")
	}}
	require.ErrorContains(t, cold.DeleteAttempt(ctx, sandboxID, attempt), "delete failed")
}

type blockingColdOSS struct {
	oss.OSS
	release <-chan struct{}
	entered chan struct{}
}

func (b blockingColdOSS) Save(string, []byte) error {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	return nil
}

func (b blockingColdOSS) Load(string) ([]byte, error) {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	return nil, os.ErrNotExist
}

func (b blockingColdOSS) List(string) ([]oss.OSSPath, error) {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	return nil, nil
}

func TestColdStoreHonorsContextCancellationAndSemaphoreBound(t *testing.T) {
	const sandboxID = "sbx-0123456789abcdef"
	release := make(chan struct{})
	defer close(release)
	entered := make(chan struct{}, 4)

	cold := &coldStore{
		keyPrefix: "cold/",
		storage: blockingColdOSS{
			OSS:     newLifecycleObjectStore(t),
			release: release,
			entered: entered,
		},
		ioSem: make(chan struct{}, 1),
	}

	// First call enters the blocking OSS Save and unblocks promptly on context timeout.
	ctx1, cancel1 := context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer cancel1()
	started := time.Now()
	err := cold.ReserveAttempt(ctx1, sandboxID, coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, errColdStorage)
	require.Less(t, time.Since(started), time.Second, "caller must not wait for hung OSS SDK")

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("blocking OSS call was not started")
	}

	// While the 1-slot semaphore is occupied by the still-blocked goroutine,
	// a second call waits on the semaphore and cancels cleanly without spawning another OSS call.
	ctx2, cancel2 := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel2()
	_, _, err = cold.ReadManifest(ctx2, sandboxID)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, errColdStorage)

	select {
	case <-entered:
		t.Fatal("semaphore should have prevented spawning a second concurrent OSS call")
	default:
	}
}
