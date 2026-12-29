package server

import (
	"net/http"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

func ServiceAPIErrorEncoder(defaultEncoder kratoshttp.EncodeErrorFunc) kratoshttp.EncodeErrorFunc {
	return func(response http.ResponseWriter, request *http.Request, err error) {
		if !isServiceAPIRequest(request.Method, request.URL.Path) {
			defaultEncoder(response, request, err)
			return
		}

		serviceError := errors.FromError(err)
		code := serviceError.Reason
		if code == v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String() || code == "VALIDATOR" || code == "CODEC" {
			code = "invalid_param"
		} else if serviceError.Code >= http.StatusInternalServerError {
			code = "internal_server_error"
		}
		_ = difyapi.WriteBearerError(response, int(serviceError.Code), code, serviceError.Message)
	}
}

func isServiceAPIRequest(method, path string) bool {
	switch {
	case method == http.MethodGet && (path == "/v1/conversations" || path == "/v1/messages"):
		return true
	case method == http.MethodDelete:
		parts := strings.Split(path, "/")
		return len(parts) == 4 && parts[1] == "v1" && parts[2] == "conversations" && parts[3] != ""
	case method == http.MethodPost:
		parts := strings.Split(path, "/")
		return len(parts) == 5 && parts[1] == "v1" && parts[2] == "conversations" && parts[3] != "" && parts[4] == "name"
	case method == http.MethodGet:
		parts := strings.Split(path, "/")
		return len(parts) == 5 && parts[1] == "v1" && parts[3] != "" &&
			((parts[2] == "conversations" && parts[4] == "variables") ||
				(parts[2] == "files" && parts[4] == "preview"))
	case method == http.MethodPut:
		parts := strings.Split(path, "/")
		return len(parts) == 6 && parts[1] == "v1" && parts[2] == "conversations" && parts[3] != "" &&
			parts[4] == "variables" && parts[5] != ""
	default:
		return false
	}
}
