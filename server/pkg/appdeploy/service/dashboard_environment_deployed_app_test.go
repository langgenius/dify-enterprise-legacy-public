package service

import (
	"net/http"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestEnvironmentDeployedAppSortFromProto(t *testing.T) {
	tests := map[string]struct {
		req       *v1.ListEnvironmentDeployedAppsRequest
		wantBy    biz.EnvironmentDeployedAppSortBy
		wantOrder biz.EnvironmentDeployedAppSortOrder
		wantError bool
	}{
		"defaults to name ordering": {
			req: &v1.ListEnvironmentDeployedAppsRequest{},
		},
		"maps recent invocations descending": {
			req: &v1.ListEnvironmentDeployedAppsRequest{
				SortBy:    v1.EnvironmentDeployedAppSortBy_ENVIRONMENT_DEPLOYED_APP_SORT_BY_RECENT_INVOCATION_COUNT.Enum(),
				SortOrder: v1.EnvironmentDeployedAppSortOrder_ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_DESCENDING.Enum(),
			},
			wantBy:    biz.EnvironmentDeployedAppSortByRecentInvocationCount,
			wantOrder: biz.EnvironmentDeployedAppSortOrderDescending,
		},
		"maps cpu ascending": {
			req: &v1.ListEnvironmentDeployedAppsRequest{
				SortBy:    v1.EnvironmentDeployedAppSortBy_ENVIRONMENT_DEPLOYED_APP_SORT_BY_CPU.Enum(),
				SortOrder: v1.EnvironmentDeployedAppSortOrder_ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_ASCENDING.Enum(),
			},
			wantBy:    biz.EnvironmentDeployedAppSortByCPU,
			wantOrder: biz.EnvironmentDeployedAppSortOrderAscending,
		},
		"rejects an incomplete pair": {
			req: &v1.ListEnvironmentDeployedAppsRequest{
				SortBy: v1.EnvironmentDeployedAppSortBy_ENVIRONMENT_DEPLOYED_APP_SORT_BY_CPU.Enum(),
			},
			wantError: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			gotBy, gotOrder, err := environmentDeployedAppSortFromProto(tt.req)
			if tt.wantError {
				require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantBy, gotBy)
			require.Equal(t, tt.wantOrder, gotOrder)
		})
	}
}
