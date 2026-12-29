package handler

import (
	"errors"
	"maps"

	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

func secretFieldNames(schemas []plugin_entities.ModelProviderCredentialFormSchema) []string {
	names := make([]string, 0)
	for _, schema := range schemas {
		if schema.Type == plugin_entities.FORM_TYPE_SECRET_INPUT {
			names = append(names, schema.Variable)
		}
	}
	return names
}

func keepFormFields(args map[string]any, schemas []plugin_entities.ModelProviderCredentialFormSchema) map[string]any {
	if len(schemas) == 0 {
		kept := make(map[string]any, len(args))
		maps.Copy(kept, args)
		return kept
	}

	kept := make(map[string]any, len(schemas))
	for _, schema := range schemas {
		if value, ok := args[schema.Variable]; ok {
			kept[schema.Variable] = value
		}
	}
	return kept
}

func validateAndStoreReturned(
	credential *pc.Credential,
	schemas []plugin_entities.ModelProviderCredentialFormSchema,
	validate func(args map[string]any) (*types.ValidateCredentialsResult, error),
) error {
	filtered := keepFormFields(credential.PluginArgs, schemas)

	result, err := validate(filtered)
	if errors.Is(err, daemonclientErrors.ErrModelCredentialUnauthorized) {
		return pcerrors.ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if !result.Result {
		return pcerrors.ErrInvalidCredentials
	}

	maps.Copy(filtered, result.Credentials)
	credential.PluginArgs = filtered
	return nil
}
