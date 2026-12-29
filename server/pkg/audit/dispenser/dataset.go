package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/datasets$`, handleDatasetCreate)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/console/api/datasets/(?P<dataset_id>[a-zA-Z0-9-]+)$`, handleDatasetDelete)
	apiRouter.Register(httpUtil.HTTP_METHOD_PATCH, `^/console/api/datasets/(?P<dataset_id>[a-zA-Z0-9-]+)$`, handleDatasetAccessPermissionUpdate)
}

type DatasetCreateResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedBy string `json:"created_by"`
}

func handleDatasetCreate(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res DatasetCreateResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response", "error", err)
		return
	}

	attributeToCreator(entry, res.CreatedBy)

	dataset, err := dep.DifyRepo.GetDatasetByID(ctx, res.ID)
	if err != nil {
		dep.Logger.Error("failed to get dataset by id ", "res.id", res.ID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, dataset.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id ", "dataset.tenantid", dataset.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    dataset.ID,
		ResourceName:  dataset.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for dataset creation", "error", err)
		return
	}

	// update lookup repo
	if _, err = dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   dataset.ID.String(),
		Scope:       biz.ResourceScopeKnowledgeBase.String(),
		SubjectName: dataset.Name,
		TenantID:    tenant.ID.String(),
		TenantName:  tenant.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for dataset ", "res.id", res.ID, "error", err)
		return
	}
}

func handleDatasetDelete(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	datasetID := entry.PathParams["dataset_id"]
	if datasetID == "" {
		dep.Logger.Error("dataset_id not found in path params")
		return
	}
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var (
		tenantID    string
		tenantName  string
		datasetName string
	)
	// try with lookup repo
	lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: ptr.StringPtr(datasetID),
		Scope:     ptr.StringPtr(biz.ResourceScopeKnowledgeBase.String()),
	})
	if err != nil {
		dep.Logger.Error("failed to get dataset lookup by id ", "datasetid", datasetID, "error", err)
		return
	}
	tenantID = lookup.TenantID
	tenantName = lookup.TenantName
	datasetName = lookup.SubjectName
	if tenantID == "" || tenantName == "" || datasetName == "" {
		dep.Logger.Error("tenant_id, tenant_name or dataset_name not found in lookup for dataset", "dataset_id", datasetID)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.MustParse(tenantID),
		WorkspaceName: tenantName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.MustParse(datasetID),
		ResourceName:  datasetName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for dataset deletion", "error", err)
		return
	}

}

type DatasetAccessPermissionUpdateReq struct {
	Name       string `json:"name"`
	Permission string `json:"permission"`
}
type DatasetAccessPermissionUpdateRes struct {
	ID        string `json:"id"`
	CreatedBy string `json:"created_by"`
}

func handleDatasetAccessPermissionUpdate(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req DatasetAccessPermissionUpdateReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request", "error", err)
		return
	}

	var res DatasetAccessPermissionUpdateRes
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response", "error", err)
		return
	}

	attributeToCreator(entry, res.CreatedBy)
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	datasetID := entry.PathParams["dataset_id"]
	if datasetID == "" {
		datasetID = res.ID
	}
	if datasetID == "" {
		dep.Logger.Error("dataset_id not found in path params or response")
		return
	}

	dataset, err := dep.DifyRepo.GetDatasetByID(ctx, datasetID)
	if err != nil {
		dep.Logger.Error("failed to get dataset by id ", "datasetid", datasetID, "error", err)
		return
	}

	var (
		tenantID   string
		tenantName string
	)

	if lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: ptr.StringPtr(dataset.TenantID.String()),
		Scope:     ptr.StringPtr(biz.ResourceScopeWorkspace.String()),
	}); err == nil {
		tenantID = lookup.SubjectID
		tenantName = lookup.SubjectName
	} else {
		tenant, err := dep.DifyRepo.GetTenantByID(ctx, dataset.TenantID.String())
		if err != nil {
			dep.Logger.Error("failed to get tenant by id ", "dataset.tenantid", dataset.TenantID, "error", err)
			return
		}
		tenantID = tenant.ID.String()
		tenantName = tenant.Name
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.MustParse(tenantID),
		WorkspaceName: tenantName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_KNOWLEDGE_BASE_MODIFY_ACCESS_PERMISSIONS,
		ResourceID:    dataset.ID,
		ResourceName:  dataset.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for dataset access permission update", "error", err)
		return
	}

	// update lookup repo
	if _, err = dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   dataset.ID.String(),
		Scope:       biz.ResourceScopeKnowledgeBase.String(),
		SubjectName: dataset.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for dataset ", "dataset.id", dataset.ID, "error", err)
		return
	}
	if _, err = dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   tenantID,
		Scope:       biz.ResourceScopeWorkspace.String(),
		SubjectName: tenantName,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for tenant ", "tenantid", tenantID, "error", err)
		return
	}

}
