package data

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

type modelCredentialActivator struct {
	client *gen.ClientWithResponses
}

func NewModelCredentialActivator(c *conf.Data) (biz.ModelCredentialActivator, error) {
	dify := c.GetDifyInnerApi()
	if dify.GetEndpoint() == "" || dify.GetApiKey() == "" {
		return &modelCredentialActivator{}, nil
	}
	endpoint, err := url.JoinPath(dify.GetEndpoint(), "/inner/api")
	if err != nil {
		return nil, fmt.Errorf("invalid Dify inner API endpoint: %w", err)
	}
	client, err := gen.NewClientWithResponses(endpoint, gen.WithHTTPClient(&http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}), gen.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
		req.Header.Set("X-Inner-Api-Key", dify.GetApiKey())
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return &modelCredentialActivator{client: client}, nil
}

func (a *modelCredentialActivator) Enabled() bool {
	return a.client != nil
}

func (a *modelCredentialActivator) Activate(ctx context.Context, workspaceID, provider, credentialID, modelType, modelName string) error {
	workspace, err := uuid.Parse(workspaceID)
	if err != nil {
		return err
	}
	credential, err := uuid.Parse(credentialID)
	if err != nil {
		return err
	}
	request := gen.EnterpriseModelCredentialActivatePayload{
		TenantId: workspace, CredentialId: credential, Provider: provider,
	}
	if modelName == "" {
		err = request.Target.FromProviderCredentialTarget(gen.ProviderCredentialTarget{Scope: gen.Provider})
	} else {
		err = request.Target.FromCustomModelCredentialTarget(gen.CustomModelCredentialTarget{
			Scope: gen.Model, ModelType: gen.ModelType(modelType), Model: modelName,
		})
	}
	if err != nil {
		return err
	}
	reply, err := a.client.EnterpriseModelCredentialActivateWithResponse(ctx, request)
	if err != nil {
		return err
	}
	if reply.JSON200 == nil || reply.JSON200.CredentialId != credential {
		return fmt.Errorf("Dify did not confirm credential activation (HTTP %d)", reply.StatusCode())
	}
	return nil
}
