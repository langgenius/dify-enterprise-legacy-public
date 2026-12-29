package biz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

// maxWorkflowToolCallDepth mirrors dify's WORKFLOW_CALL_MAX_DEPTH: the root
// workflow sits at depth zero and every workflow tool call adds one.
const maxWorkflowToolCallDepth = 5

// The rest of the dependency budget. A revision travels whole -- through one
// artifact row, one bundle stream and one runner's memory -- so the tree is
// bounded by count and by size, not only by depth.
const (
	maxWorkflowTemplates     = 32
	maxWorkflowTemplateNodes = 2000
	maxWorkflowTemplateBytes = 4 << 20
)

type workflowToolCallStep struct {
	Workflow string
	NodeID   string
}

// workflowToolPathError places a dependency failure on the chain of nodes that
// reached it, because the workflow that failed is often one the deployer never
// referenced directly: root/tool-query-order -> order-workflow/http-download.
type workflowToolPathError struct {
	Path []workflowToolCallStep
	Err  error
}

func (e *workflowToolPathError) Error() string {
	steps := make([]string, 0, len(e.Path))
	for _, step := range e.Path {
		steps = append(steps, step.Workflow+"/"+step.NodeID)
	}
	return strings.Join(steps, " -> ") + ": " + e.Err.Error()
}

func (e *workflowToolPathError) Unwrap() error { return e.Err }

// Credential slots are shared across workflows; environment variables remain scoped to each template.
type workflowToolResolver struct {
	builder  *WorkflowBuilder
	tenantID uuid.UUID

	templates        []appdeploy.WorkflowTemplate
	bindings         []appdeploy.WorkflowToolBinding
	envVars          []appdeploy.EnvVarDeclaration
	templateEnv      []TemplateEnvValue
	credentials      []appdeploy.CredentialSlot
	credentialIcons  map[appdeploy.CredentialSlot]CredentialSlotIcons
	workflowScopes   map[string]WorkflowScope
	credentialUsages map[appdeploy.CredentialSlot][]string
	compatibility    *RuntimeCompatibilityError
	modelRefs        map[string][]dsl.ModelRef

	resolvedProviders map[uuid.UUID]*WorkflowToolProvider
	appMetadata       map[uuid.UUID]*WorkflowAppMetadata
	// Templates enter collected before recursion finishes; visiting distinguishes cycles from reuse.
	collected map[string]struct{}
	visiting  map[string]struct{}
	seenSlot  map[appdeploy.CredentialSlot]struct{}
	nodes     int
	bytes     int
}

// newWorkflowToolResolver seeds the resolver with the deployed workflow's own
// declarations and identity, so a dependency calling back into it reads as
// the cycle it is.
func newWorkflowToolResolver(builder *WorkflowBuilder, root *rootWorkflow) (*workflowToolResolver, error) {
	source := root.source
	rootID := appdeploy.NewWorkflowTemplateID(source.AppID.String(), source.ID.String(), root.artifact.DSLHash)
	rootScope := newWorkflowScope(source.AppID, source.ID, source.AppMetadata)
	rootScope.Root = true
	r := &workflowToolResolver{
		builder:           builder,
		tenantID:          source.TenantID,
		credentialIcons:   make(map[appdeploy.CredentialSlot]CredentialSlotIcons),
		workflowScopes:    map[string]WorkflowScope{rootTemplateID: rootScope},
		credentialUsages:  make(map[appdeploy.CredentialSlot][]string),
		modelRefs:         make(map[string][]dsl.ModelRef),
		resolvedProviders: make(map[uuid.UUID]*WorkflowToolProvider),
		appMetadata:       map[uuid.UUID]*WorkflowAppMetadata{source.AppID: source.AppMetadata},
		collected:         make(map[string]struct{}),
		visiting:          map[string]struct{}{rootID: {}},
		seenSlot:          make(map[appdeploy.CredentialSlot]struct{}),
	}
	if err := r.addRequirements(rootTemplateID, root.requirements); err != nil {
		return nil, err
	}
	r.addCompatibility(root.compatibility)
	r.addModelRefs(rootTemplateID, root.parsed.Models)
	return r, nil
}

func (r *workflowToolResolver) collectCalls(
	ctx context.Context,
	parsed *dsl.ParsedApp,
	name, templateID string,
	path []workflowToolCallStep,
	depth int,
) error {
	for _, tool := range parsed.Tools {
		if classifyToolProvider(tool) != toolProviderKindWorkflow {
			continue
		}
		here := append(slices.Clip(path), workflowToolCallStep{Workflow: name, NodeID: tool.NodeID})
		calleeID, err := r.resolveCallee(ctx, tool, here, depth+1)
		if err != nil {
			return err
		}
		r.bindings = append(r.bindings, appdeploy.WorkflowToolBinding{
			CallerTemplateID: templateID,
			ToolNodeID:       tool.NodeID,
			CalleeTemplateID: calleeID,
		})
	}
	return nil
}

func (r *workflowToolResolver) resolveCallee(
	ctx context.Context,
	tool dsl.ToolRef,
	path []workflowToolCallStep,
	depth int,
) (string, error) {
	fail := func(err error) (string, error) { return "", &workflowToolPathError{Path: path, Err: err} }
	if depth > maxWorkflowToolCallDepth {
		return fail(ErrWorkflowToolDepthExceeded)
	}
	provider, err := r.resolveProvider(ctx, tool)
	if err != nil {
		return fail(err)
	}
	raw, err := r.exportCallee(ctx, provider)
	if err != nil {
		return fail(err)
	}
	template, err := newWorkflowTemplate(provider, raw)
	if err != nil {
		return fail(err)
	}
	if _, ok := r.visiting[template.ID]; ok {
		return fail(ErrWorkflowToolCycle)
	}
	parsed, err := dsl.ParseApp(raw)
	if err != nil {
		return fail(err)
	}
	if err := checkWorkflowToolParameters(provider.ParameterNames, parsed); err != nil {
		return fail(err)
	}
	if _, ok := r.collected[template.ID]; ok {
		return template.ID, nil
	}

	metadata, err := r.workflowAppMetadata(ctx, provider.AppID)
	if err != nil {
		return fail(err)
	}
	scope := newWorkflowScope(provider.AppID, provider.WorkflowID, metadata)
	template.SourceAppName = scope.Name
	compatibility, err := runtimeCompatibilityForTemplate(parsed, template.ID)
	if err != nil {
		return fail(err)
	}
	if err := r.chargeBudget(len(parsed.Nodes), len(template.DSL)); err != nil {
		return fail(err)
	}
	requirements, err := r.builder.runtimeRequirementsBuilder.Build(ctx, r.tenantID, parsed)
	if err != nil {
		return fail(err)
	}
	if err := r.addRequirements(template.ID, requirements); err != nil {
		return fail(err)
	}
	r.collected[template.ID] = struct{}{}
	r.templates = append(r.templates, template)
	r.workflowScopes[template.ID] = scope
	r.addCompatibility(compatibility)
	r.addModelRefs(template.ID, parsed.Models)

	r.visiting[template.ID] = struct{}{}
	err = r.collectCalls(ctx, parsed, scope.Name, template.ID, path, depth)
	delete(r.visiting, template.ID)
	if err != nil {
		return "", err
	}
	return template.ID, nil
}

func (r *workflowToolResolver) resolveProvider(ctx context.Context, tool dsl.ToolRef) (*WorkflowToolProvider, error) {
	providerID, err := uuid.Parse(strings.TrimSpace(tool.ProviderID))
	if err != nil {
		return nil, ErrWorkflowToolProviderNotFound
	}
	provider, ok := r.resolvedProviders[providerID]
	if !ok {
		provider, err = r.builder.workflowToolProviders.Resolve(ctx, r.tenantID, providerID)
		if err != nil {
			return nil, err
		}
		r.resolvedProviders[providerID] = provider
	}
	if provider.SourceType != workflow.TypeWorkflow {
		return nil, ErrWorkflowToolNotAWorkflow
	}
	return provider, nil
}

func (r *workflowToolResolver) exportCallee(ctx context.Context, provider *WorkflowToolProvider) ([]byte, error) {
	raw, err := exportPublishedDSL(ctx, r.builder.exporter, provider.AppID, provider.WorkflowID)
	if err != nil {
		if errors.Is(err, ErrSourceVersionNotFound) || errors.Is(err, ErrSourceVersionNotDeployable) {
			err = ErrWorkflowToolVersionNotFound
		}
		return nil, err
	}
	return raw, nil
}

func newWorkflowTemplate(provider *WorkflowToolProvider, raw []byte) (appdeploy.WorkflowTemplate, error) {
	sanitized, err := dsl.SanitizeDeploymentDSL(raw)
	if err != nil {
		return appdeploy.WorkflowTemplate{}, err
	}
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      provider.AppID.String(),
		SourceWorkflowID: provider.WorkflowID.String(),
		SourceVersion:    provider.Version,
		DSL:              sanitized,
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	return template, nil
}

func (r *workflowToolResolver) workflowAppMetadata(ctx context.Context, appID uuid.UUID) (*WorkflowAppMetadata, error) {
	if metadata, ok := r.appMetadata[appID]; ok {
		return metadata, nil
	}
	metadata, err := r.builder.workflowApps.Get(ctx, r.tenantID, appID)
	if err != nil {
		return nil, err
	}
	r.appMetadata[appID] = metadata
	return metadata, nil
}

func (r *workflowToolResolver) chargeBudget(nodes, bytes int) error {
	r.nodes += nodes
	r.bytes += bytes
	if len(r.templates) >= maxWorkflowTemplates ||
		r.nodes > maxWorkflowTemplateNodes ||
		r.bytes > maxWorkflowTemplateBytes {
		return ErrWorkflowToolBudgetExceeded
	}
	return nil
}

func (r *workflowToolResolver) addRequirements(templateID string, requirements *RuntimeRequirements) error {
	valueTypes := make([]appdeploy.EnvVarValueType, len(requirements.EnvVars))
	for i, env := range requirements.EnvVars {
		valueTypes[i] = appdeploy.NormalizeEnvVarValueType(env.ValueType)
		if !valueTypes[i].Valid() {
			return fmt.Errorf("environment variable %q has invalid value type %q: %w", env.Name, env.ValueType, ErrInvalidArgument)
		}
	}
	for i, env := range requirements.EnvVars {
		valueType := valueTypes[i]
		r.envVars = append(r.envVars, appdeploy.EnvVarDeclaration{
			TemplateID:  templateID,
			Key:         env.Name,
			ValueType:   valueType,
			Description: env.Description,
		})
		if templateID == rootTemplateID {
			continue
		}
		var value string
		if env.DefaultValue != nil {
			value = *env.DefaultValue
		}
		r.templateEnv = append(r.templateEnv, TemplateEnvValue{
			TemplateID: templateID,
			Key:        env.Name,
			Value:      value,
			ValueType:  valueType,
		})
	}
	for _, slot := range requirements.Credentials {
		r.credentialUsages[slot] = appendTemplateIDOnce(r.credentialUsages[slot], templateID)
		if _, ok := r.seenSlot[slot]; ok {
			continue
		}
		r.seenSlot[slot] = struct{}{}
		r.credentials = append(r.credentials, slot)
		r.credentialIcons[slot] = requirements.CredentialIcons[slot]
	}
	return nil
}

func appendTemplateIDOnce(templateIDs []string, templateID string) []string {
	for _, existing := range templateIDs {
		if existing == templateID {
			return templateIDs
		}
	}
	return append(templateIDs, templateID)
}

func (r *workflowToolResolver) addCompatibility(compatibility *RuntimeCompatibilityError) {
	if compatibility == nil {
		return
	}
	if r.compatibility == nil {
		r.compatibility = &RuntimeCompatibilityError{}
	}
	r.compatibility.UnsupportedNodes = append(r.compatibility.UnsupportedNodes, compatibility.UnsupportedNodes...)
	r.compatibility.UnsupportedToolProviders = append(
		r.compatibility.UnsupportedToolProviders,
		compatibility.UnsupportedToolProviders...,
	)
}

func (r *workflowToolResolver) addModelRefs(templateID string, refs []dsl.ModelRef) {
	r.modelRefs[templateID] = append(r.modelRefs[templateID], refs...)
}

// checkWorkflowToolParameters follows how dify binds a workflow tool's
// parameters: each configured parameter is looked up among the callee's start
// variables, and one that is missing becomes a file parameter when the callee
// takes files and fails the call otherwise. See
// core/tools/workflow_as_tool/provider.py. A file parameter is refused rather
// than bound, because nothing passes a file into a called workflow yet.
func checkWorkflowToolParameters(parameters []string, parsed *dsl.ParsedApp) error {
	declared := make(map[string]struct{}, len(parsed.InputVariables))
	for _, variable := range parsed.InputVariables {
		declared[variable.Name] = struct{}{}
	}
	for _, parameter := range parameters {
		if _, ok := declared[strings.TrimSpace(parameter)]; ok {
			continue
		}
		if upload := parsed.FileUpload; upload != nil && upload.Enabled {
			return ErrWorkflowToolFileParameter
		}
		return ErrWorkflowToolParametersOutOfSync
	}
	return nil
}
