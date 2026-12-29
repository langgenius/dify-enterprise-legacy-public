package server

import (
	"context"
	stderrors "errors"

	"github.com/go-kratos/kratos/v3/transport"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
	"github.com/langgenius/dify-enterprise/pkg/auth"
)

type webAppPublicCredentialReader struct{}

func NewPublicCredentialReader() service.PublicCredentialReader {
	return webAppPublicCredentialReader{}
}

func (webAppPublicCredentialReader) Credentials(ctx context.Context) (service.PublicCredentials, error) {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return service.PublicCredentials{}, stderrors.New("kratos server transport context is required")
	}
	header := tr.RequestHeader()
	authorization := header.Get("Authorization")
	if token := auth.WebAppAccessTokenFromCookie(header); token != "" {
		authorization = "Bearer " + token
	}
	return service.PublicCredentials{
		Authorization: authorization,
		Passport:      header.Get("X-App-Passport"),
	}, nil
}
