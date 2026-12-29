package service

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/manifest_entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type fakePluginInstallUsecase struct {
	plugin.PluginInstallUsecase
	resp *types.PluginUploadResponse
}

func (f *fakePluginInstallUsecase) UploadPluginPackage(ctx context.Context, tenantID string, packageData []byte) (*types.PluginUploadResponse, error) {
	return f.resp, nil
}

func TestUploadPluginPackage_UsesManifestVersion(t *testing.T) {
	svc := &pluginService{
		pluginInstallUsecase: &fakePluginInstallUsecase{
			resp: &types.PluginUploadResponse{
				PluginUniqueIdentifier: "langgenius/json_process:0.0.14@abc",
				Manifest: &plugin_entities.PluginDeclaration{
					PluginDeclarationWithoutAdvancedFields: plugin_entities.PluginDeclarationWithoutAdvancedFields{
						Version: manifest_entities.Version("0.0.14"),
						Name:    "json_process",
						Author:  "langgenius",
						Meta: plugin_entities.PluginMeta{
							Version: "0.0.1",
						},
					},
				},
			},
		},
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(PluginPackageFileField, "test.difypkg")
	require.NoError(t, err)
	_, err = part.Write([]byte("fake-package-bytes"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/v1/plugin-manager/plugins/upload-package", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	require.NoError(t, svc.UploadPluginPackage(context.Background(), req, rec))
	require.Equal(t, http.StatusOK, rec.Code)

	var got struct {
		PluginUniqueIdentifier string `json:"pluginUniqueIdentifier"`
		Name                   string `json:"name"`
		Author                 string `json:"author"`
		Version                string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, "0.0.14", got.Version)
	assert.Equal(t, "langgenius/json_process:0.0.14@abc", got.PluginUniqueIdentifier)
}
