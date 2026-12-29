package app_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func TestSearchRepo_SearchListsCurrentAppsWithStablePagination(t *testing.T) {
	client := newAppTestClient(t)
	tenantID := uuid.New()
	otherTenantID := uuid.New()
	seedNamedApp(t, client, tenantID, "Zeta")
	alphaID := seedNamedApp(t, client, tenantID, "Alpha")
	seedNamedApp(t, client, otherTenantID, "Alpine")
	repo := app.NewSearchRepo(client, slog.New(slog.NewTextHandler(io.Discard, nil)))

	first, total, err := repo.Search(t.Context(), app.SearchQuery{
		Name:        "a",
		WorkspaceID: tenantID.String(),
		Page:        1,
		Limit:       1,
	}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, first, 1)
	require.Equal(t, alphaID.String(), first[0].ID)

	second, total, err := repo.Search(t.Context(), app.SearchQuery{
		Name:        "a",
		WorkspaceID: tenantID.String(),
		Page:        2,
		Limit:       1,
	}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, second, 1)
	require.Equal(t, "Zeta", second[0].Name)
}

func seedNamedApp(t *testing.T, client data.DifyClient, tenantID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	row, err := (*difyent.Client)(client).DifyApp.Create().
		SetTenantID(tenantID).
		SetName(name).
		SetMode("workflow").
		Save(context.Background())
	require.NoError(t, err)
	return row.ID
}
