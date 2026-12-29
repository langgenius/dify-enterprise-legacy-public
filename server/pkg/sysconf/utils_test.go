package sysconf

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/util/redact"
)

func newSSOSettingsForMergeTest(cert, oidcID, oidcSecret, oauthID, oauthSecret string) *SSOSettings {
	s := &SSOSettings{}
	s.SSOIdPProvider.SAMLConfig.Certificate = cert
	s.SSOIdPProvider.OIDCConfig.ClientID = oidcID
	s.SSOIdPProvider.OIDCConfig.ClientSecret = oidcSecret
	s.SSOIdPProvider.OAuth2Config.ClientID = oauthID
	s.SSOIdPProvider.OAuth2Config.ClientSecret = oauthSecret
	return s
}

func TestMergeSysSettings_RedactedPlaceholdersKeepExistingValues(t *testing.T) {
	for name, placeholder := range map[string]string{
		"RedactedInput":  redact.RedactedInput,
		"RedactedOutput": redact.RedactedOutput,
	} {
		t.Run(name, func(t *testing.T) {
			existing := newSSOSettingsForMergeTest("cert", "oidc-id", "oidc-secret", "oauth-id", "oauth-secret")
			incoming := newSSOSettingsForMergeTest(placeholder, placeholder, placeholder, placeholder, placeholder)

			merged := MergeSysSettings(existing, incoming)

			p := merged.SSOIdPProvider
			if p.SAMLConfig.Certificate != "cert" ||
				p.OIDCConfig.ClientID != "oidc-id" ||
				p.OIDCConfig.ClientSecret != "oidc-secret" ||
				p.OAuth2Config.ClientID != "oauth-id" ||
				p.OAuth2Config.ClientSecret != "oauth-secret" {
				t.Errorf("%s placeholder must keep existing SSO values, got %+v", name, p)
			}
		})
	}
}

func TestMergeSysSettings_RealValuesOverwrite(t *testing.T) {
	existing := newSSOSettingsForMergeTest("cert", "oidc-id", "oidc-secret", "oauth-id", "oauth-secret")
	incoming := newSSOSettingsForMergeTest("new-cert", "new-oidc-id", "new-oidc-secret", "new-oauth-id", "new-oauth-secret")

	merged := MergeSysSettings(existing, incoming)

	p := merged.SSOIdPProvider
	if p.SAMLConfig.Certificate != "new-cert" || p.OIDCConfig.ClientSecret != "new-oidc-secret" || p.OAuth2Config.ClientSecret != "new-oauth-secret" {
		t.Errorf("real values must overwrite existing SSO values, got %+v", p)
	}
}
