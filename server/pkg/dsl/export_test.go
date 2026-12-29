package dsl_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestExporter_ExportApp(t *testing.T) {
	appID := uuid.New()
	workflowID := uuid.New()
	const wantDSL = "app:\n  name: exported\n"

	var gotPath, gotInnerKey, gotIncludeSecret, gotWorkflowID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotInnerKey = r.Header.Get("X-Inner-Api-Key")
		gotIncludeSecret = r.URL.Query().Get("include_secret")
		gotWorkflowID = r.URL.Query().Get("workflow_id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":"app:\n  name: exported\n"}`))
	}))
	defer srv.Close()

	exporter := newTestExporter(t, srv.URL)
	out, err := exporter.ExportApp(context.Background(), dsl.ExportAppCmd{
		AppID:          appID,
		WorkflowID:     workflowID,
		IncludeSecrets: true,
	})
	require.NoError(t, err)
	assert.Equal(t, wantDSL, string(out.DSL))
	assert.Equal(t, "/inner/api/enterprise/apps/"+appID.String()+"/dsl", gotPath)
	assert.Equal(t, "inner-key", gotInnerKey)
	assert.Equal(t, "true", gotIncludeSecret)
	assert.Equal(t, workflowID.String(), gotWorkflowID)
}

func TestExporter_ExportAppWithoutSecrets(t *testing.T) {
	var gotIncludeSecret, gotWorkflowID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIncludeSecret = r.URL.Query().Get("include_secret")
		gotWorkflowID = r.URL.Query().Get("workflow_id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":"app: {}"}`))
	}))
	defer srv.Close()

	exporter := newTestExporter(t, srv.URL)
	_, err := exporter.ExportApp(context.Background(), dsl.ExportAppCmd{AppID: uuid.New()})
	require.NoError(t, err)
	assert.Empty(t, gotIncludeSecret)
	assert.Empty(t, gotWorkflowID)
}

func TestExporter_ExportAppPropagatesRemoteError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"boom","code":500}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	exporter := newTestExporter(t, srv.URL)
	_, err := exporter.ExportApp(context.Background(), dsl.ExportAppCmd{AppID: uuid.New()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "export app dsl")
}

func TestExporter_ExportAppMapsWorkflowErrors(t *testing.T) {
	tests := []struct {
		name string
		code string
		want error
	}{
		{name: "missing", code: "workflow_version_not_found", want: dsl.ErrWorkflowVersionNotFound},
		{name: "draft", code: "workflow_version_not_published", want: dsl.ErrWorkflowVersionNotPublished},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"code":"` + tt.code + `","message":"workflow unavailable"}`))
			}))
			defer srv.Close()

			exporter := newTestExporter(t, srv.URL)
			_, err := exporter.ExportApp(t.Context(), dsl.ExportAppCmd{AppID: uuid.New(), WorkflowID: uuid.New()})
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func newTestExporter(t *testing.T, endpoint string) *dsl.Exporter {
	t.Helper()
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: endpoint,
		ApiKey:   "inner-key",
		Timeout:  2 * time.Second,
	})
	require.NoError(t, err)
	return dsl.NewExporter(client)
}
