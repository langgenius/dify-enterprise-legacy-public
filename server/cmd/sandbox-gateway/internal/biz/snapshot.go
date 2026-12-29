package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
)

const inactivityTouchInterval = 60 * time.Second

type HomeSnapshotUsecase struct {
	cfg     *conf.Server_HomeSnapshot
	store   oss.OSS
	runtime sandboxruntime.Client
	pods    sandboxpod.Resolver
	sem     chan struct{}
	logger  *slog.Logger
}

func NewHomeSnapshotUsecase(
	c *conf.Server,
	store oss.OSS,
	runtime sandboxruntime.Client,
	pods sandboxpod.Resolver,
	logger *slog.Logger,
) *HomeSnapshotUsecase {
	cfg := c.SandboxGateway.HomeSnapshot
	concurrency := int(cfg.GetMaxConcurrent())
	if concurrency < 1 {
		concurrency = 1
	}
	return &HomeSnapshotUsecase{
		cfg:     cfg,
		store:   store,
		runtime: runtime,
		pods:    pods,
		sem:     make(chan struct{}, concurrency),
		logger:  logger,
	}
}

func (uc *HomeSnapshotUsecase) Enabled() bool {
	return uc.cfg.GetEnabled() && uc.store != nil
}

func (uc *HomeSnapshotUsecase) gate() error {
	if !uc.Enabled() {
		return ErrSnapshotStorageNotConfigured
	}
	return nil
}

func (uc *HomeSnapshotUsecase) Save(ctx context.Context, sandboxID string, ref SnapshotRef) (string, error) {
	if err := uc.gate(); err != nil {
		return "", err
	}
	if !uc.acquire() {
		return "", ErrSnapshotBusy(uc.cfg.GetMaxConcurrent())
	}
	defer uc.release()
	pod, err := uc.pods.EnsureAwake(ctx, sandboxID)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, uc.cfg.GetSnapshotTimeout().AsDuration())
	defer cancel()
	if pod.KeepAlive != nil {
		defer pod.KeepAlive(ctx, inactivityTouchInterval)()
	}
	res, err := uc.runtime.SaveSnapshot(ctx, pod.Host)
	if err != nil {
		return "", uc.mapRuntimeErr(err, sandboxID, ErrSnapshotSaveFailed)
	}

	key := ref.ArchiveKey(uc.cfg.GetKeyPrefix())
	if err := uc.store.Save(key, res.Archive); err != nil {
		return "", ErrSnapshotSaveFailed(err.Error())
	}
	uc.logger.Info("home snapshot saved",
		"sandbox_id", sandboxID, "snapshot_ref", ref.String(),
		"bytes", res.Bytes, "sha256", res.SHA256)
	return ref.String(), nil
}

// ResolveArchive finds the snapshot's archive key.
// Called BEFORE claim creation so a missing snapshot fails fast.
func (uc *HomeSnapshotUsecase) ResolveArchive(ref SnapshotRef) (string, error) {
	if err := uc.gate(); err != nil {
		return "", err
	}
	key := ref.ArchiveKey(uc.cfg.GetKeyPrefix())
	ok, err := uc.store.Exists(key)
	if err != nil {
		return "", ErrSnapshotRestoreFailed(err.Error())
	}
	if !ok {
		return "", ErrSnapshotNotFound(ref.String())
	}
	return key, nil
}

func (uc *HomeSnapshotUsecase) Restore(ctx context.Context, sandboxID, key string) error {
	if err := uc.gate(); err != nil {
		return err
	}
	if !uc.acquire() {
		return ErrSnapshotBusy(uc.cfg.GetMaxConcurrent())
	}
	defer uc.release()
	pod, err := uc.pods.EnsureAwake(ctx, sandboxID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, uc.cfg.GetSnapshotTimeout().AsDuration())
	defer cancel()
	if pod.KeepAlive != nil {
		defer pod.KeepAlive(ctx, inactivityTouchInterval)()
	}
	data, err := uc.store.Load(key)
	if err != nil {
		return ErrSnapshotRestoreFailed(err.Error())
	}
	res, err := uc.runtime.RestoreSnapshot(ctx, pod.Host, bytes.NewReader(data))
	if err != nil {
		return uc.mapRuntimeErr(err, sandboxID, ErrSnapshotRestoreFailed)
	}
	uc.logger.Info("home snapshot restored", "sandbox_id", sandboxID, "key", key,
		"entries", res.Entries, "bytes_written", res.BytesWritten)
	return nil
}

// Delete removes every artifact under the ref's namespace. Idempotent.
func (uc *HomeSnapshotUsecase) Delete(ctx context.Context, rawRef string) error {
	if err := uc.gate(); err != nil {
		return err
	}
	ref, err := ParseSnapshotRef(rawRef)
	if err != nil {
		return err
	}
	namespace := ref.Namespace(uc.cfg.GetKeyPrefix())
	paths, err := uc.store.List(namespace)
	if err != nil {
		return ErrSnapshotDeleteFailed(err.Error())
	}
	for _, p := range paths {
		if p.IsDir {
			continue
		}
		if err := uc.store.Delete(namespace + p.Path); err != nil {
			return ErrSnapshotDeleteFailed(fmt.Sprintf("artifact %s: %v", p.Path, err))
		}
	}
	uc.logger.Info("home snapshot deleted", "snapshot_ref", ref.String(), "artifacts", len(paths))
	return nil
}

func (uc *HomeSnapshotUsecase) acquire() bool {
	select {
	case uc.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (uc *HomeSnapshotUsecase) release() { <-uc.sem }

func (uc *HomeSnapshotUsecase) mapRuntimeErr(err error, sandboxID string, opFailed func(string) error) error {
	detail := err.Error()
	var re *sandboxruntime.Error
	if errors.As(err, &re) {
		detail = re.Detail()
	}
	switch {
	case errors.Is(err, sandboxruntime.ErrSizeExceeded):
		return ErrSnapshotSizeExceeded(uc.cfg.GetMaxSizeBytes())
	case errors.Is(err, sandboxruntime.ErrUnreachable):
		return ErrSandboxNotFound(sandboxID)
	default:
		return opFailed(detail)
	}
}
