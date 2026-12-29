package service

import (
	"context"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
)

func TestDashboardAccountIDFromMapClaims(t *testing.T) {
	accountID := uuid.New()
	claims := jwt.MapClaims{"user_id": accountID.String()}
	ctx := jwtctx.NewContext(context.Background(), &claims)

	got, err := dashboardAccountID(ctx)

	require.NoError(t, err)
	require.Equal(t, accountID, got)
}

func TestDashboardEnvironmentCapabilities(t *testing.T) {
	t.Run("external supports shared mode without namespace", func(t *testing.T) {
		service := newCapabilitiesService(appdeploy.EnvironmentBackendExternal)

		response, err := service.GetEnvironmentCapabilities(t.Context(), nil)

		require.NoError(t, err)
		require.Equal(t, v1.EnvironmentBackend_ENVIRONMENT_BACKEND_EXTERNAL, response.GetBackend())
		require.Equal(t, []v1.EnvironmentMode{v1.EnvironmentMode_ENVIRONMENT_MODE_SHARED}, response.GetSupportedModes())
		require.False(t, response.GetNamespaceRequired())
	})

	t.Run("Kubernetes supports both modes with optional namespace", func(t *testing.T) {
		service := newCapabilitiesService(appdeploy.EnvironmentBackendKubernetes)

		response, err := service.GetEnvironmentCapabilities(t.Context(), nil)

		require.NoError(t, err)
		require.Equal(t, v1.EnvironmentBackend_ENVIRONMENT_BACKEND_KUBERNETES, response.GetBackend())
		require.Equal(t, []v1.EnvironmentMode{
			v1.EnvironmentMode_ENVIRONMENT_MODE_SHARED,
			v1.EnvironmentMode_ENVIRONMENT_MODE_ISOLATED,
		}, response.GetSupportedModes())
		require.False(t, response.GetNamespaceRequired())
	})
}

func newCapabilitiesService(backend appdeploy.EnvironmentBackend) *DashboardEnvironmentService {
	environmentQuery := biz.NewEnvironmentQueryUsecase(nil, biz.EnvironmentPlacement{Backend: backend})
	return &DashboardEnvironmentService{environmentQuery: environmentQuery}
}

func TestBootstrapErrorReason(t *testing.T) {
	tests := map[biz.BootstrapErrorCode]v1.ErrorReason{
		biz.BootstrapErrAuthRejected:           v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_AUTH_REJECTED,
		biz.BootstrapErrNamespaceMissing:       v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_NAMESPACE_MISSING,
		biz.BootstrapErrInsufficientRBAC:       v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_INSUFFICIENT_RBAC,
		biz.BootstrapErrDecryptFailed:          v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_DECRYPT_FAILED,
		biz.BootstrapErrInvalidK8sConfig:       v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_INVALID_K8S_CONFIG,
		biz.BootstrapErrResourceCollision:      v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_RESOURCE_COLLISION,
		biz.BootstrapErrApplyFailed:            v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_APPLY_FAILED,
		biz.BootstrapErrSigningKeyMissing:      v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_SIGNING_KEY_MISSING,
		biz.BootstrapErrControlEndpointInvalid: v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_CONTROL_ENDPOINT_INVALID,
		biz.BootstrapErrK8sUnreachable:         v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_K8S_UNREACHABLE,
		biz.BootstrapErrSSARUnavailable:        v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_SSAR_UNAVAILABLE,
	}

	for code, reason := range tests {
		require.Equal(t, reason, bootstrapErrorReason(string(code)), code)
	}
	require.Equal(t, v1.ErrorReason_APPDEPLOY_INTERNAL, bootstrapErrorReason("unknown"))
}
