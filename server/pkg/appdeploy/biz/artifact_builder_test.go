package biz

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type builderWorkflowAppMetadataRepo struct {
	metadata *WorkflowAppMetadata
	byApp    map[uuid.UUID]*WorkflowAppMetadata
	getCount map[uuid.UUID]int
}

func (r builderWorkflowAppMetadataRepo) Get(
	_ context.Context,
	_, appID uuid.UUID,
) (*WorkflowAppMetadata, error) {
	if r.getCount != nil {
		r.getCount[appID]++
	}
	if metadata, ok := r.byApp[appID]; ok {
		return metadata, nil
	}
	if r.metadata != nil {
		return r.metadata, nil
	}
	return &WorkflowAppMetadata{Name: "demo", Mode: "workflow"}, nil
}

type builderPublishedReader struct {
	workflow.PublishedReader
	byID map[uuid.UUID]*workflow.DifyWorkflow
}

func (r builderPublishedReader) GetPublished(_ context.Context, _, _, workflowID uuid.UUID) (*workflow.DifyWorkflow, error) {
	wf, ok := r.byID[workflowID]
	if !ok {
		return nil, workflow.ErrWorkflowNotFound
	}
	return wf, nil
}

type builderExporter struct {
	dslByWorkflow map[uuid.UUID][]byte
}

func (e builderExporter) ExportApp(_ context.Context, cmd dsl.ExportAppCmd) (*dsl.ExportedApp, error) {
	return &dsl.ExportedApp{DSL: e.dslByWorkflow[cmd.WorkflowID]}, nil
}

type builderWorkflowToolProviders struct {
	byProvider   map[uuid.UUID]*WorkflowToolProvider
	resolveCount map[uuid.UUID]int
}

func (p builderWorkflowToolProviders) Resolve(
	_ context.Context,
	_, providerID uuid.UUID,
) (*WorkflowToolProvider, error) {
	if p.resolveCount != nil {
		p.resolveCount[providerID]++
	}
	provider, ok := p.byProvider[providerID]
	if !ok {
		return nil, ErrWorkflowToolProviderNotFound
	}
	return provider, nil
}

type builderDeclarations struct{}

func (builderDeclarations) Tool(
	context.Context,
	uuid.UUID,
	dsl.ProviderIdentity,
) (*ToolDeclaration, error) {
	return &ToolDeclaration{
		ProviderID:           "langgenius/google/google",
		HasCredentialsSchema: true,
	}, nil
}

func (builderDeclarations) Model(
	_ context.Context,
	_ uuid.UUID,
	provider dsl.ProviderIdentity,
) (*ModelDeclaration, error) {
	return &ModelDeclaration{
		ProviderID:                  provider.FullID,
		SupportedModelTypes:         []string{"llm"},
		HasProviderCredentialSchema: true,
	}, nil
}

func TestWorkflowBuilderBuildSanitizesRuntimeBoundValuesBeforeDigest(t *testing.T) {
	firstVersionID, secondVersionID := uuid.New(), uuid.New()
	firstDSL := []byte("app:\n  name: demo\nworkflow:\n  environment_variables:\n    - name: API_KEY\n      value: sk-secret\n      value_type: secret\n    - name: REGION\n      value: us\n      value_type: string\n  graph:\n    nodes:\n      - id: start-1\n        data:\n          type: start\n      - id: tool-1\n        data:\n          type: tool\n          provider_id: langgenius/google/google\n          provider_type: plugin\n          tool_name: search\n          credential_id: source-credential-first\n")
	secondDSL := []byte(strings.Replace(
		string(firstDSL),
		"source-credential-first",
		"source-credential-second",
		1,
	))
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			firstVersionID:  {ID: firstVersionID.String(), AppType: workflow.TypeWorkflow, Version: "v1", MarkedName: "first"},
			secondVersionID: {ID: secondVersionID.String(), AppType: workflow.TypeWorkflow, Version: "v2", MarkedName: "second", MarkedComment: "same content"},
		}},
		builderExporter{dslByWorkflow: map[uuid.UUID][]byte{
			firstVersionID:  firstDSL,
			secondVersionID: secondDSL,
		}},
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		builderWorkflowToolProviders{},
		builderWorkflowAppMetadataRepo{metadata: &WorkflowAppMetadata{
			Name: "demo", Mode: "workflow", Icon: "G", IconBackground: "#E4FBCC", IconType: "emoji",
		}},
	)

	first, err := builder.Build(t.Context(), uuid.New(), uuid.New(), firstVersionID)
	require.NoError(t, err)
	second, err := builder.Build(t.Context(), uuid.New(), uuid.New(), secondVersionID)
	require.NoError(t, err)

	require.Equal(t, firstVersionID, first.SourceVersionID)
	require.Equal(t, secondVersionID, second.SourceVersionID)
	require.Equal(t, appdeploy.KindWorkflow, first.Artifact.Kind)
	require.Equal(t, "sk-secret", first.ConfiguredValues["API_KEY"])
	require.Equal(t, "us", first.ConfiguredValues["REGION"])
	require.Len(t, first.Artifact.EnvVars, 2)
	require.Equal(t, "API_KEY", first.Artifact.EnvVars[0].Key)
	require.Equal(t, appdeploy.EnvVarValueTypeSecret, first.Artifact.EnvVars[0].ValueType)
	require.NotContains(t, string(first.Artifact.DSL), "sk-secret")
	require.NotContains(t, string(first.Artifact.DSL), "source-credential-first")
	require.NotContains(t, string(second.Artifact.DSL), "source-credential-second")
	require.Contains(t, string(first.Artifact.DSL), "langgenius/google/google")
	require.Contains(t, string(first.Artifact.DSL), "tool_name: search")
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "langgenius/google/google",
		Category:   appdeploy.PluginCategoryTool,
	}}, first.Artifact.CredentialSlots)
	require.Equal(t, first.Artifact.ComputeDSLHash(), first.Artifact.DSLHash)
	require.Empty(t, first.Artifact.Digest)
	require.Equal(t, WorkflowScope{
		AppID:          first.WorkflowScopes[rootTemplateID].AppID,
		WorkflowID:     firstVersionID,
		Name:           "demo",
		Icon:           "G",
		IconBackground: "#E4FBCC",
		IconType:       "emoji",
		Root:           true,
	}, first.WorkflowScopes[rootTemplateID])
	require.Equal(t, first.Artifact.ComputeDigest(), second.Artifact.ComputeDigest(),
		"source credential ids must not affect artifact deduplication")
}

func TestWorkflowBuilderRejectsInvalidEnvironmentVariableValueTypes(t *testing.T) {
	for name, valueType := range map[string]string{
		"empty":   "",
		"unknown": "object",
	} {
		t.Run(name, func(t *testing.T) {
			versionID := uuid.New()
			builder := NewWorkflowBuilder(
				builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
					versionID: {ID: versionID.String(), AppType: workflow.TypeWorkflow, Version: "v1"},
				}},
				builderExporter{dslByWorkflow: map[uuid.UUID][]byte{
					versionID: []byte(fmt.Sprintf(
						"app:\n  name: demo\nworkflow:\n  environment_variables:\n"+
							"    - name: CONFIG\n      value_type: %q\n  graph:\n    nodes: []\n",
						valueType,
					)),
				}},
				NewRuntimeRequirementsBuilder(builderDeclarations{}),
				builderWorkflowToolProviders{},
				builderWorkflowAppMetadataRepo{},
			)

			_, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)

			require.ErrorIs(t, err, ErrInvalidArgument)
			require.Contains(t, err.Error(), "environment variable \"CONFIG\"")
		})
	}
}

func TestWorkflowBuilderBuildsAdvancedChatAsAChatflowArtifact(t *testing.T) {
	versionID := uuid.New()
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			versionID: {ID: versionID.String(), AppType: workflow.TypeChat, Version: "v1"},
		}},
		builderExporter{dslByWorkflow: map[uuid.UUID][]byte{
			versionID: []byte("app:\n  name: demo\nworkflow:\n  graph:\n    nodes:\n      - id: start-1\n        data:\n          type: start\n      - id: answer-1\n        data:\n          type: answer\n"),
		}},
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		builderWorkflowToolProviders{},
		builderWorkflowAppMetadataRepo{metadata: &WorkflowAppMetadata{Name: "demo", Mode: "advanced-chat"}},
	)

	build, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)

	require.NoError(t, err)
	require.Equal(t, appdeploy.KindChatflow, build.Artifact.Kind)
}

func TestWorkflowBuilderRejectsModesThisChannelCannotServe(t *testing.T) {
	for _, mode := range []string{"chat", "agent-chat", "completion"} {
		t.Run(mode, func(t *testing.T) {
			builder := NewWorkflowBuilder(nil, nil, nil, nil, builderWorkflowAppMetadataRepo{
				metadata: &WorkflowAppMetadata{Mode: mode},
			})

			_, err := builder.Build(t.Context(), uuid.New(), uuid.New(), uuid.New())

			require.ErrorIs(t, err, ErrAppModeUnsupported)
		})
	}
}

func TestWorkflowBuilderRejectsAModeThatDisagreesWithThePublishedRow(t *testing.T) {
	versionID := uuid.New()
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			versionID: {ID: versionID.String(), AppType: workflow.TypeWorkflow, Version: "v1"},
		}},
		builderExporter{},
		nil,
		nil,
		builderWorkflowAppMetadataRepo{metadata: &WorkflowAppMetadata{Mode: "advanced-chat"}},
	)

	_, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)

	require.ErrorIs(t, err, ErrSourceTypeMismatch)
}

func TestNodeMemoryMessageLimit(t *testing.T) {
	tests := map[string]struct {
		node dsl.NodeRef
		want int
	}{
		"an llm honours the window it turned on": {
			node: memoryNode("llm", true, new(30)),
			want: 30,
		},
		"an llm with the window off replays up to dify's ceiling": {
			node: memoryNode("llm", false, new(30)),
			want: 500,
		},
		"a window wider than the ceiling is clamped to it": {
			node: memoryNode("llm", true, new(900)),
			want: 500,
		},
		"a window of no size is a window dify never applies": {
			node: memoryNode("llm", true, new(0)),
			want: 500,
		},
		"a memory block without a window replays up to the ceiling": {
			node: memoryNode("llm", false, nil),
			want: 500,
		},
		"a question classifier honours its window even while it is off": {
			node: memoryNode("question-classifier", false, new(12)),
			want: 12,
		},
		"a parameter extractor honours its window even while it is off": {
			node: memoryNode("parameter-extractor", false, new(7)),
			want: 7,
		},
		"an llm without memory reads no history": {
			node: dsl.NodeRef{ID: "llm-1", Type: "llm"},
			want: 0,
		},
		"a node type that never reads memory is ignored": {
			node: memoryNode("agent", true, new(40)),
			want: 0,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, nodeMemoryMessageLimit(test.node))
		})
	}
}

func TestGraphMemoryMessageLimitKeepsTheDeepestWindow(t *testing.T) {
	require.Equal(t, 40, graphMemoryMessageLimit([]dsl.NodeRef{
		memoryNode("llm", true, new(10)),
		memoryNode("question-classifier", true, new(40)),
		{ID: "answer-1", Type: "answer"},
	}))
	require.Zero(t, graphMemoryMessageLimit([]dsl.NodeRef{{ID: "answer-1", Type: "answer"}}))
}

func TestWorkflowBuilderFreezesTheDeepestMemoryWindowInTheGraph(t *testing.T) {
	versionID := uuid.New()
	// The llm inside the iteration is a child node of the container and still
	// sits in the same flat node list, so the scan has to reach it.
	chatflowDSL := []byte(`app:
  name: demo
workflow:
  graph:
    nodes:
      - id: start-1
        data:
          type: start
      - id: llm-1
        data:
          type: llm
          memory:
            window:
              enabled: true
              size: 8
      - id: llm-2
        data:
          type: llm
          memory:
            window:
              enabled: true
              size: 64
      - id: answer-1
        data:
          type: answer
`)
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			versionID: {ID: versionID.String(), AppType: workflow.TypeChat, Version: "v1"},
		}},
		builderExporter{dslByWorkflow: map[uuid.UUID][]byte{versionID: chatflowDSL}},
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		builderWorkflowToolProviders{},
		builderWorkflowAppMetadataRepo{metadata: &WorkflowAppMetadata{Name: "demo", Mode: "advanced-chat"}},
	)

	build, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)

	require.NoError(t, err)
	require.Equal(t, 64, build.MemoryMessageLimit)
}

func memoryNode(nodeType string, enabled bool, size *int) dsl.NodeRef {
	return dsl.NodeRef{
		ID:     nodeType + "-1",
		Type:   nodeType,
		Memory: &dsl.NodeMemory{WindowEnabled: enabled, WindowSize: size},
	}
}

func TestGraphFilePolicy(t *testing.T) {
	tests := map[string]struct {
		parsed *dsl.ParsedApp
		want   appdeploy.FilePolicy
	}{
		"an app with no file upload section allows no system files": {
			parsed: &dsl.ParsedApp{},
			want:   appdeploy.FilePolicy{},
		},
		"a disabled section keeps its settings out of the policy": {
			parsed: &dsl.ParsedApp{FileUpload: &dsl.FileUploadFeature{
				Enabled:      false,
				NumberLimits: new(9),
				AllowedTypes: []string{"image"},
			}},
			want: appdeploy.FilePolicy{},
		},
		"an enabled section without a limit falls back to dify's image default": {
			parsed: &dsl.ParsedApp{FileUpload: &dsl.FileUploadFeature{
				Enabled:        true,
				AllowedTypes:   []string{"image", "custom"},
				AllowedMethods: []string{"local_file"},
			}},
			want: appdeploy.FilePolicy{
				Enabled:           true,
				ImageNumberLimits: 3,
				AllowedTypes:      []string{"image", "custom"},
				AllowedMethods:    []string{"local_file"},
			},
		},
		"a declared limit bounds both the total and the images": {
			parsed: &dsl.ParsedApp{FileUpload: &dsl.FileUploadFeature{
				Enabled:      true,
				NumberLimits: new(6),
			}},
			want: appdeploy.FilePolicy{Enabled: true, NumberLimits: 6, ImageNumberLimits: 6},
		},
		"file variables carry their own rules while other inputs are only named": {
			parsed: &dsl.ParsedApp{InputVariables: []dsl.InputVariableRef{
				{Name: "topic", Type: "text-input", MaxLength: new(48)},
				{Name: "cover", Type: "file", AllowedTypes: []string{"image"}},
				{Name: "attachments", Type: "file-list", MaxLength: new(4), AllowedExtensions: []string{".zip"}},
				{Name: "payload", Type: "json_object"},
				{Name: "", Type: "file"},
			}},
			want: appdeploy.FilePolicy{
				FileVariables: []appdeploy.FileVariablePolicy{
					{Name: "cover", AllowedTypes: []string{"image"}},
					{Name: "attachments", List: true, MaxLength: 4, AllowedExtensions: []string{".zip"}},
				},
				PlainVariables: []string{"topic"},
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, graphFilePolicy(test.parsed))
		})
	}
}

func TestWorkflowBuilderFreezesTheFilePolicy(t *testing.T) {
	versionID := uuid.New()
	workflowDSL := []byte(`app:
  name: demo
workflow:
  features:
    file_upload:
      enabled: true
      number_limits: 5
      allowed_file_types:
        - image
      allowed_file_upload_methods:
        - local_file
  graph:
    nodes:
      - id: start-1
        data:
          type: start
          variables:
            - variable: attachments
              type: file-list
              max_length: 2
              allowed_file_types:
                - custom
              allowed_file_extensions:
                - .zip
      - id: end-1
        data:
          type: end
`)
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			versionID: {ID: versionID.String(), AppType: workflow.TypeWorkflow, Version: "v1"},
		}},
		builderExporter{dslByWorkflow: map[uuid.UUID][]byte{versionID: workflowDSL}},
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		builderWorkflowToolProviders{},
		builderWorkflowAppMetadataRepo{},
	)

	build, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)

	require.NoError(t, err)
	require.Equal(t, appdeploy.FilePolicy{
		Enabled:           true,
		NumberLimits:      5,
		ImageNumberLimits: 5,
		AllowedTypes:      []string{"image"},
		AllowedMethods:    []string{"local_file"},
		FileVariables: []appdeploy.FileVariablePolicy{{
			Name:              "attachments",
			List:              true,
			MaxLength:         2,
			AllowedTypes:      []string{"custom"},
			AllowedExtensions: []string{".zip"},
		}},
	}, build.FilePolicy)
}

// workflowToolTree publishes workflows reachable through workflow tool nodes,
// so a test only has to say who calls whom. Provider ids are handed out first
// and graphs rendered afterwards, because a caller's DSL names its callee's
// provider.
type workflowToolTree struct {
	providers builderWorkflowToolProviders
	exporter  builderExporter
	published map[string]uuid.UUID
	provider  map[string]uuid.UUID
	calls     map[string][]string
	custom    map[string][]byte
	order     []string
}

func newWorkflowToolTree(names ...string) *workflowToolTree {
	tree := &workflowToolTree{
		providers: builderWorkflowToolProviders{byProvider: map[uuid.UUID]*WorkflowToolProvider{}},
		exporter:  builderExporter{dslByWorkflow: map[uuid.UUID][]byte{}},
		published: map[string]uuid.UUID{},
		provider:  map[string]uuid.UUID{},
		calls:     map[string][]string{},
		custom:    map[string][]byte{},
	}
	for _, name := range names {
		appID, versionID, providerID := uuid.New(), uuid.New(), uuid.New()
		tree.published[name], tree.provider[name] = versionID, providerID
		tree.order = append(tree.order, name)
		tree.providers.byProvider[providerID] = &WorkflowToolProvider{
			AppID:          appID,
			WorkflowID:     versionID,
			Version:        "v-" + name,
			SourceType:     workflow.TypeWorkflow,
			ParameterNames: []string{"order_id"},
		}
	}
	return tree
}

// publishing replaces one workflow's generated graph with a hand-written one.
func (tree *workflowToolTree) publishing(name string, raw []byte) *workflowToolTree {
	tree.custom[name] = raw
	return tree
}

func (tree *workflowToolTree) calling(name string, callees ...string) *workflowToolTree {
	tree.calls[name] = callees
	return tree
}

func (tree *workflowToolTree) dsl(name string) []byte {
	if raw, ok := tree.custom[name]; ok {
		return raw
	}
	body := "app:\n  name: " + name + "\nworkflow:\n" +
		"  environment_variables:\n    - name: API_HOST\n      value: https://" + name + "\n      value_type: string\n" +
		"  graph:\n    nodes:\n" +
		"      - id: start-1\n        data:\n          type: start\n          variables:\n" +
		"            - variable: order_id\n              type: text-input\n" +
		"      - id: end-1\n        data:\n          type: end\n"
	for i, callee := range tree.calls[name] {
		body += fmt.Sprintf(
			"      - id: tool-%d\n        data:\n          type: tool\n          provider_id: %s\n"+
				"          provider_type: workflow\n          tool_name: call\n",
			i+1, tree.provider[callee])
	}
	return []byte(body)
}

func workflowToolTestDSL(name string, callees []uuid.UUID, extraNodes string) []byte {
	body := "app:\n  name: " + name + "\nworkflow:\n  graph:\n    nodes:\n" +
		"      - id: start-1\n        data:\n          type: start\n          variables:\n" +
		"            - variable: order_id\n              type: text-input\n" +
		"      - id: end-1\n        data:\n          type: end\n" + extraNodes
	for i, providerID := range callees {
		body += fmt.Sprintf(
			"      - id: tool-%d\n        data:\n          type: tool\n          provider_id: %s\n"+
				"          provider_type: workflow\n          tool_name: call\n",
			i+1, providerID,
		)
	}
	return []byte(body)
}

func llmEnvironmentWorkflowTestDSL(name, selectedProvider string, callees []uuid.UUID) []byte {
	body := "app:\n  name: " + name + "\nworkflow:\n  environment_variables:\n" +
		"    - name: MODEL\n      value_type: llm\n      value:\n" +
		"        provider: " + selectedProvider + "\n        name: selected-model\n" +
		"        mode: chat\n        completion_params: {}\n  graph:\n    nodes:\n" +
		"      - id: start-1\n        data:\n          type: start\n          variables:\n" +
		"            - variable: order_id\n              type: text-input\n" +
		"      - id: llm-1\n        data:\n          type: llm\n" +
		"          model_selector: [env, MODEL]\n          model:\n" +
		"            provider: langgenius/openai/openai\n            name: static-model\n" +
		"            mode: chat\n            model_type: llm\n"
	for i, providerID := range callees {
		body += fmt.Sprintf(
			"      - id: tool-%d\n        data:\n          type: tool\n          provider_id: %s\n"+
				"          provider_type: workflow\n          tool_name: call\n",
			i+1, providerID,
		)
	}
	return []byte(body)
}

func (tree *workflowToolTree) resolve(t *testing.T, rootCalls ...string) (*workflowToolResolver, error) {
	t.Helper()
	metadata := make(map[uuid.UUID]*WorkflowAppMetadata, len(tree.order))
	for _, name := range tree.order {
		tree.exporter.dslByWorkflow[tree.published[name]] = tree.dsl(name)
		if provider, ok := tree.providers.byProvider[tree.provider[name]]; ok {
			metadata[provider.AppID] = &WorkflowAppMetadata{Name: name, Mode: "workflow"}
		}
	}
	tree.calls[rootWorkflowName] = rootCalls
	builder := NewWorkflowBuilder(
		builderPublishedReader{},
		tree.exporter,
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		tree.providers,
		builderWorkflowAppMetadataRepo{byApp: metadata},
	)
	source := &WorkflowSource{
		ID:          uuid.New(),
		AppID:       uuid.New(),
		Kind:        appdeploy.KindWorkflow,
		AppMetadata: &WorkflowAppMetadata{Name: rootWorkflowName},
	}
	root, err := builder.prepareRootWorkflow(t.Context(), source, tree.dsl(rootWorkflowName))
	require.NoError(t, err)
	resolver, err := newWorkflowToolResolver(builder, root)
	require.NoError(t, err)
	err = resolver.collectCalls(t.Context(), root.parsed, rootWorkflowName, rootTemplateID, nil, 0)
	if err != nil {
		return resolver, err
	}
	paths, err := buildWorkflowPaths(resolver.bindings, resolver.workflowScopes)
	if err != nil {
		return resolver, err
	}
	if resolver.compatibility != nil {
		resolver.compatibility.attachWorkflowPaths(paths)
		return resolver, resolver.compatibility
	}
	return resolver, nil
}

func TestWorkflowToolResolverReadsWorkflowAppMetadataOncePerApp(t *testing.T) {
	appID := uuid.New()
	getCount := make(map[uuid.UUID]int)
	reader := builderWorkflowAppMetadataRepo{
		byApp:    map[uuid.UUID]*WorkflowAppMetadata{appID: {Name: "shared", Mode: "workflow"}},
		getCount: getCount,
	}
	resolver := &workflowToolResolver{
		builder:     &WorkflowBuilder{workflowApps: reader},
		tenantID:    uuid.New(),
		appMetadata: make(map[uuid.UUID]*WorkflowAppMetadata),
	}

	first, err := resolver.workflowAppMetadata(t.Context(), appID)
	require.NoError(t, err)
	second, err := resolver.workflowAppMetadata(t.Context(), appID)

	require.NoError(t, err)
	require.Same(t, first, second)
	require.Equal(t, 1, getCount[appID])
}

func TestWorkflowToolResolverFreezesTheCalledWorkflow(t *testing.T) {
	tree := newWorkflowToolTree("order")
	resolved, err := tree.resolve(t, "order")

	require.NoError(t, err)
	require.Len(t, resolved.templates, 1)
	template := resolved.templates[0]
	require.Equal(t, tree.published["order"].String(), template.SourceWorkflowID)
	require.Equal(t, "v-order", template.SourceVersion)
	require.Equal(t, template.ComputeDSLHash(), template.DSLHash)
	require.Equal(t, appdeploy.NewWorkflowTemplateID(
		template.SourceAppID, template.SourceWorkflowID, template.DSLHash), template.ID)
	require.NotContains(t, string(template.DSL), "https://order", "a template keeps its env values out of the artifact")
	require.Equal(t, []appdeploy.WorkflowToolBinding{
		{CallerTemplateID: rootTemplateID, ToolNodeID: "tool-1", CalleeTemplateID: template.ID},
	}, resolved.bindings)
	require.Equal(t, []appdeploy.EnvVarDeclaration{
		{TemplateID: rootTemplateID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: template.ID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
	}, resolved.envVars, "a name declared by two workflows must not merge into one declaration")
}

func TestWorkflowToolResolverStoresASharedDependencyOnce(t *testing.T) {
	tree := newWorkflowToolTree("order", "shipping", "audit").
		calling("order", "audit").
		calling("shipping", "audit")

	resolved, err := tree.resolve(t, "order", "shipping")

	require.NoError(t, err)
	require.Len(t, resolved.templates, 3)
	require.Len(t, resolved.bindings, 4)
}

func TestWorkflowToolResolverRetainsEveryWorkflowUsingASharedCredential(t *testing.T) {
	pluginNode := "      - id: plugin-1\n        data:\n          type: tool\n" +
		"          plugin_id: langgenius/google\n" +
		"          provider_id: langgenius/google/google\n          provider_type: plugin\n"
	tree := newWorkflowToolTree("order", "shipping").
		publishing("order", workflowToolTestDSL("order", nil, pluginNode)).
		publishing("shipping", workflowToolTestDSL("shipping", nil, pluginNode))

	resolved, err := tree.resolve(t, "order", "shipping")

	require.NoError(t, err)
	slot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/google/google",
		Category:   appdeploy.PluginCategoryTool,
	}
	require.Equal(t, []string{
		templateIDForWorkflow(t, resolved, tree.published["order"]),
		templateIDForWorkflow(t, resolved, tree.published["shipping"]),
	}, resolved.credentialUsages[slot])
	require.Len(t, resolved.credentials, 1)
	require.True(t, resolved.workflowScopes[rootTemplateID].Root)
	for _, template := range resolved.templates {
		require.Equal(t, template.SourceWorkflowID, resolved.workflowScopes[template.ID].WorkflowID.String())
		require.False(t, resolved.workflowScopes[template.ID].Root)
	}
}

func TestWorkflowToolResolverAttributesConfiguredLLMProvidersPerScope(t *testing.T) {
	tree := newWorkflowToolTree("order")
	tree.publishing(rootWorkflowName, llmEnvironmentWorkflowTestDSL(
		rootWorkflowName,
		"langgenius/anthropic/anthropic",
		[]uuid.UUID{tree.provider["order"]},
	)).publishing("order", llmEnvironmentWorkflowTestDSL(
		"order",
		"langgenius/moonshot/moonshot",
		nil,
	))

	resolved, err := tree.resolve(t)

	require.NoError(t, err)
	rootSlot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/anthropic/anthropic",
		Category:   appdeploy.PluginCategoryModel,
	}
	childSlot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/moonshot/moonshot",
		Category:   appdeploy.PluginCategoryModel,
	}
	staticSlot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}
	require.Equal(t, []string{rootTemplateID}, resolved.credentialUsages[rootSlot])
	require.Equal(t, []string{resolved.templates[0].ID}, resolved.credentialUsages[childSlot])
	require.NotContains(t, resolved.credentials, staticSlot)
}

func TestWorkflowToolResolverAggregatesUnsupportedNodesAcrossTheClosure(t *testing.T) {
	tree := newWorkflowToolTree("order", "shipping", "audit")
	rootUnsupported := "      - id: root-knowledge\n        data:\n          type: knowledge-retrieval\n"
	orderUnsupported := "      - id: order-knowledge\n        data:\n          type: knowledge-retrieval\n"
	shippingUnsupported := "      - id: shipping-mcp\n        data:\n          type: tool\n" +
		"          provider_id: modelcontextprotocol/server\n          provider_type: mcp\n"
	auditUnsupported := "      - id: audit-human\n        data:\n          type: human-input\n"
	tree.publishing(rootWorkflowName, workflowToolTestDSL(
		rootWorkflowName,
		[]uuid.UUID{tree.provider["order"], tree.provider["shipping"]},
		rootUnsupported,
	)).publishing("order", workflowToolTestDSL(
		"order",
		[]uuid.UUID{tree.provider["audit"]},
		orderUnsupported,
	)).publishing("shipping", workflowToolTestDSL(
		"shipping",
		nil,
		shippingUnsupported,
	)).publishing("audit", workflowToolTestDSL(
		"audit",
		nil,
		auditUnsupported,
	))

	_, err := tree.resolve(t)

	require.ErrorIs(t, err, ErrUnsupportedNodeType)
	require.ErrorIs(t, err, ErrUnsupportedToolProviderType)
	var compatibility *RuntimeCompatibilityError
	require.ErrorAs(t, err, &compatibility)
	require.Len(t, compatibility.UnsupportedNodes, 3)
	require.Len(t, compatibility.UnsupportedToolProviders, 1)
	require.ElementsMatch(t, []string{"root-knowledge", "order-knowledge", "audit-human"}, []string{
		compatibility.UnsupportedNodes[0].ID,
		compatibility.UnsupportedNodes[1].ID,
		compatibility.UnsupportedNodes[2].ID,
	})
	require.Equal(t, "shipping-mcp", compatibility.UnsupportedToolProviders[0].ID)
	require.Empty(t, compatibility.UnsupportedNodes[0].TemplateID)
	require.Empty(t, compatibility.UnsupportedNodes[0].Paths)
	require.Equal(t, "order", compatibility.UnsupportedNodes[1].Paths[0].Workflows[1].Name)
	require.Equal(t, "audit", compatibility.UnsupportedNodes[2].Paths[0].Workflows[2].Name)
	require.Equal(t, "shipping", compatibility.UnsupportedToolProviders[0].Paths[0].Workflows[1].Name)
}

func TestWorkflowToolResolverResolvesASharedProviderOncePerBuild(t *testing.T) {
	tree := newWorkflowToolTree("order", "shipping", "audit").
		calling("order", "audit").
		calling("shipping", "audit")
	counts := make(map[uuid.UUID]int)
	tree.providers.resolveCount = counts

	_, err := tree.resolve(t, "order", "shipping")

	require.NoError(t, err)
	require.Equal(t, 1, counts[tree.provider["audit"]])

	_, err = tree.resolve(t, "order", "shipping")

	require.NoError(t, err)
	require.Equal(t, 2, counts[tree.provider["audit"]])
}

func TestWorkflowToolResolverRejectsACycle(t *testing.T) {
	tree := newWorkflowToolTree("order", "shipping").
		calling("order", "shipping").
		calling("shipping", "order")

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolCycle)
	require.Contains(t, err.Error(), "root/tool-1 -> order/tool-1")
}

func TestWorkflowToolResolverRejectsAWorkflowCallingItself(t *testing.T) {
	tree := newWorkflowToolTree("order").calling("order", "order")

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolCycle)
}

func TestWorkflowToolResolverStopsAtDifysCallDepth(t *testing.T) {
	names := make([]string, 0, maxWorkflowToolCallDepth+1)
	for i := range maxWorkflowToolCallDepth + 1 {
		names = append(names, fmt.Sprintf("w%d", i))
	}
	tree := newWorkflowToolTree(names...)
	for i := range names[:len(names)-1] {
		tree.calling(names[i], names[i+1])
	}

	_, err := tree.resolve(t, names[0])

	require.ErrorIs(t, err, ErrWorkflowToolDepthExceeded)
}

func TestWorkflowToolResolverAcceptsExactlyDifysCallDepth(t *testing.T) {
	names := make([]string, 0, maxWorkflowToolCallDepth)
	for i := range maxWorkflowToolCallDepth {
		names = append(names, fmt.Sprintf("w%d", i))
	}
	tree := newWorkflowToolTree(names...)
	for i := range names[:len(names)-1] {
		tree.calling(names[i], names[i+1])
	}

	resolved, err := tree.resolve(t, names[0])

	require.NoError(t, err)
	require.Len(t, resolved.templates, maxWorkflowToolCallDepth)
}

func TestWorkflowToolResolverReportsTheCallPathToAnUnsupportedNode(t *testing.T) {
	tree := newWorkflowToolTree("order", "shipping").
		calling("order", "shipping").
		publishing("shipping", []byte(
			"app:\n  name: shipping\nworkflow:\n  graph:\n    nodes:\n"+
				"      - id: start-1\n        data:\n          type: start\n          variables:\n"+
				"            - variable: order_id\n              type: text-input\n"+
				"      - id: knowledge-1\n        data:\n          type: knowledge-retrieval\n"))

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrUnsupportedNodeType)
	var compatibility *RuntimeCompatibilityError
	require.ErrorAs(t, err, &compatibility)
	require.Equal(t, []string{"root", "order", "shipping"}, workflowPathNames(compatibility.UnsupportedNodes[0].Paths[0]))
}

func templateIDForWorkflow(t *testing.T, resolved *workflowToolResolver, workflowID uuid.UUID) string {
	t.Helper()
	for templateID, scope := range resolved.workflowScopes {
		if scope.WorkflowID == workflowID {
			return templateID
		}
	}
	t.Fatalf("workflow scope %s is missing", workflowID)
	return ""
}

func workflowPathNames(path WorkflowPath) []string {
	names := make([]string, 0, len(path.Workflows))
	for _, workflow := range path.Workflows {
		names = append(names, workflow.Name)
	}
	return names
}

func TestWorkflowToolResolverRejectsParametersOutOfSyncWithTheWorkflow(t *testing.T) {
	tree := newWorkflowToolTree("order")
	tree.providers.byProvider[tree.provider["order"]].ParameterNames = []string{"customer_id"}

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolParametersOutOfSync)
}

func TestWorkflowToolResolverChecksEachProvidersParametersForASharedTemplate(t *testing.T) {
	for _, test := range []struct {
		name  string
		calls []string
	}{
		{name: "valid provider first", calls: []string{"order", "stale"}},
		{name: "stale provider first", calls: []string{"stale", "order"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := newWorkflowToolTree("order")
			staleProviderID := uuid.New()
			staleProvider := *tree.providers.byProvider[tree.provider["order"]]
			staleProvider.ParameterNames = []string{"customer_id"}
			tree.provider["stale"] = staleProviderID
			tree.providers.byProvider[staleProviderID] = &staleProvider

			_, err := tree.resolve(t, test.calls...)

			require.ErrorIs(t, err, ErrWorkflowToolParametersOutOfSync)
		})
	}
}

func TestWorkflowToolResolverRejectsAProviderOutsideTheTenant(t *testing.T) {
	tree := newWorkflowToolTree("order")
	delete(tree.providers.byProvider, tree.provider["order"])

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolProviderNotFound)
	require.Contains(t, err.Error(), "root/tool-1")
}

func TestWorkflowToolResolverRejectsAProviderBackedByAChatflow(t *testing.T) {
	tree := newWorkflowToolTree("order")
	tree.providers.byProvider[tree.provider["order"]].SourceType = workflow.TypeChat

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolNotAWorkflow)
}

func TestBuildFreezesTheCalledWorkflowsOwnEnvValues(t *testing.T) {
	build, template := buildCallingOneWorkflow(t,
		"app:\n  name: order\nworkflow:\n"+
			"  environment_variables:\n"+
			"    - name: API_HOST\n      value: https://order\n      value_type: string\n"+
			"    - name: RETRIES\n      value: \"3\"\n      value_type: integer\n"+
			"    - name: API_KEY\n      value: sk-child\n      value_type: secret\n"+
			"  graph:\n    nodes:\n"+
			"      - id: start-1\n        data:\n          type: start\n          variables:\n"+
			"            - variable: order_id\n              type: text-input\n"+
			"      - id: end-1\n        data:\n          type: end\n")

	require.Equal(t, []TemplateEnvValue{
		{TemplateID: template.ID, Key: "API_HOST", Value: "https://order", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: template.ID, Key: "RETRIES", Value: "3", ValueType: appdeploy.EnvVarValueTypeNumber},
		{TemplateID: template.ID, Key: "API_KEY", Value: "sk-child", ValueType: appdeploy.EnvVarValueTypeSecret},
	}, build.TemplateEnvValues)
	require.Equal(t, map[string]string{"REGION": "us"}, build.ConfiguredValues,
		"the deploy form only ever sees the deployed workflow's own values")
	rootScope := build.WorkflowScopes[rootTemplateID]
	require.NotEqual(t, uuid.Nil, rootScope.AppID)
	require.Equal(t, build.SourceVersionID, rootScope.WorkflowID)
	require.Equal(t, "demo", rootScope.Name)
	require.True(t, rootScope.Root)
	require.Equal(t, WorkflowScope{
		AppID:          uuid.MustParse(template.SourceAppID),
		WorkflowID:     uuid.MustParse(template.SourceWorkflowID),
		Name:           "order",
		Icon:           "O",
		IconBackground: "#ffffff",
		IconType:       "emoji",
	}, build.WorkflowScopes[template.ID])
	require.NotContains(t, string(template.DSL), "https://order")
	require.NotContains(t, string(template.DSL), "sk-child")
}

// A value is frozen on the revision, never in the artifact, so two versions of
// one workflow that differ only in what their variables hold stay the same
// template and share a deduplicated artifact.
func TestBuildKeepsTheTemplateIdentityWhenOnlyAnEnvValueChanges(t *testing.T) {
	callee := "app:\n  name: order\nworkflow:\n" +
		"  environment_variables:\n    - name: API_HOST\n      value: %s\n      value_type: string\n" +
		"  graph:\n    nodes:\n" +
		"      - id: start-1\n        data:\n          type: start\n          variables:\n" +
		"            - variable: order_id\n              type: text-input\n" +
		"      - id: end-1\n        data:\n          type: end\n"

	first, firstTemplate := buildCallingOneWorkflow(t, fmt.Sprintf(callee, "https://order"))
	second, secondTemplate := buildCallingOneWorkflow(t, fmt.Sprintf(callee, "https://order-eu"))

	require.Equal(t, firstTemplate.ID, secondTemplate.ID)
	require.Equal(t, first.Artifact.ComputeDigest(), second.Artifact.ComputeDigest())
	require.Equal(t, "https://order", first.TemplateEnvValues[0].Value)
	require.Equal(t, "https://order-eu", second.TemplateEnvValues[0].Value)
}

// buildCallingOneWorkflow builds a deployable workflow whose single tool node
// calls the given published workflow. Everything the built artifact is
// identified by is fixed, so two calls differ only where their DSL does.
func buildCallingOneWorkflow(t *testing.T, calleeDSL string) (*WorkflowBuild, appdeploy.WorkflowTemplate) {
	t.Helper()
	versionID := uuid.New()
	providerID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	calleeAppID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	calleeVersionID := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	builder := NewWorkflowBuilder(
		builderPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			versionID: {ID: versionID.String(), AppType: workflow.TypeWorkflow, Version: "v1"},
		}},
		builderExporter{dslByWorkflow: map[uuid.UUID][]byte{
			versionID: []byte("app:\n  name: demo\nworkflow:\n" +
				"  environment_variables:\n    - name: REGION\n      value: us\n      value_type: string\n" +
				"  graph:\n    nodes:\n" +
				"      - id: start-1\n        data:\n          type: start\n" +
				"      - id: tool-1\n        data:\n          type: tool\n          provider_id: " +
				providerID.String() + "\n          provider_type: workflow\n          tool_name: call\n"),
			calleeVersionID: []byte(calleeDSL),
		}},
		NewRuntimeRequirementsBuilder(builderDeclarations{}),
		builderWorkflowToolProviders{byProvider: map[uuid.UUID]*WorkflowToolProvider{
			providerID: {
				AppID:          calleeAppID,
				WorkflowID:     calleeVersionID,
				Version:        "v-order",
				SourceType:     workflow.TypeWorkflow,
				ParameterNames: []string{"order_id"},
			},
		}},
		builderWorkflowAppMetadataRepo{byApp: map[uuid.UUID]*WorkflowAppMetadata{
			calleeAppID: {
				Name: "order", Mode: "workflow", Icon: "O", IconBackground: "#ffffff", IconType: "emoji",
			},
		}},
	)

	build, err := builder.Build(t.Context(), uuid.New(), uuid.New(), versionID)
	require.NoError(t, err)
	require.Len(t, build.Artifact.WorkflowTemplates, 1)
	return build, build.Artifact.WorkflowTemplates[0]
}

func TestWorkflowToolResolverStopsAtTheTemplateBudget(t *testing.T) {
	names := make([]string, 0, maxWorkflowTemplates+1)
	for i := range maxWorkflowTemplates + 1 {
		names = append(names, fmt.Sprintf("w%d", i))
	}

	_, err := newWorkflowToolTree(names...).resolve(t, names...)

	require.ErrorIs(t, err, ErrWorkflowToolBudgetExceeded)
}

func TestWorkflowToolResolverIdentifiesATemplateByItsContent(t *testing.T) {
	tree := newWorkflowToolTree("order")
	first, err := tree.resolve(t, "order")
	require.NoError(t, err)
	second, err := tree.resolve(t, "order")
	require.NoError(t, err)
	require.Equal(t, first.templates[0].ID, second.templates[0].ID,
		"the same published dependency must produce the same template")

	tree.publishing("order", []byte("app:\n  name: order\nworkflow:\n  graph:\n    nodes:\n"+
		"      - id: start-1\n        data:\n          type: start\n          variables:\n"+
		"            - variable: order_id\n              type: text-input\n"+
		"      - id: end-1\n        data:\n          type: end\n"))
	changed, err := tree.resolve(t, "order")
	require.NoError(t, err)
	require.NotEqual(t, first.templates[0].ID, changed.templates[0].ID,
		"a changed dependency must produce a different template")
}

func TestWorkflowToolResolverRejectsAParameterBoundToTheCalleeFileUpload(t *testing.T) {
	tree := newWorkflowToolTree("order").
		publishing("order", []byte("app:\n  name: order\nworkflow:\n"+
			"  features:\n    file_upload:\n      enabled: true\n"+
			"  graph:\n    nodes:\n"+
			"      - id: start-1\n        data:\n          type: start\n"+
			"      - id: end-1\n        data:\n          type: end\n"))

	_, err := tree.resolve(t, "order")

	require.ErrorIs(t, err, ErrWorkflowToolFileParameter)
}
