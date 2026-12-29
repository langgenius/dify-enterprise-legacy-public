package apiv1

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type RuntimeCredentials interface {
	// ResolveCredentials resolves model and tool credentials in one round-trip;
	// each item's Kind is "model" or "tool".
	ResolveCredentials(ctx context.Context, req gen.InnerRuntimeCredentialsResolvePayload) (*gen.InnerRuntimeCredentialsResolveResponse, error)
}

type RuntimeCredentialsV1Client struct {
	Client *utils.Client
}

func (c *RuntimeCredentialsV1Client) ResolveCredentials(ctx context.Context, req gen.InnerRuntimeCredentialsResolvePayload) (*gen.InnerRuntimeCredentialsResolveResponse, error) {
	res, err := c.Client.Inner.EnterpriseRuntimeCredentialsResolveWithResponse(ctx, req)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	return expectJSON(res, res.JSON200)
}
