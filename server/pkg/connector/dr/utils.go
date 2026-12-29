package dr

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"

	corev1 "k8s.io/api/core/v1"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
)

// unmarshalAffinity decodes a base64-encoded YAML/JSON affinity string.
func unmarshalAffinity(s string) *corev1.Affinity {
	if s == "" {
		return nil
	}
	res := &corev1.Affinity{}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode affinity", "error", err)
		return nil
	}
	reader := strings.NewReader(string(data))
	decoder := kyaml.NewYAMLOrJSONDecoder(reader, 4096)
	if err := decoder.Decode(res); err != nil {
		slog.Error("failed to decode affinity yaml", "error", err)
		return nil
	}
	return res
}

// unmarshalTolerations decodes a base64-encoded YAML/JSON tolerations string.
func unmarshalTolerations(s string) []corev1.Toleration {
	if s == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode tolerations", "error", err)
		return nil
	}
	// Use kyaml decoder for YAML/JSON compatibility, consistent with
	// unmarshalAffinity and unmarshalSecurityContext. Since tolerations
	// is a slice, we decode to JSON first (kyaml decoder expects a single
	// object, not a bare array).
	var res []corev1.Toleration
	if err := json.Unmarshal(data, &res); err != nil {
		// Fall back to streaming YAML decoder for non-JSON input.
		reader := strings.NewReader(string(data))
		decoder := kyaml.NewYAMLOrJSONDecoder(reader, 4096)
		if err2 := decoder.Decode(&res); err2 != nil {
			slog.Error("failed to unmarshal tolerations", "error", err2)
			return nil
		}
	}
	return res
}

// unmarshalSecurityContext decodes a base64-encoded YAML/JSON security context.
func unmarshalSecurityContext(s string) *corev1.SecurityContext {
	if s == "" {
		return nil
	}
	res := &corev1.SecurityContext{}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode security context", "error", err)
		return nil
	}
	reader := strings.NewReader(string(data))
	decoder := kyaml.NewYAMLOrJSONDecoder(reader, 4096)
	if err := decoder.Decode(res); err != nil {
		slog.Error("failed to decode security context yaml", "error", err)
		return nil
	}
	return res
}
