package biz

import sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

const (
	sandboxIDLabel         = "sandbox.dify.ai/sandbox-id"
	templateAnnotation     = "sandbox.dify.ai/template"
	initializingAnnotation = "sandbox.dify.ai/initializing"
	tenantIDAnnotation     = "sandbox.dify.ai/tenant-id"
	sandboxIDIndex         = "bySandboxID"
)

// SandboxInfo is the domain view of a SandboxClaim or suspended cold archive.
type SandboxInfo struct {
	ID          string
	Status      string
	SandboxName string
	WarmPool    string
	PodIPs      []string
	TenantID    string
	Template    string
}

// Sandbox status values surfaced to callers.
const (
	StatusPending    = "Pending"
	StatusRunning    = "Running"
	StatusTerminated = "Terminated"
	StatusSuspended  = "Suspended"
)

func newSandboxInfo(claim *sandboxv1beta1.SandboxClaim) *SandboxInfo {
	return &SandboxInfo{
		ID:          logicalSandboxID(claim),
		SandboxName: claim.Status.SandboxStatus.Name,
		WarmPool:    claim.Spec.WarmPoolRef.Name,
		PodIPs:      claim.Status.SandboxStatus.PodIPs,
		Status:      deriveStatus(claim),
		TenantID:    claim.Annotations[tenantIDAnnotation],
		Template:    claim.Annotations[templateAnnotation],
	}
}

func logicalSandboxID(claim *sandboxv1beta1.SandboxClaim) string {
	if id := claim.Labels[sandboxIDLabel]; id != "" {
		return id
	}
	return claim.Name
}

func isPublishedClaim(claim *sandboxv1beta1.SandboxClaim) bool {
	return claim != nil && claim.DeletionTimestamp == nil && !isClaimExpired(claim) &&
		claim.Annotations[initializingAnnotation] == ""
}

func isStagingClaim(claim *sandboxv1beta1.SandboxClaim) bool {
	return claim != nil && claim.DeletionTimestamp == nil && !isClaimExpired(claim) &&
		claim.Annotations[initializingAnnotation] != ""
}

// deriveStatus maps SandboxClaim conditions to a coarse-grained status.
func deriveStatus(claim *sandboxv1beta1.SandboxClaim) string {
	if claim.DeletionTimestamp != nil {
		return StatusTerminated
	}
	if isClaimReady(claim) {
		return StatusRunning
	}
	return StatusPending
}
