package service_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
)

func dataToIDs(data []*v1.ExternallyAccessibleApp) []string {
	ids := make([]string, len(data))
	for i, a := range data {
		ids[i] = a.AppId
	}
	return ids
}

func newRedisForTest(t *testing.T) redis.UniversalClient {
	t.Helper()
	s := miniredis.RunT(t)
	return redis.NewClient(&redis.Options{Addr: s.Addr()})
}

func newSlogDiscardForTest() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type stubAppUsecase struct {
	rows []*app.DifyApp
}

func (s *stubAppUsecase) ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (s *stubAppUsecase) ListPublishedAgent(ctx context.Context, tenantID string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (s *stubAppUsecase) ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*app.DifyApp, error) {
	idSet := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
	}
	out := make([]*app.DifyApp, 0, len(s.rows))
	for _, r := range s.rows {
		if _, ok := idSet[r.ID]; !ok {
			continue
		}
		if modeFilter != "" && r.Mode != modeFilter {
			continue
		}
		if nameFilter != "" && !strings.Contains(strings.ToLower(r.Name), strings.ToLower(nameFilter)) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func newWebAppService(t *testing.T, permittedIDs []string, rows []*app.DifyApp) *service.WebAppService {
	t.Helper()
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedisForTest(t))
	require.NoError(t, cache.Set(ctx, permittedIDs))

	uc := biz.NewWebAppUsecaseForTest(newSlogDiscardForTest(), cache, &stubAppUsecase{rows: rows}, nil)
	return service.NewWebAppService(nil, uc, nil)
}

func TestInnerListExternallyAccessibleApps_DelegatesToBiz(t *testing.T) {
	ctx := context.Background()
	svc := newWebAppService(t, []string{"a"}, []*app.DifyApp{
		{ID: "a", Mode: "chat", Name: "Alpha"},
	})

	res, err := svc.InnerListExternallyAccessibleApps(ctx, &v1.InnerListExternallyAccessibleAppsReq{
		Page:  1,
		Limit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), res.Total)
	require.False(t, res.HasMore)
	require.Equal(t, []string{"a"}, dataToIDs(res.Data))
}

func TestInnerListExternallyAccessibleApps_PassesFilters(t *testing.T) {
	ctx := context.Background()
	svc := newWebAppService(t, []string{"a", "b", "c"}, []*app.DifyApp{
		{ID: "a", Mode: "chat", Name: "Alpha"},
		{ID: "b", Mode: "workflow", Name: "Beta"},
		{ID: "c", Mode: "chat", Name: "alphabet"},
	})

	res, err := svc.InnerListExternallyAccessibleApps(ctx, &v1.InnerListExternallyAccessibleAppsReq{
		Page:  1,
		Limit: 10,
		Mode:  "chat",
		Name:  "alpha",
	})
	require.NoError(t, err)
	require.Equal(t, int32(2), res.Total)
	require.ElementsMatch(t, []string{"a", "c"}, dataToIDs(res.Data))
}
