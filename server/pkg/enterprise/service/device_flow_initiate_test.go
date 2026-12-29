package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

type fakeSysConfigRepo struct {
	values map[string]string
}

func (f *fakeSysConfigRepo) FindByKey(_ context.Context, key string) (string, error) {
	if v, ok := f.values[key]; ok {
		return v, nil
	}
	return "", &ent.NotFoundError{}
}

func (f *fakeSysConfigRepo) DeleteByKey(_ context.Context, _ string) error { return nil }

func (f *fakeSysConfigRepo) SetValue(_ context.Context, _ string, _ string, _ string) error {
	return nil
}

func (f *fakeSysConfigRepo) GetLastUpdateAt(_ context.Context, _ string) (time.Time, error) {
	return time.Time{}, nil
}

func (f *fakeSysConfigRepo) IsUniqueForTest(_ context.Context, _ string) (bool, error) {
	return true, nil
}

func (f *fakeSysConfigRepo) Begin(_ context.Context) (data.TransactionalRepository[sysconf.SysConfigRepo], error) {
	return f, nil
}

func (f *fakeSysConfigRepo) GetTx() data.Transaction { return nil }

func (f *fakeSysConfigRepo) Unwrap() sysconf.SysConfigRepo { return f }

func newTestInitiateService(t *testing.T, webSSO string) *DeviceFlowInitiateService {
	t.Helper()
	values := map[string]string{}
	if webSSO != "" {
		values[sysconf.WEB_SSO_SETTINGS.Key()] = webSSO
	}
	repo := &fakeSysConfigRepo{values: values}
	c := &conf.Server{
		Dify:       &conf.Server_Dify{},
		Enterprise: &conf.Server_Enterprise{},
	}
	suc := biz.NewSysConfigUsecase(repo, c, slog.Default())
	return &DeviceFlowInitiateService{suc: suc}
}

func TestInitiate_SSONotEnforced_ReturnsConfigError(t *testing.T) {
	d := newTestInitiateService(t, `{"sso_enforced":false}`)

	_, err := d.Initiate(context.Background(), "state")

	if !errors.Is(err, errors2.ErrorSSOConfigurationError) {
		t.Fatalf("expected ErrorSSOConfigurationError, got %v", err)
	}
}

func TestInitiate_EmptyProtocol_ReturnsConfigError(t *testing.T) {
	d := newTestInitiateService(t, `{"sso_enforced":true,"sso_idp_provider":{"protocol":""}}`)

	_, err := d.Initiate(context.Background(), "state")

	if !errors.Is(err, errors2.ErrorSSOConfigurationError) {
		t.Fatalf("expected ErrorSSOConfigurationError, got %v", err)
	}
}

func TestInitiate_SAMLProtocol_EmptyCert_ReachesSAMLBranch(t *testing.T) {
	d := newTestInitiateService(t, `{"sso_enforced":true,"sso_idp_provider":{"protocol":"saml","saml_config":{"idp_sso_url":"","certificate":""}}}`)

	_, err := d.Initiate(context.Background(), "state")

	if err == nil {
		t.Fatal("expected SAML branch to error on empty certificate")
	}
	if !errors.Is(err, errors2.ErrorSSOConfigurationError) {
		t.Fatalf("expected SAML provider config error, got %v", err)
	}
}

func TestKratosStatus(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"sso config error maps to 400", errors2.ErrorSSOConfigurationError, http.StatusBadRequest},
		{"generic error maps to 500", errors.New("boom"), http.StatusInternalServerError},
		{"wrapped kratos error preserved", kratosErrors.BadRequest("X", "y"), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := kratosStatus(tc.err); got != tc.want {
				t.Fatalf("kratosStatus = %d, want %d", got, tc.want)
			}
		})
	}
}
