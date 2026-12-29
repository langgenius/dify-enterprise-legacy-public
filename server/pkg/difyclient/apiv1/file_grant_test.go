package apiv1_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

func TestMintFileGrantSendsTheFrozenRequestShape(t *testing.T) {
	var (
		path    string
		apiKey  string
		payload map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		apiKey = r.Header.Get("X-Inner-Api-Key")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &payload))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"grant": "grant-token",
			"expires_at": 1754800000,
			"limits": {
				"file_size_limit": 15,
				"image_file_size_limit": 10,
				"audio_file_size_limit": 50,
				"video_file_size_limit": 100,
				"workflow_file_upload_limit": 10,
				"batch_count_limit": 5
			},
			"files": [{
				"id": "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d",
				"kind": "upload",
				"name": "contract.pdf",
				"size": 1024,
				"extension": "pdf",
				"mime_type": "application/pdf"
			}]
		}`))
	}))
	defer server.Close()
	client := &apiv1.FileGrantsV1Client{
		Client: newClient(t, server.URL, map[string]string{"X-Inner-Api-Key": "inner-key"}),
	}

	minted, err := client.Mint(context.Background(), gen.FileGrantMintPayload{
		TenantId:        "11111111-1111-4111-8111-111111111111",
		AppId:           "22222222-2222-4222-8222-222222222222",
		Subject:         "adp1.subject",
		IsAnonymous:     new(true),
		Scopes:          []gen.FileGrantScope{gen.FileGrantScopeResolve, gen.FileGrantScopeProduce},
		TtlSeconds:      1205,
		RunDeadline:     new(1754799000),
		FileIds:         &[]gen.FileGrantFileRef{{Id: "file-1", Kind: gen.FileKindUpload}},
		OptionalFileIds: &[]gen.FileGrantFileRef{{Id: "file-2", Kind: gen.FileKindTool}},
	})

	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/file-grants", path)
	require.Equal(t, "inner-key", apiKey)
	require.Equal(t, map[string]any{
		"tenant_id":    "11111111-1111-4111-8111-111111111111",
		"app_id":       "22222222-2222-4222-8222-222222222222",
		"subject":      "adp1.subject",
		"is_anonymous": true,
		"scopes":       []any{"resolve", "produce"},
		"ttl_seconds":  float64(1205),
		"run_deadline": float64(1754799000),
		"file_ids":     []any{map[string]any{"id": "file-1", "kind": "upload"}},
		"optional_file_ids": []any{
			map[string]any{"id": "file-2", "kind": "tool"},
		},
	}, payload)

	require.Equal(t, "grant-token", minted.Grant)
	require.Equal(t, 1754800000, minted.ExpiresAt)
	require.Equal(t, gen.FileGrantLimits{
		FileSizeLimit:           15,
		ImageFileSizeLimit:      10,
		AudioFileSizeLimit:      50,
		VideoFileSizeLimit:      100,
		WorkflowFileUploadLimit: 10,
		BatchCountLimit:         5,
	}, minted.Limits)
	require.Equal(t, []gen.FileGrantFileMetadata{{
		Id:        "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d",
		Kind:      gen.FileKindUpload,
		Name:      "contract.pdf",
		Extension: "pdf",
		MimeType:  new("application/pdf"),
		Size:      1024,
	}}, minted.Files)
}

func TestMintFileGrantOmitsEmptyFileLists(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"grant": "grant-token"}`))
	}))
	defer server.Close()
	client := &apiv1.FileGrantsV1Client{Client: newClient(t, server.URL, nil)}

	_, err := client.Mint(context.Background(), gen.FileGrantMintPayload{Subject: "adp1.subject"})

	require.NoError(t, err)
	require.NotContains(t, payload, "file_ids")
	require.NotContains(t, payload, "optional_file_ids")
	require.NotContains(t, payload, "run_deadline")
}

func TestMintFileGrantSurfacesDifyErrorCodes(t *testing.T) {
	tests := map[string]struct {
		status      int
		contentType string
		body        string
		code        string
	}{
		"file not found":  {http.StatusNotFound, "application/json", `{"code":"file_not_found","message":"missing"}`, "file_not_found"},
		"app not found":   {http.StatusNotFound, "application/json", `{"code":"app_not_found","message":"missing"}`, "app_not_found"},
		"invalid subject": {http.StatusBadRequest, "application/json", `{"code":"invalid_subject","message":"bad"}`, "invalid_subject"},
		"ttl too long":    {http.StatusBadRequest, "application/json", `{"code":"grant_ttl_too_long","message":"bad"}`, "grant_ttl_too_long"},
		"upstream down":   {http.StatusBadGateway, "text/plain", "gateway down", ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			client := &apiv1.FileGrantsV1Client{Client: newClient(t, server.URL, nil)}

			_, err := client.Mint(context.Background(), gen.FileGrantMintPayload{Subject: "adp1.subject"})

			var httpErr *utils.HTTPError
			require.ErrorAs(t, err, &httpErr)
			require.Equal(t, test.status, httpErr.StatusCode)
			require.Equal(t, test.code, httpErr.Code)
		})
	}
}

func TestMintFileGrantReadsBothShapesOfAnOptionalFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"grant": "grant-token",
			"optional_files": [{
				"id": "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d",
				"ok": true,
				"kind": "upload",
				"name": "kept.pdf",
				"size": 2048,
				"extension": "pdf",
				"mime_type": "application/pdf",
				"url": "https://dify.example/files/kept.pdf?sig=x",
				"internal_url": "http://dify-api/files/kept.pdf?sig=x"
			}, {
				"id": "44444444-4444-4444-8444-444444444444",
				"ok": false,
				"error": "file_not_found"
			}]
		}`))
	}))
	defer server.Close()
	client := &apiv1.FileGrantsV1Client{Client: newClient(t, server.URL, nil)}

	minted, err := client.Mint(context.Background(), gen.FileGrantMintPayload{Subject: "adp1.subject"})

	require.NoError(t, err)
	require.Equal(t, []gen.ResolvedFileResponse{{
		Id:          "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d",
		Kind:        new(gen.FileKindUpload),
		Name:        new("kept.pdf"),
		Extension:   new("pdf"),
		MimeType:    new("application/pdf"),
		Size:        new(2048),
		Url:         new("https://dify.example/files/kept.pdf?sig=x"),
		InternalUrl: new("http://dify-api/files/kept.pdf?sig=x"),
		Ok:          true,
	}, {
		Id:    "44444444-4444-4444-8444-444444444444",
		Error: new("file_not_found"),
	}}, minted.OptionalFiles)
}

func TestResolveFilesUsesBearerGrantAndDecodesFreshURL(t *testing.T) {
	var (
		path          string
		authorization string
		payload       apiv1.ResolveFilesRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		authorization = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"files":[{"id":"3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d","ok":true,"kind":"upload","url":"https://files.example.com/content?token=fresh"}]}`))
	}))
	defer server.Close()
	client := &apiv1.FileGrantsV1Client{Client: newClient(t, server.URL, nil)}

	resolved, err := client.Resolve(t.Context(), "grant-token", apiv1.ResolveFilesRequest{
		Files: []gen.FileGrantFileRef{{Id: "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d", Kind: gen.FileKindUpload}},
	})

	require.NoError(t, err)
	require.Equal(t, "/files/appdeploy/resolve", path)
	require.Equal(t, "Bearer grant-token", authorization)
	require.Equal(t, []gen.FileGrantFileRef{{Id: "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d", Kind: gen.FileKindUpload}}, payload.Files)
	require.Equal(t, new("https://files.example.com/content?token=fresh"), resolved.Files[0].Url)
}

func TestFileContentUsesScopedToken(t *testing.T) {
	t.Parallel()

	fileID := "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/files/appdeploy/"+fileID+"/content", r.URL.Path)
		require.Equal(t, "content-token", r.URL.Query().Get("token"))
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("file body"))
	}))
	defer server.Close()
	client := &apiv1.FileGrantsV1Client{Client: newClient(t, server.URL, nil)}

	response, err := client.Content(t.Context(), fileID, "content-token")

	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, "application/pdf", response.Header.Get("Content-Type"))
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, "file body", string(body))
}
