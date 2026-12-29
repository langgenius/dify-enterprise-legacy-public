package plugincrd

import (
	"log/slog"
	"strconv"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

// Scale-to-zero is configured entirely through annotations on the DifyPlugin so
// that it requires no CRD schema change. It is strictly opt-in: a plugin without
// AnnoKeyScaleToZeroEnabled="true" is never touched by the scale-to-zero
// controller, so the feature has zero blast radius until explicitly enabled.
const (
	// AnnoKeyScaleToZeroEnabled turns scale-to-zero on for a plugin instance
	// when set to "true".
	AnnoKeyScaleToZeroEnabled = "enterprise.dify.ai/scale-to-zero-enabled"
	// AnnoKeyScaleToZeroIdleSeconds is how long the plugin may stay idle (no
	// activity-lease renewal) before it is scaled to zero. Optional; falls back
	// to DefaultScaleToZeroIdleSeconds.
	AnnoKeyScaleToZeroIdleSeconds = "enterprise.dify.ai/scale-to-zero-idle-seconds"
	// AnnoKeyScaleToZeroWakeReplicas holds the replica count snapshotted just
	// before the controller scales the plugin to zero, so waking it restores the
	// same count. Managed by the controller, not by users.
	AnnoKeyScaleToZeroWakeReplicas = "enterprise.dify.ai/scale-to-zero-wake-replicas"
)

const (
	// DefaultScaleToZeroIdleSeconds is used when the idle-seconds annotation is
	// absent or unparseable.
	DefaultScaleToZeroIdleSeconds = 300
	// DefaultWakeReplicas is the replica count restored on wake when no snapshot
	// annotation is present.
	DefaultWakeReplicas = 1
)

// ScaleToZeroPolicy is the parsed scale-to-zero configuration carried on a
// DifyPlugin's annotations.
type ScaleToZeroPolicy struct {
	Enabled     bool
	IdleSeconds int
}

// ParseScaleToZeroPolicy reads the scale-to-zero policy from a DifyPlugin's
// annotations. A nil map yields a disabled policy with default idle timeout.
func ParseScaleToZeroPolicy(annotations map[string]string) ScaleToZeroPolicy {
	p := ScaleToZeroPolicy{IdleSeconds: DefaultScaleToZeroIdleSeconds}
	if annotations == nil {
		return p
	}
	p.Enabled = annotations[AnnoKeyScaleToZeroEnabled] == "true"
	if v, err := strconv.Atoi(annotations[AnnoKeyScaleToZeroIdleSeconds]); err == nil && v > 0 {
		p.IdleSeconds = v
	}
	return p
}

// IdleTimeout returns the idle window as a duration.
func (p ScaleToZeroPolicy) IdleTimeout() time.Duration {
	return time.Duration(p.IdleSeconds) * time.Second
}

// WakeReplicas returns the replica count to restore when waking a plugin,
// reading the controller-managed snapshot annotation and falling back to
// DefaultWakeReplicas.
func WakeReplicas(annotations map[string]string) int {
	if annotations != nil {
		if v, err := strconv.Atoi(annotations[AnnoKeyScaleToZeroWakeReplicas]); err == nil && v > 0 {
			return v
		}
	}
	return DefaultWakeReplicas
}

// ApplyScaleToZeroDefault opts a freshly built DifyPlugin into scale-to-zero
// per the cluster-wide default. A negative idleSeconds is an invalid config and
// skips the default entirely rather than silently opting plugins in.
func ApplyScaleToZeroDefault(dst *plugincrdv1.DifyPlugin, enabled bool, idleSeconds int) {
	if !enabled {
		return
	}
	if idleSeconds < 0 {
		slog.Warn("invalid scale-to-zero idle seconds, skipping default scale-to-zero policy",
			"instance", dst.Name, "idle_seconds", idleSeconds)
		return
	}
	if dst.Annotations == nil {
		dst.Annotations = map[string]string{}
	}
	dst.Annotations[AnnoKeyScaleToZeroEnabled] = "true"
	if idleSeconds > 0 {
		dst.Annotations[AnnoKeyScaleToZeroIdleSeconds] = strconv.Itoa(idleSeconds)
	}
}

// ActivityLeaseName returns the name of the coordination Lease that records the
// last activity time for a plugin instance. The lease is renewed by the
// connector whenever the plugin daemon calls activate/renew, and read by the
// scale-to-zero controller to decide idleness.
func ActivityLeaseName(pluginInstanceName string) string {
	return "scale-to-zero-" + pluginInstanceName
}
