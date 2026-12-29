package biz

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	ArchiveBaseName = "home"
	ArchiveExt      = ".tar.zst"
	maxRefLength    = 255
)

var safeRefSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// SnapshotRef is the opaque-to-callers snapshot reference
// <tenant_id>/<agent_id>/<home_snapshot_id>.
type SnapshotRef struct {
	TenantID   string
	AgentID    string
	SnapshotID string
}

func NewSnapshotRef(tenantID, agentID, snapshotID string) (SnapshotRef, error) {
	for _, seg := range []string{tenantID, agentID, snapshotID} {
		if seg == "." || seg == ".." || !safeRefSegment.MatchString(seg) {
			return SnapshotRef{}, ErrSnapshotRefInvalid(fmt.Sprintf("segment %q is not a safe path segment", seg))
		}
	}
	ref := SnapshotRef{TenantID: tenantID, AgentID: agentID, SnapshotID: snapshotID}
	if len(ref.String()) > maxRefLength {
		return SnapshotRef{}, ErrSnapshotRefInvalid("ref exceeds 255 characters")
	}
	return ref, nil
}

func ParseSnapshotRef(s string) (SnapshotRef, error) {
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return SnapshotRef{}, ErrSnapshotRefInvalid("ref must have exactly 3 segments")
	}
	return NewSnapshotRef(parts[0], parts[1], parts[2])
}

func (r SnapshotRef) String() string {
	return r.TenantID + "/" + r.AgentID + "/" + r.SnapshotID
}

// Namespace is the per-snapshot object-key prefix; all artifacts live under it.
func (r SnapshotRef) Namespace(prefix string) string {
	return prefix + r.String() + "/"
}

func (r SnapshotRef) ArchiveKey(prefix string) string {
	return r.Namespace(prefix) + ArchiveBaseName + ArchiveExt
}
