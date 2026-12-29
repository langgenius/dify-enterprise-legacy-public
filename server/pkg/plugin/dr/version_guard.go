package dr

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindesiredconfig"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindesiredstate"
)

// RegisterHooks attaches version-invariant hooks to the plugin ent client.
// Call this after creating the ent client but before any repo operations.
func RegisterHooks(client *plugin_ent.Client) {
	client.PluginDesiredState.Use(DesiredStateGenerationGuard())
	client.PluginDesiredConfig.Use(DesiredConfigVersionGuard())
}

// specFields are fields on PluginDesiredState whose mutation requires a
// generation increment. updated_at and created_at are excluded because
// they are bookkeeping fields managed by ent defaults.
var specFields = map[string]bool{
	plugindesiredstate.FieldImageRef:     true,
	plugindesiredstate.FieldRestartNonce: true,
	plugindesiredstate.FieldDeletedAt:    true,
	plugindesiredstate.FieldPluginUID:    true,
	plugindesiredstate.FieldDisplayName:  true,
	plugindesiredstate.FieldBuilder:      true,
}

// DesiredStateGenerationGuard returns an ent hook that rejects any Update /
// UpdateOne on PluginDesiredState that mutates a spec field without also
// incrementing generation via AddGeneration.
func DesiredStateGenerationGuard() ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !m.Op().Is(ent.OpUpdate | ent.OpUpdateOne) {
				return next.Mutate(ctx, m)
			}
			hasSpec := false
			for _, f := range m.Fields() {
				if specFields[f] {
					hasSpec = true
					break
				}
			}
			// Also treat ClearDeletedAt (un-soft-delete) as a spec change.
			if !hasSpec {
				for _, f := range m.ClearedFields() {
					if f == plugindesiredstate.FieldDeletedAt || f == plugindesiredstate.FieldImageRef {
						hasSpec = true
						break
					}
				}
			}
			if hasSpec {
				if _, ok := m.AddedField(plugindesiredstate.FieldGeneration); !ok {
					return nil, fmt.Errorf("invariant violation: spec mutation on PluginDesiredState without generation increment")
				}
			}
			return next.Mutate(ctx, m)
		})
	}
}

// configContentFields are fields on PluginDesiredConfig whose mutation
// requires a config_version increment.
var configContentFields = map[string]bool{
	plugindesiredconfig.FieldEnvJSON:      true,
	plugindesiredconfig.FieldResourceJSON: true,
	plugindesiredconfig.FieldReplica:      true,
	plugindesiredconfig.FieldDeletedAt:    true,
}

// DesiredConfigVersionGuard returns an ent hook that rejects any Update /
// UpdateOne on PluginDesiredConfig that mutates a content field without also
// incrementing config_version via AddConfigVersion.
func DesiredConfigVersionGuard() ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !m.Op().Is(ent.OpUpdate | ent.OpUpdateOne) {
				return next.Mutate(ctx, m)
			}
			hasContent := false
			for _, f := range m.Fields() {
				if configContentFields[f] {
					hasContent = true
					break
				}
			}
			if !hasContent {
				if slices.Contains(m.ClearedFields(), plugindesiredconfig.FieldDeletedAt) {
					hasContent = true
				}
			}
			if hasContent {
				if _, ok := m.AddedField(plugindesiredconfig.FieldConfigVersion); !ok {
					return nil, fmt.Errorf("invariant violation: content mutation on PluginDesiredConfig without config_version increment")
				}
			}
			return next.Mutate(ctx, m)
		})
	}
}
