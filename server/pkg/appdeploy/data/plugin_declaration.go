package data

import (
	"context"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	pmv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/pluginmanagerclient"
)

type pluginClient interface {
	Tool(context.Context, uuid.UUID, string) (*pmv1.GetInstalledToolReply, error)
	Model(context.Context, uuid.UUID, string) (*pmv1.GetInstalledModelReply, error)
}

type pluginDeclarations struct {
	client pluginClient
}

func NewPluginManagerClient(c *conf.Server) (*pluginmanagerclient.Client, func(), error) {
	enterpriseConfig := c.GetEnterprise()
	timeoutConfig := enterpriseConfig.GetPluginManagerClientTimeout()
	var timeout time.Duration
	if timeoutConfig != nil {
		timeout = timeoutConfig.AsDuration()
	}
	client, err := pluginmanagerclient.New(pluginmanagerclient.Config{
		Endpoint: enterpriseConfig.GetPluginManagerHttpAddr(),
		APIKey:   enterpriseConfig.GetPluginManagerInnerApiSecretKey(),
		Timeout:  timeout,
	})
	if err != nil {
		return nil, nil, err
	}
	return client, client.Close, nil
}

func NewPluginDeclarations(client *pluginmanagerclient.Client) biz.PluginDeclarations {
	return newPluginDeclarations(client)
}

func newPluginDeclarations(client pluginClient) *pluginDeclarations {
	return &pluginDeclarations{client: client}
}

func (d *pluginDeclarations) Tool(ctx context.Context, tenantID uuid.UUID, provider dsl.ProviderIdentity) (*biz.ToolDeclaration, error) {
	reply, err := d.client.Tool(ctx, tenantID, provider.PluginID)
	if err != nil {
		return nil, err
	}
	item, ok := findByProviderName(provider, reply.GetData())
	if !ok {
		return nil, nil
	}
	return &biz.ToolDeclaration{
		ProviderID:                provider.FullID,
		ProviderName:              provider.ProviderName,
		HasCredentialsSchema:      valueHasContent(item.GetCredentialsSchema()),
		HasOAuthCredentialsSchema: valueHasContent(item.GetOauthSchema()),
		Icon:                      item.GetIcon(),
		IconDark:                  item.GetIconDark(),
	}, nil
}

func (d *pluginDeclarations) Model(ctx context.Context, tenantID uuid.UUID, provider dsl.ProviderIdentity) (*biz.ModelDeclaration, error) {
	reply, err := d.client.Model(ctx, tenantID, provider.PluginID)
	if err != nil {
		return nil, err
	}
	item, ok := findByProviderName(provider, reply.GetData())
	if !ok {
		return nil, nil
	}
	return &biz.ModelDeclaration{
		PluginUniqueIdentifier:      item.GetPluginUniqueIdentifier(),
		ProviderID:                  provider.FullID,
		ProviderName:                provider.ProviderName,
		SupportedModelTypes:         stringSliceFromValue(item.GetSupportedModelTypes()),
		HasProviderCredentialSchema: credentialSchemaHasForms(item.GetProviderCredentialSchema()),
		HasModelCredentialSchema:    credentialSchemaHasForms(item.GetModelCredentialSchema()),
		Icon:                        item.GetIcon(),
		IconDark:                    item.GetIconDark(),
	}, nil
}

func findByProviderName[T interface{ GetProviderName() string }](provider dsl.ProviderIdentity, items []T) (T, bool) {
	for _, item := range items {
		if isNilItem(item) {
			continue
		}
		if item.GetProviderName() == provider.ProviderName {
			return item, true
		}
	}
	var zero T
	return zero, false
}

func isNilItem[T any](item T) bool {
	v := reflect.ValueOf(item)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func credentialSchemaHasForms(v *structpb.Value) bool {
	if v == nil {
		return false
	}
	if obj, ok := v.AsInterface().(map[string]any); ok {
		for _, key := range []string{"credential_form_schemas", "credentialFormSchemas"} {
			if forms, ok := obj[key]; ok {
				return interfaceHasContent(forms)
			}
		}
	}
	return valueHasContent(v)
}

func valueHasContent(v *structpb.Value) bool {
	if v == nil {
		return false
	}
	return interfaceHasContent(v.AsInterface())
}

func interfaceHasContent(v any) bool {
	switch item := v.(type) {
	case nil:
		return false
	case []any:
		return len(item) > 0
	case map[string]any:
		return len(item) > 0
	case string:
		return strings.TrimSpace(item) != ""
	default:
		return true
	}
}

func stringSliceFromValue(v *structpb.Value) []string {
	if v == nil {
		return nil
	}
	raw, ok := v.AsInterface().([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, ok := item.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}
