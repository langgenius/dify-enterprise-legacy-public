package dr

import (
	"encoding/json"

	corev1 "k8s.io/api/core/v1"
)

// Resource JSON key constants shared between encode and decode paths.
const (
	ResourceKeyCPURequest    = "cpu_request"
	ResourceKeyCPULimit      = "cpu_limit"
	ResourceKeyMemoryRequest = "memory_request"
	ResourceKeyMemoryLimit   = "memory_limit"
)

// EncodeEnvJSON converts a K8s EnvVar slice to the JSON map format used by
// desired_config.env_json: {"KEY":"VALUE",...}. Go's encoding/json marshals
// map keys in sorted order (since Go 1.12), ensuring deterministic output.
// Returns "{}" for empty input.
func EncodeEnvJSON(envs []corev1.EnvVar) string {
	if len(envs) == 0 {
		return "{}"
	}
	m := make(map[string]string, len(envs))
	for _, e := range envs {
		m[e.Name] = e.Value
	}
	data, _ := json.Marshal(m)
	return string(data)
}

// EncodeResourceJSON converts K8s ResourceRequirements to the JSON map format
// used by desired_config.resource_json: {"cpu_request":"100m",...}.
// Returns "{}" for empty input.
func EncodeResourceJSON(res corev1.ResourceRequirements) string {
	m := make(map[string]string)

	if q, ok := res.Requests[corev1.ResourceCPU]; ok {
		m[ResourceKeyCPURequest] = q.String()
	}
	if q, ok := res.Limits[corev1.ResourceCPU]; ok {
		m[ResourceKeyCPULimit] = q.String()
	}
	if q, ok := res.Requests[corev1.ResourceMemory]; ok {
		m[ResourceKeyMemoryRequest] = q.String()
	}
	if q, ok := res.Limits[corev1.ResourceMemory]; ok {
		m[ResourceKeyMemoryLimit] = q.String()
	}

	if len(m) == 0 {
		return "{}"
	}

	data, _ := json.Marshal(m)
	return string(data)
}
