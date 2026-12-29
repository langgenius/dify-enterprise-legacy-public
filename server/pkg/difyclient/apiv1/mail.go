package apiv1

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type Mail interface {
	Send(ctx context.Context, mail *gen.InnerMailPayload, logger *slog.Logger)
}

type MailV1Client struct {
	Client *utils.Client
}

func (m *MailV1Client) Send(ctx context.Context, mail *gen.InnerMailPayload, logger *slog.Logger) {
	go m.workerRun(ctx, mail, logger)
}

func (m *MailV1Client) workerRun(ctx context.Context, mail *gen.InnerMailPayload, logger *slog.Logger) {
	if err := m.send(ctx, mail); err != nil && logger != nil {
		logger.Error("failed to send mail", "error", err)
	}
}

func (m *MailV1Client) send(ctx context.Context, mail *gen.InnerMailPayload) error {
	res, err := m.Client.Inner.SendEnterpriseMailWithResponse(ctx, *mail)
	return checkInner(res, err)
}
