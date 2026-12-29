package workflow

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

type WorkflowRepo interface {
	data.TransactionalRepository[WorkflowRepo]
	Get(ctx context.Context, id string) (*DifyWorkflow, error)
	List(ctx context.Context, selector *DifyWorkflowSelector) ([]*DifyWorkflow, error)
	Create(ctx context.Context, workflow *DifyWorkflow) (*DifyWorkflow, error)
	Update(ctx context.Context, workflow *DifyWorkflow) error
	Delete(ctx context.Context, id string) error
}

type workflowRepo struct {
	client *dify_ent.Client
	tx     *dify_ent.Tx
	logger *slog.Logger
}

func NewWorkflowRepo(difyClient data.DifyClient, logger *slog.Logger) WorkflowRepo {
	return &workflowRepo{
		client: difyClient,
		logger: logger,
	}
}

func (w *workflowRepo) Begin(ctx context.Context) (data.TransactionalRepository[WorkflowRepo], error) {
	tx, err := w.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &workflowRepo{
		client: tx.Client(),
		tx:     tx,
		logger: w.logger,
	}, nil
}

func (w *workflowRepo) GetTx() data.Transaction {
	return w.tx
}

func (w *workflowRepo) Unwrap() WorkflowRepo {
	return w
}

func (w *workflowRepo) Create(ctx context.Context, workflow *DifyWorkflow) (*DifyWorkflow, error) {
	return nil, ErrNotImplemented
}

func (w *workflowRepo) Delete(ctx context.Context, id string) error {
	return ErrNotImplemented
}

func (w *workflowRepo) Get(ctx context.Context, id string) (*DifyWorkflow, error) {
	return nil, ErrNotImplemented
}

func (w *workflowRepo) List(ctx context.Context, selector *DifyWorkflowSelector) ([]*DifyWorkflow, error) {
	return nil, ErrNotImplemented
}

func (w *workflowRepo) Update(ctx context.Context, workflow *DifyWorkflow) error {
	return ErrNotImplemented
}
