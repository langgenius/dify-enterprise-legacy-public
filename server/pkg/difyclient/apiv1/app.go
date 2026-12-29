package apiv1

import (
	"cmp"
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type AppDSL interface {
	Import(ctx context.Context, workspaceID string, req gen.InnerAppDSLImportPayload) (*gen.Import, error)
	Export(ctx context.Context, appID string, params *gen.EnterpriseAppDslExportParams) (*gen.AppExportResponse, error)
}

type AppDSLV1Client struct {
	Client *utils.Client
}

// Import returns the import result for completed (200), pending (202) and
// failed (400) imports alike; callers inspect Status.
func (c *AppDSLV1Client) Import(ctx context.Context, workspaceID string, req gen.InnerAppDSLImportPayload) (*gen.Import, error) {
	res, err := c.Client.Inner.EnterpriseAppDslImportWithResponse(ctx, workspaceID, req)
	if err := checkInner(res, err, http.StatusBadRequest); err != nil {
		return nil, err
	}
	// 400 is considered business contract and an Import is returned with error details
	var resp400 *gen.Import
	if res.JSON400 != nil {
		v, err := res.JSON400.AsImport()
		if err != nil {
			return nil, err
		}
		resp400 = &v
	}
	return expectJSON(res, cmp.Or(res.JSON200, res.JSON202, resp400))
}

func (c *AppDSLV1Client) Export(ctx context.Context, appID string, params *gen.EnterpriseAppDslExportParams) (*gen.AppExportResponse, error) {
	res, err := c.Client.Inner.EnterpriseAppDslExportWithResponse(ctx, appID, params)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	return expectJSON(res, res.JSON200)
}

// Apps reads the Studio-visible apps across every workspace.
type Apps interface {
	List(ctx context.Context, params *gen.EnterpriseAppListParams) (*gen.EnterpriseAppPaginationResponse, error)
	// Get fails with a 404 *utils.HTTPError for an app Studio does not show.
	Get(ctx context.Context, appID uuid.UUID) (*gen.EnterpriseAppDetailResponse, error)
}

type AppsV1Client struct {
	Client *utils.Client
}

func (c *AppsV1Client) List(ctx context.Context, params *gen.EnterpriseAppListParams) (*gen.EnterpriseAppPaginationResponse, error) {
	res, err := c.Client.Inner.EnterpriseAppListWithResponse(ctx, params)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	return expectJSON(res, res.JSON200)
}

func (c *AppsV1Client) Get(ctx context.Context, appID uuid.UUID) (*gen.EnterpriseAppDetailResponse, error) {
	res, err := c.Client.Inner.EnterpriseAppDetailWithResponse(ctx, appID)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	return expectJSON(res, res.JSON200)
}
