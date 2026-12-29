package service

import (
	"context"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/pluginmanagerclient"
)

type AdminModelCredentialService struct {
	client *pluginmanagerclient.Client
}

func NewAdminModelCredentialService(client *pluginmanagerclient.Client) *AdminModelCredentialService {
	return &AdminModelCredentialService{client: client}
}

func credentialJobIdempotencyKey(ctx context.Context) (string, error) {
	if tr, ok := transport.FromServerContext(ctx); ok {
		if key := tr.RequestHeader().Get("Idempotency-Key"); key != "" {
			return key, nil
		}
	}
	return "", kerrors.BadRequest("INVALID_IDEMPOTENCY_KEY", "provide an Idempotency-Key header")
}

func (s *AdminModelCredentialService) SubmitModelCredentialJob(ctx context.Context, req *adminapi.SubmitModelCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	key, err := credentialJobIdempotencyKey(ctx)
	if err != nil {
		return nil, err
	}
	return s.client.SubmitModelCredentialJob(ctx, key, req)
}

func (s *AdminModelCredentialService) SubmitToolCredentialJob(ctx context.Context, req *adminapi.SubmitToolCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	key, err := credentialJobIdempotencyKey(ctx)
	if err != nil {
		return nil, err
	}
	return s.client.SubmitToolCredentialJob(ctx, key, req)
}

func (s *AdminModelCredentialService) GetToolCredentialJob(ctx context.Context, req *adminapi.GetModelCredentialJobReq) (*adminapi.GetModelCredentialJobReply, error) {
	return s.client.ModelCredentials().GetToolCredentialJob(ctx, req)
}

func (s *AdminModelCredentialService) GetModelCredentialJob(ctx context.Context, req *adminapi.GetModelCredentialJobReq) (*adminapi.GetModelCredentialJobReply, error) {
	return s.client.ModelCredentials().GetModelCredentialJob(ctx, req)
}

func (s *AdminModelCredentialService) ListEnterpriseCredentials(ctx context.Context, req *adminapi.ListEnterpriseCredentialsReq) (*adminapi.ListEnterpriseCredentialsReply, error) {
	return s.client.ModelCredentials().ListEnterpriseCredentials(ctx, req)
}

func (s *AdminModelCredentialService) ListModelCredentials(ctx context.Context, req *adminapi.ListModelCredentialsReq) (*adminapi.ListModelCredentialsReply, error) {
	return s.client.ModelCredentials().ListModelCredentials(ctx, req)
}

func (s *AdminModelCredentialService) ListModelPlugins(ctx context.Context, req *adminapi.ListModelPluginsReq) (*adminapi.ListModelPluginsReply, error) {
	return s.client.ModelCredentials().ListModelPlugins(ctx, req)
}
