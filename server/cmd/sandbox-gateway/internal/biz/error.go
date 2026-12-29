package biz

import (
	stderrors "errors"
	"fmt"

	"github.com/go-kratos/kratos/v3/errors"
)

const (
	reasonTemplateNotFound   = "template_not_found"
	reasonWarmPoolNotFound   = "warm_pool_not_found"
	reasonSandboxNotFound    = "sandbox_not_found"
	reasonSandboxUnavailable = "sandbox_unavailable"
)

// Fine-grained sub_reason values attached to 503 sandbox_unavailable metadata
// (and mirrored in proxy JSON responses) without altering the top-level
// status code or reason contract.
const (
	SubReasonColdCapacityExhausted = "cold_capacity_exhausted"
	SubReasonLockTimeout           = "lock_timeout"
	SubReasonColdStorageError      = "cold_storage_error"
	SubReasonRestoreFailed         = "restore_failed"
)

var (
	errColdCapacityExhausted  = stderrors.New("gateway cold archive capacity exhausted")
	errColdStorage            = stderrors.New("cold archive storage error")
	errColdRestoreFailed      = stderrors.New("cold archive restore failed")
	errColdGenerationOverflow = stderrors.New("cold archive generation overflow")
)

// IsSandboxNotFound reports confirmed absence from Kubernetes and cold storage.
func IsSandboxNotFound(err error) bool {
	return errors.Reason(err) == reasonSandboxNotFound
}

// SandboxUnavailableSubReason returns the fine-grained sub_reason metadata
// attached to a sandbox_unavailable error, or "" if none was set.
func SandboxUnavailableSubReason(err error) string {
	if err == nil {
		return ""
	}
	se := errors.FromError(err)
	if se != nil && se.Metadata != nil {
		if sub := se.Metadata["sub_reason"]; sub != "" {
			return sub
		}
	}
	return classifyUnavailableSubReason(err)
}

func classifyUnavailableSubReason(err error) string {
	switch {
	case stderrors.Is(err, errColdCapacityExhausted):
		return SubReasonColdCapacityExhausted
	case stderrors.Is(err, errLifecycleLockTimeout):
		return SubReasonLockTimeout
	case stderrors.Is(err, errColdStorage):
		return SubReasonColdStorageError
	case stderrors.Is(err, errColdRestoreFailed):
		return SubReasonRestoreFailed
	default:
		return ""
	}
}

func errSandboxUnavailable(err error) error {
	if err == nil {
		return nil
	}
	if se := errors.FromError(err); se != nil && se.Reason == reasonSandboxUnavailable {
		return se
	}
	se := errors.ServiceUnavailable(reasonSandboxUnavailable, err.Error()).WithCause(err)
	if sub := classifyUnavailableSubReason(err); sub != "" {
		se = se.WithMetadata(map[string]string{"sub_reason": sub})
	}
	return se
}

var (
	ErrTemplateNotFound = errors.NotFound(reasonTemplateNotFound, "sandbox template not found")
	ErrWarmPoolNotFound = errors.NotFound(reasonWarmPoolNotFound, "sandbox warm pool not found")
	ErrSandboxNotFound  = func(id string) error {
		return errors.NotFound(reasonSandboxNotFound, "sandbox "+id+" not found")
	}
)

const (
	reasonSnapshotStorageNotConfigured = "snapshot_storage_not_configured"
	reasonSnapshotRefInvalid           = "snapshot_ref_invalid"
	reasonSnapshotNotFound             = "snapshot_not_found"
	reasonSnapshotSizeExceeded         = "snapshot_size_exceeded"
	reasonSnapshotBusy                 = "snapshot_busy"
	reasonSnapshotSaveFailed           = "snapshot_save_failed"
	reasonSnapshotRestoreFailed        = "snapshot_restore_failed"
	reasonSnapshotDeleteFailed         = "snapshot_delete_failed"
)

var (
	ErrSnapshotStorageNotConfigured = errors.New(501, reasonSnapshotStorageNotConfigured,
		"home snapshot storage is not configured")
	ErrSnapshotRefInvalid = func(detail string) error {
		return errors.BadRequest(reasonSnapshotRefInvalid, "invalid snapshot ref: "+detail)
	}
	ErrSnapshotNotFound = func(ref string) error {
		return errors.NotFound(reasonSnapshotNotFound, "home snapshot "+ref+" not found")
	}
	ErrSnapshotSizeExceeded = func(limit int64) error {
		return errors.New(413, reasonSnapshotSizeExceeded,
			fmt.Sprintf("home snapshot exceeds the configured limit of %d bytes", limit))
	}
	ErrSnapshotBusy = func(limit int32) error {
		return errors.New(429, reasonSnapshotBusy,
			fmt.Sprintf("gateway is already running %d snapshot operations; retry shortly", limit))
	}
	ErrSnapshotSaveFailed = func(detail string) error {
		return errors.InternalServer(reasonSnapshotSaveFailed, "home snapshot save failed: "+detail)
	}
	ErrSnapshotRestoreFailed = func(detail string) error {
		return errors.InternalServer(reasonSnapshotRestoreFailed, "home snapshot restore failed: "+detail)
	}
	ErrSnapshotDeleteFailed = func(detail string) error {
		return errors.InternalServer(reasonSnapshotDeleteFailed, "home snapshot delete failed: "+detail)
	}
)
