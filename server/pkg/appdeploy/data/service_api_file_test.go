package data

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
)

func TestDifyFileGrantsOpenServiceAPIFile(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	stub := &fileGrantsStub{
		minted: mintedGrant(fileID, gen.FileKindUpload),
		resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
			Id: fileID.String(), Kind: new(gen.FileKindUpload), Name: new("contract.pdf"), MimeType: new("application/pdf"),
			Extension: new("pdf"), Size: new(9), Ok: true,
			InternalUrl: new("http://api:5001/files/appdeploy/" + fileID.String() + "/content?token=content-token"),
		}}},
		content: &http.Response{
			Body: io.NopCloser(strings.NewReader("file body")),
		},
	}
	grants := &difyFileGrants{grants: stub}
	req := biz.ServiceAPIFileQuery{
		TenantID:     uuid.New(),
		AppID:        uuid.New(),
		Subject:      "adp1.subject",
		FileID:       fileID,
		Kind:         biz.RunFileKindUpload,
		AsAttachment: true,
		TTL:          5 * time.Minute,
	}

	file, err := grants.OpenServiceAPIFile(t.Context(), req)

	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Body.Close()) })
	require.Equal(t, req.TenantID.String(), stub.mintRequest.TenantId)
	require.Equal(t, req.AppID.String(), stub.mintRequest.AppId)
	require.Equal(t, req.Subject, stub.mintRequest.Subject)
	require.Equal(t, []gen.FileGrantScope{gen.FileGrantScopeResolve}, stub.mintRequest.Scopes)
	require.Equal(t, &[]gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindUpload}}, stub.mintRequest.FileIds)
	require.Equal(t, "grant-token", stub.resolveGrant)
	require.Equal(t, []gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindUpload}}, stub.resolveRequest.Files)
	require.Equal(t, fileID.String(), stub.contentFileID)
	require.Equal(t, "content-token", stub.contentToken)
	require.Equal(t, "contract.pdf", file.Name)
	require.Equal(t, "application/pdf", file.MIMEType)
	require.Equal(t, "pdf", file.Extension)
	require.Equal(t, int64(9), file.Size)
	require.True(t, file.AsAttachment)
	raw, err := io.ReadAll(file.Body)
	require.NoError(t, err)
	require.Equal(t, "file body", string(raw))
}

func TestDifyFileGrantsOpenServiceAPIFileRejectsUnownedFile(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	stub := &fileGrantsStub{
		minted: mintedGrant(fileID, gen.FileKindUpload),
		resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
			Id: fileID.String(), Kind: new(gen.FileKindUpload), Ok: false, Error: new("file_not_found"),
		}}},
	}
	grants := &difyFileGrants{grants: stub}

	_, err := grants.OpenServiceAPIFile(t.Context(), biz.ServiceAPIFileQuery{
		TenantID: uuid.New(), AppID: uuid.New(), Subject: "adp1.subject", FileID: fileID,
		Kind: biz.RunFileKindUpload, TTL: time.Minute,
	})

	require.ErrorIs(t, err, biz.ErrRunFileNotFound)
}

func TestDifyFileGrantsOpenServiceAPIToolFile(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	stub := &fileGrantsStub{
		minted: mintedGrant(fileID, gen.FileKindTool),
		resolved: &apiv1.ResolvedFiles{Files: []gen.ResolvedFileResponse{{
			Id: fileID.String(), Kind: new(gen.FileKindTool), Name: new("result.csv"), MimeType: new("text/csv"), Size: new(4), Ok: true,
			InternalUrl: new("http://api:5001/files/appdeploy/" + fileID.String() + "/content?token=content-token"),
		}}},
		content: &http.Response{Body: io.NopCloser(strings.NewReader("body"))},
	}
	grants := &difyFileGrants{grants: stub}

	file, err := grants.OpenServiceAPIFile(t.Context(), biz.ServiceAPIFileQuery{
		TenantID: uuid.New(), AppID: uuid.New(), Subject: "adp1.subject", FileID: fileID,
		Kind: biz.RunFileKindTool, TTL: time.Minute,
	})

	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Body.Close()) })
	require.Equal(t, &[]gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindTool}}, stub.mintRequest.FileIds)
	require.Equal(t, []gen.FileGrantFileRef{{Id: fileID.String(), Kind: gen.FileKindTool}}, stub.resolveRequest.Files)
	require.Equal(t, "result.csv", file.Name)
}
