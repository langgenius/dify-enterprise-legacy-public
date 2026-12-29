package sysconf

import "github.com/langgenius/dify-enterprise/pkg/util/redact"

func MergeSysSettings(existingSettings, newSettings *SSOSettings) *SSOSettings {
	// SAML Certificate
	newSettings.SSOIdPProvider.SAMLConfig.Certificate = redact.HiddenJudgement(newSettings.SSOIdPProvider.SAMLConfig.Certificate, existingSettings.SSOIdPProvider.SAMLConfig.Certificate)

	// OIDC Client ID and Client Secret
	newSettings.SSOIdPProvider.OIDCConfig.ClientID = redact.HiddenJudgement(newSettings.SSOIdPProvider.OIDCConfig.ClientID, existingSettings.SSOIdPProvider.OIDCConfig.ClientID)
	newSettings.SSOIdPProvider.OIDCConfig.ClientSecret = redact.HiddenJudgement(newSettings.SSOIdPProvider.OIDCConfig.ClientSecret, existingSettings.SSOIdPProvider.OIDCConfig.ClientSecret)

	// OAuth2 Client ID and Client Secret
	newSettings.SSOIdPProvider.OAuth2Config.ClientID = redact.HiddenJudgement(newSettings.SSOIdPProvider.OAuth2Config.ClientID, existingSettings.SSOIdPProvider.OAuth2Config.ClientID)
	newSettings.SSOIdPProvider.OAuth2Config.ClientSecret = redact.HiddenJudgement(newSettings.SSOIdPProvider.OAuth2Config.ClientSecret, existingSettings.SSOIdPProvider.OAuth2Config.ClientSecret)

	return newSettings
}
