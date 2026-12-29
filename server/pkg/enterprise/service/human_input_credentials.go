package service

import (
	"strings"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type credentialField struct {
	value    string
	target   *hi.CredentialValue
	optional bool
}

// A nil updatePaths slice sends every value for a complete configuration.
// A non-nil slice sends only the selected changes, including none for a saved test.
func credentialsToDify(input *v1.IMChannelCredentials, updatePaths []string) (hi.Credentials, error) {
	var result hi.Credentials
	if input == nil {
		return nil, eeerrors.ErrorInvalidArgument
	}
	var fields map[string]credentialField
	switch value := input.ProviderCredentials.(type) {
	case *v1.IMChannelCredentials_Feishu:
		if value.Feishu == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.FeishuCredentials{}
		result = credentials
		fields = feishuFields(value.Feishu, (*hi.FeishuLarkCredentials)(credentials))
	case *v1.IMChannelCredentials_Lark:
		if value.Lark == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.LarkCredentials{}
		result = credentials
		fields = feishuFields(value.Lark, (*hi.FeishuLarkCredentials)(credentials))
	case *v1.IMChannelCredentials_Slack:
		if value.Slack == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.SlackCredentials{}
		result = credentials
		fields = map[string]credentialField{
			"client_id":      {value.Slack.ClientId, &credentials.ClientID, false},
			"client_secret":  {value.Slack.ClientSecret, &credentials.ClientSecret, false},
			"signing_secret": {value.Slack.SigningSecret, &credentials.SigningSecret, false},
			"bot_token":      {value.Slack.BotToken, &credentials.BotToken, false},
			"app_token":      {value.Slack.AppToken, &credentials.AppToken, true},
		}
	case *v1.IMChannelCredentials_DingTalk:
		if value.DingTalk == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.DingTalkCredentials{}
		result = credentials
		fields = map[string]credentialField{
			"corp_id":       {value.DingTalk.CorpId, &credentials.CorpID, false},
			"client_id":     {value.DingTalk.ClientId, &credentials.ClientID, false},
			"client_secret": {value.DingTalk.ClientSecret, &credentials.ClientSecret, false},
		}
	case *v1.IMChannelCredentials_MsTeams:
		if value.MsTeams == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.MSTeamsCredentials{}
		result = credentials
		fields = map[string]credentialField{
			"tenant_id":     {value.MsTeams.TenantId, &credentials.TenantID, false},
			"client_id":     {value.MsTeams.ClientId, &credentials.ClientID, false},
			"client_secret": {value.MsTeams.ClientSecret, &credentials.ClientSecret, false},
		}
	case *v1.IMChannelCredentials_WeCom:
		if value.WeCom == nil {
			return nil, eeerrors.ErrorInvalidArgument
		}
		credentials := &hi.WeComCredentials{}
		result = credentials
		fields = map[string]credentialField{
			"corp_id":  {value.WeCom.CorpId, &credentials.CorpID, false},
			"agent_id": {value.WeCom.AgentId, &credentials.AgentID, false},
			"secret":   {value.WeCom.Secret, &credentials.Secret, false},
		}
	default:
		return nil, eeerrors.ErrorInvalidArgument
	}
	provider := result.Provider()
	selected := make(map[string]bool, len(updatePaths))
	for _, path := range updatePaths {
		prefix, name, ok := strings.Cut(path, ".")
		if !ok || prefix != string(provider) {
			return nil, eeerrors.ErrorInvalidArgument
		}
		if _, ok := fields[name]; !ok {
			return nil, eeerrors.ErrorInvalidArgument
		}
		selected[name] = true
	}
	for name, field := range fields {
		switch {
		case updatePaths != nil && !selected[name]:
			*field.target = hi.KeepCredential()
		case field.optional && field.value == "":
			*field.target = hi.ClearCredential()
		default:
			*field.target = hi.Credential(field.value)
		}
	}
	return result, nil
}

func feishuFields(value *v1.FeishuLarkIMCredentials, result *hi.FeishuLarkCredentials) map[string]credentialField {
	return map[string]credentialField{
		"app_id":             {value.AppId, &result.AppID, false},
		"app_secret":         {value.AppSecret, &result.AppSecret, false},
		"verification_token": {value.VerificationToken, &result.VerificationToken, true},
		"encrypt_key":        {value.EncryptKey, &result.EncryptKey, true},
	}
}

func configurationFromDify(configuration hi.Configuration, provider hi.Provider) (*v1.IMChannelConfiguration, error) {
	if configuration == nil || configuration.Provider() != provider {
		return nil, invalidHumanInputResponse()
	}

	result := &v1.IMChannelConfiguration{}
	switch value := configuration.(type) {
	case *hi.FeishuConfiguration:
		config, err := feishuLarkConfigurationFromDify((*hi.FeishuLarkConfiguration)(value))
		if err != nil {
			return nil, err
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_Feishu{Feishu: config}
	case *hi.LarkConfiguration:
		config, err := feishuLarkConfigurationFromDify((*hi.FeishuLarkConfiguration)(value))
		if err != nil {
			return nil, err
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_Lark{Lark: config}
	case *hi.SlackConfiguration:
		if value == nil || value.ClientID == "" || value.ClientSecret == nil || value.SigningSecret == nil || value.BotToken == nil {
			return nil, invalidHumanInputResponse()
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_Slack{Slack: &v1.SlackIMConfiguration{ClientId: value.ClientID, HasAppToken: value.AppToken != nil}}
	case *hi.DingTalkConfiguration:
		if value == nil || value.CorpID == "" || value.ClientID == "" || value.ClientSecret == nil {
			return nil, invalidHumanInputResponse()
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_DingTalk{DingTalk: &v1.DingTalkIMConfiguration{CorpId: value.CorpID, ClientId: value.ClientID}}
	case *hi.MSTeamsConfiguration:
		if value == nil || value.TenantID == "" || value.ClientID == "" || value.ClientSecret == nil {
			return nil, invalidHumanInputResponse()
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_MsTeams{MsTeams: &v1.MSTeamsIMConfiguration{TenantId: value.TenantID, ClientId: value.ClientID}}
	case *hi.WeComConfiguration:
		if value == nil || value.CorpID == "" || value.AgentID == "" || value.Secret == nil {
			return nil, invalidHumanInputResponse()
		}
		result.ProviderConfiguration = &v1.IMChannelConfiguration_WeCom{WeCom: &v1.WeComIMConfiguration{CorpId: value.CorpID, AgentId: value.AgentID}}
	default:
		return nil, invalidHumanInputResponse()
	}
	return result, nil
}

func feishuLarkConfigurationFromDify(value *hi.FeishuLarkConfiguration) (*v1.FeishuLarkIMConfiguration, error) {
	if value == nil || value.AppID == "" || value.AppSecret == nil {
		return nil, invalidHumanInputResponse()
	}
	return &v1.FeishuLarkIMConfiguration{
		AppId: value.AppID, HasVerificationToken: value.VerificationToken != nil, HasEncryptKey: value.EncryptKey != nil,
	}, nil
}
