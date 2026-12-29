package biz

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pccredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type fakeCredentialCommonUsecase struct {
	pc.CredentialCommonUsecase
	getFunc func(ctx context.Context, id string) (*pc.Credential, error)
}

func (f *fakeCredentialCommonUsecase) Get(ctx context.Context, id string) (*pc.Credential, error) {
	return f.getFunc(ctx, id)
}

func TestUpdateCredential_GetErrors(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("credential not found from repo returns 404 CREDENTIAL_NOT_FOUND", func(t *testing.T) {
		uc := &CredentialUsecase{
			credentialUsecase: &fakeCredentialCommonUsecase{
				getFunc: func(ctx context.Context, id string) (*pc.Credential, error) {
					return nil, pccredential.ErrCredentialNotFound
				},
			},
			logger: logger,
		}
		err := uc.UpdateCredential(context.Background(), &pc.Credential{
			ID:          "38aff278-6fc6-4ce0-a625-4b6637d50b8c",
			DisplayName: "missing",
		})
		require.Error(t, err)
		se := kratoserrors.FromError(err)
		assert.Equal(t, int32(404), se.Code)
		assert.Equal(t, v1.ErrorReason_CREDENTIAL_NOT_FOUND.String(), se.Reason)
	})

	t.Run("ent not found returns 404 CREDENTIAL_NOT_FOUND", func(t *testing.T) {
		uc := &CredentialUsecase{
			credentialUsecase: &fakeCredentialCommonUsecase{
				getFunc: func(ctx context.Context, id string) (*pc.Credential, error) {
					return nil, &ent.NotFoundError{}
				},
			},
			logger: logger,
		}
		err := uc.UpdateCredential(context.Background(), &pc.Credential{
			ID:          "38aff278-6fc6-4ce0-a625-4b6637d50b8c",
			DisplayName: "missing",
		})
		require.Error(t, err)
		se := kratoserrors.FromError(err)
		assert.Equal(t, int32(404), se.Code)
		assert.Equal(t, v1.ErrorReason_CREDENTIAL_NOT_FOUND.String(), se.Reason)
	})

	t.Run("unexpected error is propagated without nil dereference", func(t *testing.T) {
		wantErr := errors.New("db unavailable")
		uc := &CredentialUsecase{
			credentialUsecase: &fakeCredentialCommonUsecase{
				getFunc: func(ctx context.Context, id string) (*pc.Credential, error) {
					return nil, wantErr
				},
			},
			logger: logger,
		}
		err := uc.UpdateCredential(context.Background(), &pc.Credential{
			ID:          "38aff278-6fc6-4ce0-a625-4b6637d50b8c",
			DisplayName: "missing",
		})
		assert.ErrorIs(t, err, wantErr)
	})
}

func TestValidateCustomerModelType(t *testing.T) {
	tests := []struct {
		name         string
		generalModel v1.GeneralModel
		modelType    string
		wantErr      bool
	}{
		{"non-customer empty", v1.GeneralModel_GENERAL_MODEL_GENERAL, "", false},
		{"non-customer unspecified empty", v1.GeneralModel_GENERAL_MODEL_UNSPECIFIED, "", false},
		{"non-customer populated rejected", v1.GeneralModel_GENERAL_MODEL_GENERAL, "llm", true},
		{"non-customer canary rejected", v1.GeneralModel_GENERAL_MODEL_GENERAL, "llm;sleep 5;#", true},
		{"customer llm", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "llm", false},
		{"customer text-embedding", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text-embedding", false},
		{"customer rerank", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "rerank", false},
		{"customer speech2text", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "speech2text", false},
		{"customer tts", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "tts", false},
		{"customer moderation", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "moderation", false},
		{"customer empty", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "", true},
		{"customer origin form", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text-generation", true},
		{"customer canary", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "llm;sleep 5;#", true},
		{"customer text2img", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "text2img", true},
		{"customer multimodal-embedding", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "multimodal-embedding", true},
		{"customer whitespace prefix", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, " llm", true},
		{"customer uppercase", v1.GeneralModel_GENERAL_MODEL_CUSTOMER, "LLM", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCustomerModelType(&pc.Credential{
				GeneralModel:      tc.generalModel,
				CustomerModelType: plugin_entities.ModelType(tc.modelType),
			})
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
