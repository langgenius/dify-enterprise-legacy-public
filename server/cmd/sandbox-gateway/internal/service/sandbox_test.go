package service

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
)

type stubSandboxLifecycle struct {
	gotCreateTenantID string
	gotCreateTemplate string
	createResult      *biz.SandboxInfo
	gotListOpts       biz.ListSandboxesOptions
	listResult        []*biz.SandboxInfo
	getResult         *biz.SandboxInfo
}

func (s *stubSandboxLifecycle) CreateSandbox(_ context.Context, tenantID, template string, _ *sandboxv1beta1.SandboxClaimSpec) (*biz.SandboxInfo, error) {
	s.gotCreateTenantID = tenantID
	s.gotCreateTemplate = template
	return s.createResult, nil
}
func (s *stubSandboxLifecycle) DeleteSandbox(context.Context, string) error { return nil }
func (s *stubSandboxLifecycle) GetSandbox(context.Context, string) (*biz.SandboxInfo, error) {
	return s.getResult, nil
}
func (s *stubSandboxLifecycle) ListSandboxes(_ context.Context, opts biz.ListSandboxesOptions) ([]*biz.SandboxInfo, error) {
	s.gotListOpts = opts
	return s.listResult, nil
}

func TestSandboxServiceCreateSandboxPropagatesTenantAndTemplate(t *testing.T) {
	stub := &stubSandboxLifecycle{
		createResult: &biz.SandboxInfo{
			ID:       "sbx-created",
			Status:   biz.StatusRunning,
			TenantID: "tenant-a",
			Template: "python-3.12",
		},
	}
	svc := &SandboxService{
		uc:     stub,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	reply, err := svc.CreateSandbox(t.Context(), &v1.CreateSandboxRequest{
		TenantId: "tenant-a",
		Template: "python-3.12",
	})
	require.NoError(t, err)
	require.Equal(t, "tenant-a", stub.gotCreateTenantID)
	require.Equal(t, "python-3.12", stub.gotCreateTemplate)
	require.Equal(t, "sbx-created", reply.GetSandboxId())
	require.Equal(t, biz.StatusRunning, reply.GetStatus())
}

func TestSandboxServiceListAndGetPropagateTenantTemplateAndFilters(t *testing.T) {
	stub := &stubSandboxLifecycle{
		getResult: &biz.SandboxInfo{
			ID:       "sbx-1",
			Status:   biz.StatusSuspended,
			TenantID: "tenant-a",
			Template: "python-3.12",
		},
		listResult: []*biz.SandboxInfo{
			{
				ID:          "sbx-hot",
				Status:      biz.StatusRunning,
				SandboxName: "pod-1",
				WarmPool:    "pool-a",
				PodIPs:      []string{"10.0.0.2"},
				TenantID:    "tenant-a",
				Template:    "python-3.12",
			},
			{
				ID:       "sbx-cold",
				Status:   biz.StatusSuspended,
				TenantID: "tenant-a",
				Template: "python-3.12",
			},
		},
	}
	svc := &SandboxService{
		uc:     stub,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	getReply, err := svc.GetSandbox(t.Context(), &v1.GetSandboxRequest{SandboxId: "sbx-1"})
	require.NoError(t, err)
	require.Equal(t, "sbx-1", getReply.GetSandbox().GetSandboxId())
	require.Equal(t, biz.StatusSuspended, getReply.GetSandbox().GetStatus())
	require.Equal(t, "tenant-a", getReply.GetSandbox().GetTenantId())
	require.Equal(t, "python-3.12", getReply.GetSandbox().GetTemplate())

	listReply, err := svc.ListSandboxes(t.Context(), &v1.ListSandboxesRequest{
		IncludeSuspended: true,
		TenantId:         "tenant-a",
	})
	require.NoError(t, err)
	require.Equal(t, biz.ListSandboxesOptions{IncludeSuspended: true, TenantID: "tenant-a"}, stub.gotListOpts)
	require.Len(t, listReply.GetSandboxes(), 2)
	require.Equal(t, "tenant-a", listReply.GetSandboxes()[0].GetTenantId())
	require.Equal(t, "python-3.12", listReply.GetSandboxes()[0].GetTemplate())
	require.Equal(t, biz.StatusSuspended, listReply.GetSandboxes()[1].GetStatus())
	require.Equal(t, "tenant-a", listReply.GetSandboxes()[1].GetTenantId())
	require.Equal(t, "python-3.12", listReply.GetSandboxes()[1].GetTemplate())
}
