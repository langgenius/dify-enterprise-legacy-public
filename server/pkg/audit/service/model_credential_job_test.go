package service

import (
	"testing"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestModelCredentialJobAuditEventExposesOnlyBusinessContext(t *testing.T) {
	id, workspace := uuid.New(), uuid.New()
	log := &biz.AuditLogRes{
		ID: uuid.New(), ResourceID: id,
		ResourceType: v1.AuditResourceType_RESOURCE_TYPE_MODEL_CREDENTIAL_JOB,
		Operator:     &biz.AuditLogResOperator{},
		Extras: map[string]any{
			"operation": "rotate", "plugin_id": "test/provider", "plugin_version": "1.0.0",
			"workspace_ids": []uuid.UUID{workspace}, "item_count": 1, "job_status": "failed",
			"succeeded": 0, "failed": 1, "unrelated": "synthetic-provider-detail",
		},
	}

	event := convertBizAuditLogResToProtoEvent(log)
	require.Equal(t, id.String(), event.GetResource().GetResourceId())
	details := event.GetModelCredentialJob()
	require.NotNil(t, details)
	require.Equal(t, "rotate", details.GetOperation())
	require.Equal(t, "test/provider", details.GetPluginId())
	require.Equal(t, []string{workspace.String()}, details.GetWorkspaceIds())
	require.Equal(t, "failed", details.GetJobStatus())
	require.EqualValues(t, 1, details.GetFailed())
	reply, err := protojson.Marshal(event)
	require.NoError(t, err)
	require.NotContains(t, string(reply), "synthetic-provider-detail")
}

func TestToolCredentialJobAuditEventUsesPublicOperationAndSafeFields(t *testing.T) {
	job := &biz.ModelCredentialJobAuditContext{
		Operation: "assign_existing_tool", PluginID: "test/tool", PluginVersion: "1.0.0",
		Total: 1, Counts: map[string]int{"succeeded": 1}, WorkspaceIDs: []uuid.UUID{uuid.New()},
	}
	log := &biz.AuditLog{ResourceType: v1.AuditResourceType_RESOURCE_TYPE_TOOL_CREDENTIAL_JOB}
	job.Apply(log)
	log.Extras["credentials"] = "synthetic-tool-secret"
	event := convertBizAuditLogResToProtoEvent(&biz.AuditLogRes{
		ID: uuid.New(), ResourceType: log.ResourceType, Operator: &biz.AuditLogResOperator{}, Extras: log.Extras,
	})
	require.Nil(t, event.GetModelCredentialJob())
	details := event.GetToolCredentialJob()
	require.NotNil(t, details)
	require.Equal(t, "assign_existing", details.GetOperation())
	require.Equal(t, "test/tool", details.GetPluginId())
	require.Equal(t, "succeeded", details.GetJobStatus())
	reply, err := protojson.Marshal(event)
	require.NoError(t, err)
	require.NotContains(t, string(reply), "synthetic-tool-secret")
}
