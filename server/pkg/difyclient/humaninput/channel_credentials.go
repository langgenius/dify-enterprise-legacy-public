package humaninput

import (
	"bytes"
	"encoding/json"
	"errors"
)

// CredentialValue is a wire instruction, not a credential merge policy.
// Its zero value is explicit null; unchanged must be requested explicitly.
type CredentialValue struct {
	value     *string
	unchanged bool
}

func Credential(value string) CredentialValue { return CredentialValue{value: &value} }
func ClearCredential() CredentialValue        { return CredentialValue{} }
func KeepCredential() CredentialValue         { return CredentialValue{unchanged: true} }

func (v CredentialValue) MarshalJSON() ([]byte, error) {
	if v.unchanged {
		return []byte(`{"type":"unchanged"}`), nil
	}
	return json.Marshal(v.value)
}

// String prevents accidental formatting of a command from exposing secrets.
func (CredentialValue) String() string { return "[credential]" }

// Credentials is the provider-tagged write payload. Dify expects every field of
// the selected provider to be present, including cleared and unchanged values.
type Credentials interface {
	json.Marshaler
	Provider() Provider
	isCredentials()
}

type FeishuLarkCredentials struct {
	AppID             CredentialValue `json:"app_id"`
	AppSecret         CredentialValue `json:"app_secret"`
	VerificationToken CredentialValue `json:"verification_token"`
	EncryptKey        CredentialValue `json:"encrypt_key"`
}

type FeishuCredentials FeishuLarkCredentials
type LarkCredentials FeishuLarkCredentials

func (FeishuCredentials) isCredentials()     {}
func (FeishuCredentials) Provider() Provider { return ProviderFeishu }
func (LarkCredentials) isCredentials()       {}
func (LarkCredentials) Provider() Provider   { return ProviderLark }

func (c FeishuCredentials) MarshalJSON() ([]byte, error) {
	return marshalFeishuLarkCredentials(c.Provider(), FeishuLarkCredentials(c))
}

func (c LarkCredentials) MarshalJSON() ([]byte, error) {
	return marshalFeishuLarkCredentials(c.Provider(), FeishuLarkCredentials(c))
}

func marshalFeishuLarkCredentials(provider Provider, fields FeishuLarkCredentials) ([]byte, error) {
	return json.Marshal(struct {
		Provider Provider `json:"provider"`
		FeishuLarkCredentials
	}{provider, fields})
}

type SlackCredentials struct {
	ClientID      CredentialValue `json:"client_id"`
	ClientSecret  CredentialValue `json:"client_secret"`
	SigningSecret CredentialValue `json:"signing_secret"`
	BotToken      CredentialValue `json:"bot_token"`
	AppToken      CredentialValue `json:"app_token"`
}

func (SlackCredentials) isCredentials()     {}
func (SlackCredentials) Provider() Provider { return ProviderSlack }

func (c SlackCredentials) MarshalJSON() ([]byte, error) {
	type fields SlackCredentials
	return json.Marshal(struct {
		Provider Provider `json:"provider"`
		fields
	}{c.Provider(), fields(c)})
}

type DingTalkCredentials struct {
	CorpID       CredentialValue `json:"corp_id"`
	ClientID     CredentialValue `json:"client_id"`
	ClientSecret CredentialValue `json:"client_secret"`
}

func (DingTalkCredentials) isCredentials()     {}
func (DingTalkCredentials) Provider() Provider { return ProviderDingTalk }

func (c DingTalkCredentials) MarshalJSON() ([]byte, error) {
	type fields DingTalkCredentials
	return json.Marshal(struct {
		Provider Provider `json:"provider"`
		fields
	}{c.Provider(), fields(c)})
}

type MSTeamsCredentials struct {
	TenantID     CredentialValue `json:"tenant_id"`
	ClientID     CredentialValue `json:"client_id"`
	ClientSecret CredentialValue `json:"client_secret"`
}

func (MSTeamsCredentials) isCredentials()     {}
func (MSTeamsCredentials) Provider() Provider { return ProviderMSTeams }

func (c MSTeamsCredentials) MarshalJSON() ([]byte, error) {
	type fields MSTeamsCredentials
	return json.Marshal(struct {
		Provider Provider `json:"provider"`
		fields
	}{c.Provider(), fields(c)})
}

type WeComCredentials struct {
	CorpID  CredentialValue `json:"corp_id"`
	AgentID CredentialValue `json:"agent_id"`
	Secret  CredentialValue `json:"secret"`
}

func (WeComCredentials) isCredentials()     {}
func (WeComCredentials) Provider() Provider { return ProviderWeCom }

func (c WeComCredentials) MarshalJSON() ([]byte, error) {
	type fields WeComCredentials
	return json.Marshal(struct {
		Provider Provider `json:"provider"`
		fields
	}{c.Provider(), fields(c)})
}

type Redacted struct{}

func (*Redacted) UnmarshalJSON(data []byte) error {
	var marker struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &marker); err != nil || marker.Type != "redacted" {
		return errors.New("invalid credential projection")
	}
	return nil
}

// Configuration is the redacted read projection selected by Dify's provider tag.
type Configuration interface {
	Provider() Provider
	isConfiguration()
}

type FeishuLarkConfiguration struct {
	AppID             string    `json:"app_id"`
	AppSecret         *Redacted `json:"app_secret"`
	VerificationToken *Redacted `json:"verification_token"`
	EncryptKey        *Redacted `json:"encrypt_key"`
}

type FeishuConfiguration FeishuLarkConfiguration
type LarkConfiguration FeishuLarkConfiguration

func (*FeishuConfiguration) isConfiguration()   {}
func (*FeishuConfiguration) Provider() Provider { return ProviderFeishu }
func (*LarkConfiguration) isConfiguration()     {}
func (*LarkConfiguration) Provider() Provider   { return ProviderLark }

type SlackConfiguration struct {
	ClientID      string    `json:"client_id"`
	ClientSecret  *Redacted `json:"client_secret"`
	SigningSecret *Redacted `json:"signing_secret"`
	BotToken      *Redacted `json:"bot_token"`
	AppToken      *Redacted `json:"app_token"`
}

func (*SlackConfiguration) isConfiguration()   {}
func (*SlackConfiguration) Provider() Provider { return ProviderSlack }

type DingTalkConfiguration struct {
	CorpID       string    `json:"corp_id"`
	ClientID     string    `json:"client_id"`
	ClientSecret *Redacted `json:"client_secret"`
}

func (*DingTalkConfiguration) isConfiguration()   {}
func (*DingTalkConfiguration) Provider() Provider { return ProviderDingTalk }

type MSTeamsConfiguration struct {
	TenantID     string    `json:"tenant_id"`
	ClientID     string    `json:"client_id"`
	ClientSecret *Redacted `json:"client_secret"`
}

func (*MSTeamsConfiguration) isConfiguration()   {}
func (*MSTeamsConfiguration) Provider() Provider { return ProviderMSTeams }

type WeComConfiguration struct {
	CorpID  string    `json:"corp_id"`
	AgentID string    `json:"agent_id"`
	Secret  *Redacted `json:"secret"`
}

func (*WeComConfiguration) isConfiguration()   {}
func (*WeComConfiguration) Provider() Provider { return ProviderWeCom }

func (d *ChannelDetail) UnmarshalJSON(data []byte) error {
	var wire struct {
		Summary     *Channel        `json:"summary"`
		Credentials json.RawMessage `json:"credentials"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return ErrInvalidResponse
	}
	configuration, err := decodeConfiguration(wire.Credentials)
	if err != nil {
		return err
	}
	*d = ChannelDetail{Summary: wire.Summary, Credentials: configuration}
	return nil
}

type configurationTag struct {
	Provider Provider `json:"provider"`
}

func decodeConfiguration(data json.RawMessage) (Configuration, error) {
	var tag configurationTag
	if err := json.Unmarshal(data, &tag); err != nil {
		return nil, ErrInvalidResponse
	}

	var configuration Configuration
	var wire any
	switch tag.Provider {
	case ProviderFeishu:
		value := &FeishuConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*FeishuConfiguration
		}{FeishuConfiguration: value}
	case ProviderLark:
		value := &LarkConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*LarkConfiguration
		}{LarkConfiguration: value}
	case ProviderSlack:
		value := &SlackConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*SlackConfiguration
		}{SlackConfiguration: value}
	case ProviderDingTalk:
		value := &DingTalkConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*DingTalkConfiguration
		}{DingTalkConfiguration: value}
	case ProviderMSTeams:
		value := &MSTeamsConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*MSTeamsConfiguration
		}{MSTeamsConfiguration: value}
	case ProviderWeCom:
		value := &WeComConfiguration{}
		configuration = value
		wire = &struct {
			configurationTag
			*WeComConfiguration
		}{WeComConfiguration: value}
	default:
		return nil, ErrInvalidResponse
	}
	// A credential projection only admits fields belonging to its provider.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(wire); err != nil {
		return nil, ErrInvalidResponse
	}
	return configuration, nil
}
