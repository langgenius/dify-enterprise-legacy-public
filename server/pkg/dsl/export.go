package dsl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

const exportTimeout = 150 * time.Second

type ExportAppCmd struct {
	AppID          uuid.UUID
	WorkflowID     uuid.UUID
	IncludeSecrets bool
}

type ExportedApp struct {
	DSL []byte
}

type Exporter struct {
	dify difyclient.DifyInterface
}

func NewExporter(dify difyclient.DifyInterface) *Exporter {
	return &Exporter{dify: dify}
}

func (e *Exporter) ExportApp(ctx context.Context, cmd ExportAppCmd) (*ExportedApp, error) {
	params := &gen.EnterpriseAppDslExportParams{}
	if cmd.WorkflowID != uuid.Nil {
		params.WorkflowId = &cmd.WorkflowID
	}
	if cmd.IncludeSecrets {
		params.IncludeSecret = new(true)
	}
	resp, err := e.dify.APIV1().AppDSL().Export(ctx, cmd.AppID.String(), params)
	if err != nil {
		var httpErr *utils.HTTPError
		if errors.As(err, &httpErr) {
			switch httpErr.Code {
			case "workflow_version_not_found":
				return nil, ErrWorkflowVersionNotFound
			case "workflow_version_not_published":
				return nil, ErrWorkflowVersionNotPublished
			}
		}
		return nil, fmt.Errorf("dsl: export app dsl: %w", err)
	}
	return &ExportedApp{DSL: []byte(resp.Data)}, nil
}

func NewDifyClient(c *conf.Server) (difyclient.DifyInterface, error) {
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  exportTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("dsl: new dify client: %w", err)
	}
	return client, nil
}
