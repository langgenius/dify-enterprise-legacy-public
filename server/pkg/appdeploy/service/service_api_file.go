package service

import (
	"context"
	stderrors "errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const operationPreviewServiceAPIFile = "/dify.enterprise.api.appdeploy.v1.ServiceAPIService/PreviewServiceAPIFile"

func (s *ServiceAPIService) HandlePreviewServiceAPIFile() kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		kratoshttp.SetOperation(ctx, operationPreviewServiceAPIFile)
		_, err := ctx.Middleware(func(inner context.Context, _ any) (any, error) {
			ref, err := s.authenticate(inner)
			if err != nil {
				return nil, err
			}
			fileID, err := parseUUID(ctx.Vars().Get("file_id"), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
			if err != nil {
				return nil, err
			}
			query := ctx.Request().URL.Query()
			user := query.Get("user")
			if user == "" || utf8.RuneCountInString(user) > 255 {
				return nil, mapError(biz.ErrInvalidArgument)
			}
			asAttachment, err := serviceAPIAsAttachment(query.Get("as_attachment"))
			if err != nil {
				return nil, mapError(err)
			}
			kind, err := serviceAPIFileKind(query.Get("kind"))
			if err != nil {
				return nil, mapError(err)
			}
			file, err := s.files.Open(inner, ref, user, fileID, kind, asAttachment)
			if err != nil {
				return nil, mapServiceAPIFileError(err)
			}
			defer func() { _ = file.Body.Close() }()
			writeServiceAPIFile(ctx.Response(), file)
			return nil, nil
		})(ctx, nil)
		return err
	}
}

func serviceAPIFileKind(raw string) (biz.RunFileKind, error) {
	if raw == "" {
		return biz.RunFileKindUpload, nil
	}
	kind := biz.RunFileKind(raw)
	if !kind.Valid() {
		return "", biz.ErrInvalidArgument
	}
	return kind, nil
}

func writeServiceAPIFile(response http.ResponseWriter, file *biz.ServiceAPIFile) {
	mimeType := normalizedServiceAPIFileMIMEType(file.MIMEType)
	if mimeType != "" {
		response.Header().Set("Content-Type", mimeType)
	}
	if file.Size > 0 {
		response.Header().Set("Content-Length", strconv.FormatInt(file.Size, 10))
	}
	if serviceAPIFileSupportsRanges(mimeType) {
		response.Header().Set("Accept-Ranges", "bytes")
	}
	if file.AsAttachment && file.Name != "" {
		setServiceAPIFileAttachment(response.Header(), file.Name)
	}
	if serviceAPIFileIsHTML(mimeType, file.Name, file.Extension) {
		response.Header().Set("Content-Type", "application/octet-stream")
		response.Header().Set("X-Content-Type-Options", "nosniff")
		if file.Name == "" {
			response.Header().Set("Content-Disposition", "attachment")
		} else {
			setServiceAPIFileAttachment(response.Header(), file.Name)
		}
	}
	response.Header().Set("Cache-Control", "public, max-age=3600")
	response.WriteHeader(http.StatusOK)
	_, _ = io.Copy(response, file.Body)
}

func setServiceAPIFileAttachment(header http.Header, name string) {
	header.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	header.Set("Content-Type", "application/octet-stream")
}

func normalizedServiceAPIFileMIMEType(raw string) string {
	mimeType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
	}
	return strings.ToLower(mimeType)
}

func serviceAPIFileIsHTML(mimeType, name, extension string) bool {
	if mimeType == "text/html" || mimeType == "application/xhtml+xml" {
		return true
	}
	if serviceAPIFileHTMLExtension(extension) {
		return true
	}
	return serviceAPIFileHTMLExtension(path.Ext(name))
}

func serviceAPIFileHTMLExtension(extension string) bool {
	extension = strings.TrimPrefix(strings.ToLower(extension), ".")
	return extension == "html" || extension == "htm"
}

func serviceAPIFileSupportsRanges(mimeType string) bool {
	switch mimeType {
	case "audio/mpeg", "audio/wav", "audio/mp4", "audio/ogg", "audio/flac", "audio/aac",
		"video/mp4", "video/webm", "video/quicktime", "audio/x-m4a":
		return true
	default:
		return false
	}
}

func mapServiceAPIFileError(err error) error {
	if stderrors.Is(err, biz.ErrRunFileNotFound) {
		return kratoserrors.NotFound("file_not_found", "The requested file was not found.")
	}
	return mapError(err)
}

func serviceAPIAsAttachment(raw string) (bool, error) {
	if raw == "" {
		return false, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, biz.ErrInvalidArgument
	}
	return value, nil
}
