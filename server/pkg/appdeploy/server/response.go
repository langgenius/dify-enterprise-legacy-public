package server

import (
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

func ResponseEncoder(w http.ResponseWriter, r *http.Request, response any) error {
	switch response.(type) {
	case *v1.EnvironmentApiKey:
		w.WriteHeader(http.StatusCreated)
	case *v1.DeleteEnvironmentApiKeyResponse:
		if unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = unwrapper.Unwrap()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	case *v1.DeleteServiceAPIConversationResponse:
		if unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = unwrapper.Unwrap()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	return kratoshttp.DefaultResponseEncoder(w, r, response)
}
