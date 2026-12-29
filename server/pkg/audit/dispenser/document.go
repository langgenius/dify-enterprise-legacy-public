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
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/console/api/datasets/(?P<dataset_id>[a-zA-Z0-9-]+)/documents(?:\?document_id=([a-zA-Z0-9-]+))?$`, handleDocumentDelete)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/datasets/init$`, handleDatasetInit)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/datasets/(?P<dataset_id>[a-zA-Z0-9-]+)/documents$`, handleDocumentCreate)
}

func handleDocumentDelete(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	datasetID, ok := entry.PathParams["dataset_id"]
	if !ok {
		dep.Logger.Error("failed to retrieve path param dataset_id for log entry", "entry", entry)
		return
	}

	param, ok := entry.QueryParams["document_id"]
	if !ok || len(param) != 1 {
		dep.Logger.Error("failed to retrieve query param document_id for entry", "entry", entry)
		return
	}
	documentID := param[0]

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var (
		documentName string
		tenantID     string
		tenantName   string
		parentID     string
		parentName   string
	)

	lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &documentID,
		Scope:     ptr.StringPtr(biz.ResourceScopeKnowledgeBaseDoc.String()),
	})
	if err != nil {
		dep.Logger.Error("failed to get dataset lookup for id ", "datasetid", datasetID, "error", err)
		return
	}
	documentName = lookup.SubjectName
	tenantID = lookup.TenantID
	tenantName = lookup.TenantName
	parentID = lookup.ParentID
	parentName = lookup.ParentName

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE_DOC,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.MustParse(documentID),
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if documentName != "" {
		auditLog.ResourceName = documentName
	}
	if tenantID != "" {
		auditLog.WorkspaceID = uuid.MustParse(tenantID)
	}
	if tenantName != "" {
		auditLog.WorkspaceName = tenantName
	}
	if parentID != "" {
		auditLog.ParentResourceID = uuid.MustParse(parentID)
	}
	if parentName != "" {
		auditLog.ParentResourceName = parentName
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for document deletion", "error", err)
		return
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   documentID,
		SubjectName: documentName,
		Scope:       biz.ResourceScopeKnowledgeBaseDoc.String(),
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for document ", "documentid", documentID, "error", err)
		return
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   tenantID,
		SubjectName: tenantName,
		Scope:       biz.ResourceScopeWorkspace.String(),
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for tenant ", "tenantid", tenantID, "error", err)
		return
	}

}

type DatasetInitRes_Document struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type DatasetInitRes_DateSet struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type DatasetInitRes struct {
	Dataset   DatasetInitRes_DateSet    `json:"dataset"`
	Documents []DatasetInitRes_Document `json:"documents"`
}

func handleDatasetInit(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var req DatasetInitRes
	if err := entry.DecodeResponse(&req); err != nil {
		dep.Logger.Error("failed to decode request", "error", err)
		return
	}

	datasetID := req.Dataset.ID

	dataset, err := dep.DifyRepo.GetDatasetByID(ctx, datasetID)
	if err != nil {
		dep.Logger.Error("failed to get dataset ", "datasetid", datasetID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, dataset.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant ", "dataset.tenantid", dataset.TenantID, "error", err)
		return
	}

	// log for new dataset
	auditLogDataset := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.MustParse(dataset.TenantID.String()),
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    dataset.ID,
		ResourceName:  dataset.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLogDataset); err != nil {
		dep.Logger.Error("failed to create audit log for dataset creation", "error", err)
	}

	// log for new documents
	for _, document := range req.Documents {
		auditLog := &biz.AuditLog{
			OperatorID:         uuid.MustParse(entry.UserID),
			OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
			OperatorName:       entry.UserName,
			WorkspaceID:        uuid.MustParse(dataset.TenantID.String()),
			WorkspaceName:      tenant.Name,
			ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE_DOC,
			OperationType:      v1.AuditOperationType_OPERATION_TYPE_CREATE,
			ResourceID:         uuid.MustParse(document.ID),
			ResourceName:       document.Name,
			ParentResourceID:   dataset.ID,
			ParentResourceName: dataset.Name,
			IPAddress:          entry.IPAddress,
			OperatedAt:         entry.Timestamp,
		}

		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log for document creation", "error", err)
			continue
		}

		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   document.ID,
			SubjectName: document.Name,
			Scope:       biz.ResourceScopeKnowledgeBaseDoc.String(),
			TenantID:    dataset.TenantID.String(),
			TenantName:  tenant.Name,
			ParentID:    dataset.ID.String(),
			ParentName:  dataset.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for document ", "document.id", document.ID, "error", err)
			continue
		}
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   dataset.ID.String(),
		SubjectName: dataset.Name,
		Scope:       biz.ResourceScopeKnowledgeBase.String(),
		TenantID:    dataset.TenantID.String(),
		TenantName:  tenant.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for dataset ", "dataset.id", dataset.ID, "error", err)
		return
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   dataset.TenantID.String(),
		SubjectName: tenant.Name,
		Scope:       biz.ResourceScopeWorkspace.String(),
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for tenant ", "dataset.tenantid", dataset.TenantID, "error", err)
		return
	}

}

type DocumentCreateRes_Document struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type DocumentCreateRes struct {
	Documents []DocumentCreateRes_Document `json:"documents"`
}

func handleDocumentCreate(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	datasetID, ok := entry.PathParams["dataset_id"]
	if !ok {
		dep.Logger.Error("failed to retrieve path param dataset_id for log entry", "entry", entry)
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var req DocumentCreateRes
	if err := entry.DecodeResponse(&req); err != nil {
		dep.Logger.Error("failed to decode request", "error", err)
		return
	}

	dataset, err := dep.DifyRepo.GetDatasetByID(ctx, datasetID)
	if err != nil {
		dep.Logger.Error("failed to get dataset ", "datasetid", datasetID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, dataset.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant ", "dataset.tenantid", dataset.TenantID, "error", err)
		return
	}

	for _, document := range req.Documents {
		auditLog := &biz.AuditLog{
			OperatorID:         uuid.MustParse(entry.UserID),
			OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
			OperatorName:       entry.UserName,
			WorkspaceID:        uuid.MustParse(dataset.TenantID.String()),
			WorkspaceName:      tenant.Name,
			ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE_DOC,
			OperationType:      v1.AuditOperationType_OPERATION_TYPE_UPLOAD,
			ResourceID:         uuid.MustParse(document.ID),
			ResourceName:       document.Name,
			ParentResourceID:   dataset.ID,
			ParentResourceName: dataset.Name,
			IPAddress:          entry.IPAddress,
			OperatedAt:         entry.Timestamp,
		}

		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log for document creation", "error", err)
			continue
		}

		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   document.ID,
			SubjectName: document.Name,
			Scope:       biz.ResourceScopeKnowledgeBaseDoc.String(),
			TenantID:    dataset.TenantID.String(),
			TenantName:  tenant.Name,
			ParentID:    dataset.ID.String(),
			ParentName:  dataset.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for document ", "document.id", document.ID, "error", err)
			continue
		}
	}
}
