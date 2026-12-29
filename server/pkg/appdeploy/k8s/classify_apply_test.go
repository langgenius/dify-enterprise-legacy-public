package k8s

import (
	"context"
	"errors"
	"fmt"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestClassifyApplyError(t *testing.T) {
	gr := schema.GroupResource{Resource: "deployments"}
	invalidErr := apierrors.NewInvalid(
		schema.GroupKind{Kind: "Deployment"}, "app-runner",
		field.ErrorList{field.Required(field.NewPath("spec"), "spec is required")},
	)

	cases := []struct {
		name         string
		err          error
		wantCode     biz.BootstrapErrorCode
		wantTerminal bool
	}{
		{
			name:         "timeout is non-terminal apply failure",
			err:          fmt.Errorf("apply app runner deployment: %w", context.DeadlineExceeded),
			wantCode:     biz.BootstrapErrApplyFailed,
			wantTerminal: false,
		},
		{
			name:         "forbidden sentinel is terminal insufficient rbac",
			err:          fmt.Errorf("get app runner secret: %w", biz.ErrK8sForbidden),
			wantCode:     biz.BootstrapErrInsufficientRBAC,
			wantTerminal: true,
		},
		{
			name:         "unauthorized sentinel is terminal auth rejection",
			err:          fmt.Errorf("create app runner configmap: %w", biz.ErrK8sUnauthorized),
			wantCode:     biz.BootstrapErrAuthRejected,
			wantTerminal: true,
		},
		{
			name:         "invalid spec is terminal invalid config",
			err:          fmt.Errorf("apply app runner deployment: %w", invalidErr),
			wantCode:     biz.BootstrapErrInvalidK8sConfig,
			wantTerminal: true,
		},
		{
			name:         "bad request is terminal invalid config",
			err:          fmt.Errorf("apply app runner service: %w", apierrors.NewBadRequest("malformed object")),
			wantCode:     biz.BootstrapErrInvalidK8sConfig,
			wantTerminal: true,
		},
		{
			name:         "exhausted-retry conflict is non-terminal apply failure",
			err:          fmt.Errorf("update app runner configmap: %w", apierrors.NewConflict(gr, "app-runner", errors.New("object has been modified"))),
			wantCode:     biz.BootstrapErrApplyFailed,
			wantTerminal: false,
		},
		{
			name:         "server timeout is non-terminal apply failure",
			err:          fmt.Errorf("update app runner secret: %w", apierrors.NewServerTimeout(gr, "update", 1)),
			wantCode:     biz.BootstrapErrApplyFailed,
			wantTerminal: false,
		},
		{
			name:         "too many requests is non-terminal apply failure",
			err:          fmt.Errorf("update app runner configmap: %w", apierrors.NewTooManyRequests("slow down", 1)),
			wantCode:     biz.BootstrapErrApplyFailed,
			wantTerminal: false,
		},
		{
			name:         "plain error is non-terminal apply failure",
			err:          errors.New("connection reset by peer"),
			wantCode:     biz.BootstrapErrApplyFailed,
			wantTerminal: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyApplyError(tc.err)
			if got != tc.wantCode {
				t.Errorf("classifyApplyError(%v) = %q, want %q", tc.err, got, tc.wantCode)
			}
			if got.IsTerminal() != tc.wantTerminal {
				t.Errorf("code %q IsTerminal() = %v, want %v", got, got.IsTerminal(), tc.wantTerminal)
			}
		})
	}
}
