package biz

import (
	"context"
	"regexp"
	"slices"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/manifest_entities"
)

var auditModelPluginID = regexp.MustCompile("^[a-z0-9_-]{1,64}/[a-z0-9_-]{1,255}$")

func IsCredentialJobResource(resourceType ResourceType) bool {
	return resourceType == v1.AuditResourceType_RESOURCE_TYPE_MODEL_CREDENTIAL_JOB ||
		resourceType == v1.AuditResourceType_RESOURCE_TYPE_TOOL_CREDENTIAL_JOB
}

func (job *ModelCredentialJobAuditContext) Apply(log *AuditLog) {
	if len(job.WorkspaceIDs) == 1 {
		log.WorkspaceID = job.WorkspaceIDs[0]
	}
	status := "running"
	succeeded, failed := job.Counts["succeeded"], job.Counts["failed"]
	switch {
	case succeeded == job.Total:
		status = "succeeded"
	case failed == job.Total:
		status = "failed"
	case succeeded+failed == job.Total:
		status = "partially_succeeded"
	case job.Counts["queued"] == job.Total:
		status = "queued"
	}
	// A submitted job can have invalid plugin metadata and still be accepted.
	// The audit fields accept only the length and format of plugin identifiers.
	pluginID := ""
	if auditModelPluginID.MatchString(job.PluginID) {
		pluginID = job.PluginID
	}
	version, _ := manifest_entities.NewVersion(job.PluginVersion)
	operation := job.Operation
	if operation == "assign_existing_tool" {
		operation = "assign_existing"
	}
	log.Extras = map[string]any{
		"operation": operation, "plugin_id": pluginID, "plugin_version": version.String(),
		"workspace_ids": job.WorkspaceIDs, "item_count": job.Total,
		"job_status": status, "succeeded": succeeded, "failed": failed,
	}
}

// Audit rows record acceptance. Resolve their latest outcome from the durable
// items so reads and CSV exports reflect completed work.
func (uc *AuditLogUsecase) fillModelCredentialJobContexts(ctx context.Context, logs []*AuditLog) {
	jobs := make(map[uuid.UUID][]*AuditLog)
	var ids []uuid.UUID
	for _, log := range logs {
		if !IsCredentialJobResource(log.ResourceType) {
			continue
		}
		if _, exists := jobs[log.ResourceID]; !exists {
			ids = append(ids, log.ResourceID)
		}
		jobs[log.ResourceID] = append(jobs[log.ResourceID], log)
	}
	for chunk := range slices.Chunk(ids, 1000) {
		contexts, err := uc.enterpriseRepo.GetModelCredentialJobAuditContexts(ctx, chunk)
		if err != nil {
			uc.logger.WarnContext(ctx, "failed to read credential job audit context")
			return
		}
		for id, job := range contexts {
			for _, log := range jobs[id] {
				job.Apply(log)
			}
		}
	}
}
