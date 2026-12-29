package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
)

func TestToGetCredentialReply_PreservesType(t *testing.T) {
	for _, credType := range []v1.CredentialType{
		v1.CredentialType_CREDENTIAL_TYPE_PLUGIN,
		v1.CredentialType_CREDENTIAL_TYPE_MODEL,
	} {
		t.Run(credType.String(), func(t *testing.T) {
			reply, err := toGetCredentialReply(&pc.Credential{
				ID:              "cred-1",
				DisplayName:     "test-cred",
				PluginID:        "langgenius/github",
				PluginArgs:      map[string]any{"access_tokens": "********"},
				CustomModelArgs: map[string]any{},
				Type:            credType,
			})
			require.NoError(t, err)
			assert.Equal(t, credType, reply.Type)
		})
	}
}

func TestToGetCredentialReply_ModelArguments(t *testing.T) {
	custom := map[string]any{"model": "deepseek-chat", "model_type": "llm"}
	for _, tc := range []struct {
		name string
		kind v1.GeneralModel
		args map[string]any
		want map[string]any
	}{
		{"legacy provider with null arguments", v1.GeneralModel_GENERAL_MODEL_GENERAL, nil, map[string]any{}},
		{"provider with empty arguments", v1.GeneralModel_GENERAL_MODEL_GENERAL, map[string]any{}, map[string]any{}},
		{"custom model", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, custom, custom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			masked := map[string]any{"api_key": "********"}
			reply, err := toGetCredentialReply(&pc.Credential{
				Type:            v1.CredentialType_CREDENTIAL_TYPE_MODEL,
				GeneralModel:    tc.kind,
				PluginArgs:      masked,
				CustomModelArgs: tc.args,
			})
			require.NoError(t, err)
			require.NotNil(t, reply.CustomModelArgs)
			assert.Equal(t, tc.want, reply.CustomModelArgs.AsMap())
			assert.Equal(t, masked, reply.PluginArgs.AsMap())
		})
	}
}

func TestToGetCredentialReply_PreservesMissingPluginArguments(t *testing.T) {
	reply, err := toGetCredentialReply(&pc.Credential{Type: v1.CredentialType_CREDENTIAL_TYPE_PLUGIN})
	require.NoError(t, err)
	assert.Nil(t, reply.PluginArgs)
	assert.Nil(t, reply.CustomModelArgs)
}

func TestValidateCustomerModelType(t *testing.T) {
	tests := []struct {
		name         string
		generalModel v1.GeneralModel
		modelType    string
		wantErr      bool
	}{
		{"non-customer skips validation", v1.GeneralModel_GENERAL_MODEL_GENERAL, "anything;sleep 5;#", false},
		{"non-customer empty skipped", v1.GeneralModel_GENERAL_MODEL_UNSPECIFIED, "", false},
		{"customer llm accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "llm", false},
		{"customer text-embedding accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text-embedding", false},
		{"customer rerank accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "rerank", false},
		{"customer speech2text accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "speech2text", false},
		{"customer tts accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "tts", false},
		{"customer moderation accepted", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "moderation", false},
		{"customer empty rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "", true},
		{"customer origin form rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text-generation", true},
		{"customer injection canary rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "llm;sleep 5;#", true},
		{"customer unknown type rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text2img", true},
		{"customer multimodal-embedding rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "multimodal-embedding", true},
		{"customer whitespace prefix rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, " llm", true},
		{"customer uppercase rejected", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "LLM", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCustomerModelType(tc.generalModel, tc.modelType)
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
