package biz

import (
	"context"
	"encoding/json"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"
)

type ModelPluginSchema struct {
	PluginID, Version, Provider string
	ProviderSchema, ModelSchema *structpb.Struct
}

func (u *ModelCredentialJobs) ListModelPlugins(ctx context.Context, id, version, keyword string, offset, limit int) ([]ModelPluginSchema, int, error) {
	identifiers, total, err := u.plugins.ListInstalledModelVersions(ctx, id, version, keyword, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	declarations, err := u.plugins.GetPluginDeclarationsByIdentifiers(ctx, identifiers)
	if err != nil {
		return nil, 0, err
	}
	plugins := make([]ModelPluginSchema, 0, len(identifiers))
	for _, identifier := range identifiers {
		declaration := declarations[identifier]
		if declaration == nil || declaration.Model == nil {
			continue
		}
		pluginID, suffix, ok := strings.Cut(identifier, ":")
		if !ok {
			continue
		}
		pluginVersion, _, _ := strings.Cut(suffix, "@")
		model := declaration.Model
		info := ModelPluginSchema{PluginID: pluginID, Version: pluginVersion, Provider: model.Provider}
		if model.ProviderCredentialSchema != nil {
			info.ProviderSchema, err = publicCredentialSchema(model.ProviderCredentialSchema)
			if err != nil {
				return nil, 0, err
			}
		}
		if model.ModelCredentialSchema != nil {
			info.ModelSchema, err = publicCredentialSchema(model.ModelCredentialSchema)
			if err != nil {
				return nil, 0, err
			}
		}
		plugins = append(plugins, info)
	}
	return plugins, total, nil
}

func publicCredentialSchema(schema any) (*structpb.Struct, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	fields, _ := spec["credential_form_schemas"].([]any)
	for _, entry := range fields {
		field, _ := entry.(map[string]any)
		if field["type"] == "secret-input" {
			delete(field, "default")
		}
	}
	return structpb.NewStruct(spec)
}
