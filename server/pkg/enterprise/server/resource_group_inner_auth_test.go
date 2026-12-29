package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

func TestResourceGroupInnerUsesInnerRouterAuthentication(t *testing.T) {
	ctx := context.Background()

	require.False(t, NewWhiteListMatcher()(ctx, v1.OperationResourceGroupInnerInnerResolve))
	require.True(t, NewInnerRouterList()(ctx, v1.OperationResourceGroupInnerInnerResolve))
	require.False(t, NewWhiteListMatcher()(ctx, v1.OperationResourceGroupInnerInnerReleaseAdmission))
	require.True(t, NewInnerRouterList()(ctx, v1.OperationResourceGroupInnerInnerReleaseAdmission))
}
