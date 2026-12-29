package service

import (
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/stretchr/testify/assert"
)

func TestIsSecure(t *testing.T) {
	cookieUsecase := NewCookieUsecase(nil, &conf.Server{
		Enterprise: &conf.Server_Enterprise{
			EnterpriseUrl: "https://enterprise.com",
		},
	}, nil)
	assert.True(t, cookieUsecase.IsSecure())

	cookieUsecase = NewCookieUsecase(nil, &conf.Server{
		Enterprise: &conf.Server_Enterprise{
			EnterpriseUrl: "http://enterprise.com",
		},
	}, nil)
	assert.False(t, cookieUsecase.IsSecure())
}
