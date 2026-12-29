package server

import (
	"encoding/base64"
	"log/slog"
	"path/filepath"
	"strings"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	"gopkg.in/yaml.v3"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
)

func unmarshalAffinity(s string) *v1.Affinity {
	res := &v1.Affinity{}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode affinity", "error", err)
		return nil
	}
	reader := strings.NewReader(string(data))
	decoder := kyaml.NewYAMLOrJSONDecoder(reader, 4096)
	err = decoder.Decode(res)
	if err != nil {
		slog.Error("failed to decode affinity yaml", "error", err)
	}
	return res
}

func unmarshalTolerations(s string) []v1.Toleration {
	var res []v1.Toleration
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode tolerations", "error", err)
		return nil
	}
	err = yaml.Unmarshal(data, &res)
	if err != nil {
		slog.Error("failed to unmarshal tolerations", "error", err)
		return nil
	}
	return res
}

func unmarshalSecurityContext(s string) *v1.SecurityContext {
	res := &v1.SecurityContext{}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		slog.Error("failed to decode security context", "error", err)
		return nil
	}
	reader := strings.NewReader(string(data))
	decoder := kyaml.NewYAMLOrJSONDecoder(reader, 4096)
	err = decoder.Decode(res)
	if err != nil {
		slog.Error("failed to decode security context yaml", "error", err)
	}
	return res
}

func readResources(c *config.PluginScheduleInfo) v1.ResourceRequirements {
	var limits, requests v1.ResourceList
	if c.Limits == nil {
		limits = v1.ResourceList{
			v1.ResourceCPU:    resource.MustParse("1000m"),
			v1.ResourceMemory: resource.MustParse("500Mi"),
		}
	} else {
		limits = v1.ResourceList{
			v1.ResourceCPU:    resource.MustParse(c.Limits.Cpu),
			v1.ResourceMemory: resource.MustParse(c.Limits.Memory),
		}
		if c.Limits.EphemeralStorage != "" {
			limits[v1.ResourceEphemeralStorage] = resource.MustParse(c.Limits.EphemeralStorage)
		}
	}
	if c.Requests == nil {
		requests = v1.ResourceList{
			v1.ResourceCPU:    resource.MustParse("100m"),
			v1.ResourceMemory: resource.MustParse("50Mi"),
		}
	} else {
		requests = v1.ResourceList{
			v1.ResourceCPU:    resource.MustParse(c.Requests.Cpu),
			v1.ResourceMemory: resource.MustParse(c.Requests.Memory),
		}
		if c.Requests.EphemeralStorage != "" {
			requests[v1.ResourceEphemeralStorage] = resource.MustParse(c.Requests.EphemeralStorage)
		}
	}
	return v1.ResourceRequirements{
		Limits:   limits,
		Requests: requests,
	}
}

func ctxPath(bucket string, pathPrefix string, plgId string) string {
	pathPrefix = strings.Trim(pathPrefix, "/")
	if pathPrefix == "" {
		return filepath.Join(bucket, buildFilePrefix, plgId) + ".tar"
	}
	return filepath.Join(bucket, pathPrefix, buildFilePrefix, plgId) + ".tar"
}

func TrySendAndLog[T any](ch chan T, value T) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("failed to send message to channel", "error", r)
		}
	}()
	ch <- value
}
