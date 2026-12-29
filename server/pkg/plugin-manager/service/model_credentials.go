package service

import (
	"context"
	"strconv"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/google/uuid"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

type ModelCredentialService struct {
	jobs *biz.ModelCredentialJobs
}

func NewModelCredentialService(jobs *biz.ModelCredentialJobs) *ModelCredentialService {
	return &ModelCredentialService{jobs: jobs}
}

func (s *ModelCredentialService) SubmitModelCredentialJob(ctx context.Context, req *adminapi.SubmitModelCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	input := biz.ModelCredentialJobRequest{
		Operation: req.Operation, PluginID: req.PluginId, PluginVersion: req.PluginVersion,
		Items: make([]biz.ModelCredentialInput, 0, len(req.Items)),
	}
	for _, item := range req.Items {
		if item == nil {
			return nil, kerrors.BadRequest("INVALID_MODEL_CREDENTIAL_JOB_ITEM", "job items cannot be null")
		}
		var credentials map[string]any
		if item.Credentials != nil {
			credentials = item.Credentials.AsMap()
		}
		input.Items = append(input.Items, biz.ModelCredentialInput{
			ItemRef: item.ItemRef, WorkspaceID: item.WorkspaceId, Name: item.CredentialName,
			Scope: item.CredentialScope, ModelType: item.ModelType, ModelName: item.ModelName,
			Credentials: credentials, Activate: item.Activate,
			CredentialID: item.CredentialId, ExpectedRevision: item.ExpectedRevision,
		})
	}
	return s.submitJob(ctx, input)
}

func (s *ModelCredentialService) SubmitToolCredentialJob(ctx context.Context, req *adminapi.SubmitToolCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	input := biz.ModelCredentialJobRequest{
		Operation: req.Operation, PluginID: req.PluginId, PluginVersion: req.PluginVersion, Tool: true,
		Items: make([]biz.ModelCredentialInput, 0, len(req.Items)),
	}
	for _, item := range req.Items {
		if item == nil {
			return nil, kerrors.BadRequest("INVALID_MODEL_CREDENTIAL_JOB_ITEM", "job items cannot be null")
		}
		input.Items = append(input.Items, biz.ModelCredentialInput{
			ItemRef: item.ItemRef, WorkspaceID: item.WorkspaceId,
			CredentialID: item.CredentialId, Activate: item.Activate,
		})
	}
	return s.submitJob(ctx, input)
}

func (s *ModelCredentialService) submitJob(ctx context.Context, input biz.ModelCredentialJobRequest) (*adminapi.SubmitModelCredentialJobReply, error) {
	var key string
	if tr, ok := transport.FromServerContext(ctx); ok {
		key = tr.RequestHeader().Get("Idempotency-Key")
	}
	job, err := s.jobs.Submit(ctx, key, input)
	if err != nil {
		return nil, err
	}
	return &adminapi.SubmitModelCredentialJobReply{JobId: job.ID.String(), Status: "queued"}, nil
}

func modelCredentialPageSize(value int32) int {
	if value < 1 {
		return 50
	}
	return min(int(value), 100)
}

func (s *ModelCredentialService) ListModelPlugins(ctx context.Context, req *adminapi.ListModelPluginsReq) (*adminapi.ListModelPluginsReply, error) {
	page, limit := max(int(req.Page), 1), modelCredentialPageSize(req.Limit)
	plugins, total, err := s.jobs.ListModelPlugins(ctx, req.PluginId, req.PluginVersion, req.Keyword, (page-1)*limit, limit)
	if err != nil {
		return nil, kerrors.ServiceUnavailable("MODEL_PLUGINS_UNAVAILABLE", "unable to list model plugins")
	}
	reply := &adminapi.ListModelPluginsReply{Page: int32(page), Total: int32(total), HasMore: page*limit < total}
	for _, p := range plugins {
		reply.Plugins = append(reply.Plugins, &adminapi.ModelPluginCredentialSchema{
			PluginId: p.PluginID, PluginVersion: p.Version, Provider: p.Provider,
			ProviderCredentialSchema: p.ProviderSchema, ModelCredentialSchema: p.ModelSchema,
		})
	}
	return reply, nil
}

func (s *ModelCredentialService) GetModelCredentialJob(ctx context.Context, req *adminapi.GetModelCredentialJobReq) (*adminapi.GetModelCredentialJobReply, error) {
	return s.getJob(ctx, req, false)
}

func (s *ModelCredentialService) GetToolCredentialJob(ctx context.Context, req *adminapi.GetModelCredentialJobReq) (*adminapi.GetModelCredentialJobReply, error) {
	return s.getJob(ctx, req, true)
}

func (s *ModelCredentialService) getJob(ctx context.Context, req *adminapi.GetModelCredentialJobReq, tool bool) (*adminapi.GetModelCredentialJobReply, error) {
	id, err := uuid.Parse(req.JobId)
	if err != nil {
		return nil, kerrors.BadRequest("INVALID_JOB_ID", "invalid job ID")
	}
	cursor := 0
	if req.Cursor != "" {
		cursor, err = strconv.Atoi(req.Cursor)
		if err != nil || cursor < 0 || cursor > adminapi.MaxModelCredentialJobItems {
			return nil, kerrors.BadRequest("INVALID_CURSOR", "invalid job item cursor")
		}
	}
	limit := modelCredentialPageSize(req.Limit)
	job, counts, items, err := s.jobs.Status(ctx, id, req.ItemStatus, cursor, limit+1)
	if data.IsNotFound(err) || (err == nil && job.IsTool() != tool) {
		return nil, biz.ErrCredentialJobNotFound
	}
	if err != nil {
		return nil, kerrors.ServiceUnavailable("MODEL_CREDENTIAL_JOB_UNAVAILABLE", "unable to read model credential job")
	}

	reply := &adminapi.GetModelCredentialJobReply{
		JobId: job.ID.String(), Operation: job.PublicOperation(), Total: int32(job.Total),
		Succeeded: int32(counts["succeeded"]), Failed: int32(counts["failed"]),
		Status: modelCredentialJobStatus(job.Total, counts),
	}
	if len(items) > limit {
		reply.NextCursor = strconv.Itoa(items[limit-1].Ordinal)
		items = items[:limit]
	}
	for _, item := range items {
		reply.Items = append(reply.Items, &adminapi.ModelCredentialJobItem{
			ItemRef: item.ItemRef, WorkspaceId: item.WorkspaceID.String(), Status: item.Status, Stage: item.Stage,
			CredentialId: item.CredentialID, Revision: item.Revision, ErrorCode: item.ErrorCode, Retryable: item.Retryable,
		})
	}
	return reply, nil
}

func modelCredentialJobStatus(total int, counts map[string]int) string {
	switch {
	case counts["succeeded"] == total:
		return "succeeded"
	case counts["failed"] == total:
		return "failed"
	case counts["succeeded"]+counts["failed"] == total:
		return "partially_succeeded"
	case counts["queued"] == total:
		return "queued"
	default:
		return "running"
	}
}

func (s *ModelCredentialService) ListEnterpriseCredentials(ctx context.Context, req *adminapi.ListEnterpriseCredentialsReq) (*adminapi.ListEnterpriseCredentialsReply, error) {
	if err := req.Validate(); err != nil {
		return nil, kerrors.BadRequest("INVALID_CREDENTIAL_QUERY", "invalid credential filter, cursor or page size")
	}
	limit := modelCredentialPageSize(req.Limit)
	filter := biz.EnterpriseCredentialFilter{Type: req.Type, PluginID: req.PluginId, Keyword: req.Keyword, Limit: limit + 1}
	if req.Cursor != "" {
		cursor, err := uuid.Parse(req.Cursor)
		if err != nil || cursor == uuid.Nil {
			return nil, kerrors.BadRequest("INVALID_CURSOR", "invalid credential cursor")
		}
		filter.Cursor = cursor
	}
	credentials, err := s.jobs.ListEnterpriseCredentials(ctx, filter)
	if err != nil {
		return nil, kerrors.ServiceUnavailable("ENTERPRISE_CREDENTIALS_UNAVAILABLE", "unable to list enterprise credentials")
	}
	reply := &adminapi.ListEnterpriseCredentialsReply{}
	if len(credentials) > limit {
		reply.NextCursor = credentials[limit-1].CredentialID.String()
		credentials = credentials[:limit]
	}
	for _, item := range credentials {
		reply.Credentials = append(reply.Credentials, &adminapi.EnterpriseCredentialSummary{
			CredentialId: item.CredentialID.String(), CredentialName: item.Name, Type: item.Type,
			PluginId: item.PluginID, PluginVersion: item.PluginVersion, CredentialScope: item.Scope,
			ModelType: item.ModelType, ModelName: item.ModelName, Revision: item.Revision.UTC().Format(time.RFC3339Nano),
			IsShared: item.IsShared, IsAllTenant: item.IsAllTenant, WorkspaceCount: int32(item.WorkspaceCount),
		})
	}
	return reply, nil
}

func (s *ModelCredentialService) ListModelCredentials(ctx context.Context, req *adminapi.ListModelCredentialsReq) (*adminapi.ListModelCredentialsReply, error) {
	workspaceID, err := uuid.Parse(req.WorkspaceId)
	if err != nil {
		return nil, kerrors.BadRequest("INVALID_WORKSPACE_ID", "invalid workspace ID")
	}
	cursor := uuid.Nil
	if req.Cursor != "" {
		cursor, err = uuid.Parse(req.Cursor)
		if err != nil {
			return nil, kerrors.BadRequest("INVALID_CURSOR", "invalid credential cursor")
		}
	}
	limit := modelCredentialPageSize(req.Limit)
	allocations, err := s.jobs.Allocations(ctx, workspaceID, req.PluginId, cursor, limit+1)
	if kerrors.IsNotFound(err) {
		return nil, err
	}
	if err != nil {
		return nil, kerrors.ServiceUnavailable("MODEL_CREDENTIALS_UNAVAILABLE", "unable to list workspace model credentials")
	}
	reply := &adminapi.ListModelCredentialsReply{}
	if len(allocations) > limit {
		reply.NextCursor = allocations[limit-1].ID.String()
		allocations = allocations[:limit]
	}
	for _, item := range allocations {
		reply.Credentials = append(reply.Credentials, &adminapi.ModelCredentialAllocation{
			CredentialId: item.CredentialID.String(), WorkspaceId: item.WorkspaceID.String(),
			PluginId: item.PluginID, PluginVersion: item.PluginVersion, CredentialName: item.Name, CredentialScope: item.Scope,
			ModelType: item.ModelType, ModelName: item.ModelName, Revision: item.Revision.UTC().Format(time.RFC3339Nano),
			Synchronized: item.Synchronized, Active: item.Active,
			IsShared: item.IsShared, IsAllTenant: item.IsAllTenant, WorkspaceCount: int32(item.WorkspaceCount),
		})
	}
	return reply, nil
}
