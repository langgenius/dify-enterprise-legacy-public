package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestWriteServiceAPIFileMatchesDifyPreviewHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		file               biz.ServiceAPIFile
		contentType        string
		contentDisposition string
		contentTypeOptions string
		acceptRanges       string
	}{
		{
			name:        "image preview",
			file:        biz.ServiceAPIFile{Name: "photo.png", MIMEType: "image/png", Extension: "png", Size: 4},
			contentType: "image/png",
		},
		{
			name:        "pdf preview",
			file:        biz.ServiceAPIFile{Name: "contract.pdf", MIMEType: "application/pdf", Extension: "pdf", Size: 4},
			contentType: "application/pdf",
		},
		{
			name:         "audio preview",
			file:         biz.ServiceAPIFile{Name: "recording.mp3", MIMEType: "audio/mpeg", Extension: "mp3", Size: 4},
			contentType:  "audio/mpeg",
			acceptRanges: "bytes",
		},
		{
			name:               "forced attachment",
			file:               biz.ServiceAPIFile{Name: "financial report.pdf", MIMEType: "application/pdf", Extension: "pdf", Size: 4, AsAttachment: true},
			contentType:        "application/octet-stream",
			contentDisposition: "attachment; filename*=UTF-8''financial%20report.pdf",
		},
		{
			name:               "html mime forced attachment",
			file:               biz.ServiceAPIFile{Name: "index.html", MIMEType: "text/html; charset=utf-8", Extension: "html", Size: 4},
			contentType:        "application/octet-stream",
			contentDisposition: "attachment; filename*=UTF-8''index.html",
			contentTypeOptions: "nosniff",
		},
		{
			name:               "html extension forced attachment",
			file:               biz.ServiceAPIFile{Name: "payload.bin", MIMEType: "application/octet-stream", Extension: ".htm", Size: 4},
			contentType:        "application/octet-stream",
			contentDisposition: "attachment; filename*=UTF-8''payload.bin",
			contentTypeOptions: "nosniff",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			response := httptest.NewRecorder()
			file := test.file
			file.Body = io.NopCloser(strings.NewReader("body"))

			writeServiceAPIFile(response, &file)

			require.Equal(t, http.StatusOK, response.Code)
			require.Equal(t, "body", response.Body.String())
			require.Equal(t, test.contentType, response.Header().Get("Content-Type"))
			require.Equal(t, test.contentDisposition, response.Header().Get("Content-Disposition"))
			require.Equal(t, test.contentTypeOptions, response.Header().Get("X-Content-Type-Options"))
			require.Equal(t, test.acceptRanges, response.Header().Get("Accept-Ranges"))
			require.Equal(t, "4", response.Header().Get("Content-Length"))
			require.Equal(t, "public, max-age=3600", response.Header().Get("Cache-Control"))
		})
	}
}

func TestMapServiceAPIFileError(t *testing.T) {
	t.Parallel()

	notFound := kratoserrors.FromError(mapServiceAPIFileError(biz.ErrRunFileNotFound))
	require.Equal(t, int32(http.StatusNotFound), notFound.Code)
	require.Equal(t, "file_not_found", notFound.Reason)
	require.Equal(t, "The requested file was not found.", notFound.Message)

	unavailable := mapServiceAPIFileError(biz.ErrFileGrantUnavailable)
	unavailableError := kratoserrors.FromError(unavailable)
	require.Equal(t, int32(http.StatusServiceUnavailable), unavailableError.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_FILE_GRANT_UNAVAILABLE.String(), unavailableError.Reason)
}

func TestServiceAPIAsAttachment(t *testing.T) {
	t.Parallel()

	value, err := serviceAPIAsAttachment("")
	require.NoError(t, err)
	require.False(t, value)
	value, err = serviceAPIAsAttachment("true")
	require.NoError(t, err)
	require.True(t, value)
	_, err = serviceAPIAsAttachment("sometimes")
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestServiceAPIFileKind(t *testing.T) {
	t.Parallel()

	kind, err := serviceAPIFileKind("")
	require.NoError(t, err)
	require.Equal(t, biz.RunFileKindUpload, kind)
	kind, err = serviceAPIFileKind("tool")
	require.NoError(t, err)
	require.Equal(t, biz.RunFileKindTool, kind)
	_, err = serviceAPIFileKind("document")
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}
