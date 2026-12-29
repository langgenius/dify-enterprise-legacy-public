package service

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	paginationpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

func protoTime(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// The console API reports time as unix seconds, matching what Dify's own console
// returns, so a client renders both APIs the same way. Dashboard and runner-control
// surfaces keep google.protobuf.Timestamp — they have no such counterpart.
//
// The proto fields are `double`, not `int64`: protojson encodes 64-bit integers as
// JSON strings to protect JavaScript from precision loss, which would have made these
// strings rather than the numbers Dify sends. A double carries whole seconds exactly
// far beyond any date this will see.
func unixSeconds(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}
	return float64(t.Unix())
}

func buildPagination(p *pagination.Pagination) *paginationpb.Pagination {
	if p == nil {
		return nil
	}
	return &paginationpb.Pagination{
		TotalCount:  p.TotalCount,
		PerPage:     p.PerPage,
		CurrentPage: p.CurrentPage,
		TotalPages:  p.TotalPages,
	}
}

func environmentStatusToProto(s appdeploy.EnvironmentStatus) v1.EnvironmentStatus {
	switch s {
	case appdeploy.EnvironmentStatusPending:
		return v1.EnvironmentStatus_ENVIRONMENT_STATUS_PENDING
	case appdeploy.EnvironmentStatusReady:
		return v1.EnvironmentStatus_ENVIRONMENT_STATUS_READY
	case appdeploy.EnvironmentStatusFailed:
		return v1.EnvironmentStatus_ENVIRONMENT_STATUS_FAILED
	case appdeploy.EnvironmentStatusDeleting:
		return v1.EnvironmentStatus_ENVIRONMENT_STATUS_DELETING
	default:
		return v1.EnvironmentStatus_ENVIRONMENT_STATUS_UNSPECIFIED
	}
}

func pluginCategoryToProto(c appdeploy.PluginCategory) v1.PluginCategory {
	switch c {
	case appdeploy.PluginCategoryModel:
		return v1.PluginCategory_PLUGIN_CATEGORY_MODEL
	case appdeploy.PluginCategoryTool:
		return v1.PluginCategory_PLUGIN_CATEGORY_TOOL
	default:
		return v1.PluginCategory_PLUGIN_CATEGORY_UNSPECIFIED
	}
}

func envVarValueTypeToProto(t appdeploy.EnvVarValueType) v1.EnvVarValueType {
	switch t {
	case appdeploy.EnvVarValueTypeString:
		return v1.EnvVarValueType_ENV_VAR_VALUE_TYPE_STRING
	case appdeploy.EnvVarValueTypeNumber:
		return v1.EnvVarValueType_ENV_VAR_VALUE_TYPE_NUMBER
	case appdeploy.EnvVarValueTypeSecret:
		return v1.EnvVarValueType_ENV_VAR_VALUE_TYPE_SECRET
	case appdeploy.EnvVarValueTypeLLM:
		return v1.EnvVarValueType_ENV_VAR_VALUE_TYPE_LLM
	default:
		return v1.EnvVarValueType_ENV_VAR_VALUE_TYPE_UNSPECIFIED
	}
}
