package biz

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type WorkflowBuild struct {
	Artifact         *appdeploy.Artifact
	ConfiguredValues map[string]string
	// TemplateEnvValues holds the called workflows' configured environment values.
	TemplateEnvValues []TemplateEnvValue
	SourceVersionID   uuid.UUID
	CredentialIcons   map[appdeploy.CredentialSlot]CredentialSlotIcons
	WorkflowScopes    map[string]WorkflowScope
	WorkflowPaths     map[string][]WorkflowPath
	CredentialUsages  map[appdeploy.CredentialSlot][]string
	// MemoryMessageLimit is how many messages the deepest memory window in the
	// graph asks for, frozen here because a run reads history once for the
	// whole graph while dify reads it again per node.
	MemoryMessageLimit int
	// FilePolicy is what the DSL lets a run attach, frozen here because the
	// runner admits runs without ever reading the DSL back.
	FilePolicy appdeploy.FilePolicy
	// ModelRefs is what the deploy binds per template; SanitizeDeploymentDSL
	// leaves model references untouched, so the build's parse is the one parse.
	ModelRefs map[string][]dsl.ModelRef
}

type WorkflowScope struct {
	AppID          uuid.UUID
	WorkflowID     uuid.UUID
	Name           string
	Icon           string
	IconBackground string
	IconType       string
	IconURL        string
	Root           bool
}

func newWorkflowScope(appID, workflowID uuid.UUID, app *WorkflowAppMetadata) WorkflowScope {
	return WorkflowScope{
		AppID:          appID,
		WorkflowID:     workflowID,
		Name:           app.Name,
		Icon:           app.Icon,
		IconBackground: app.IconBackground,
		IconType:       app.IconType,
		IconURL:        app.IconURL,
	}
}

type WorkflowPath struct {
	Workflows []WorkflowScope
}

// TemplateEnvValue is one environment variable a workflow tool template holds,
// with the value its own published version configured.
type TemplateEnvValue struct {
	TemplateID string
	Key        string
	Value      string
	ValueType  appdeploy.EnvVarValueType
}

type WorkflowAppMetadata struct {
	Name           string
	Mode           string
	Icon           string
	IconBackground string
	IconType       string
	IconURL        string
}

type WorkflowAppMetadataRepo interface {
	Get(ctx context.Context, tenantID, appID uuid.UUID) (*WorkflowAppMetadata, error)
}

// WorkflowToolProviderRepo resolves a workflow tool node's provider to the
// published workflow it is bound to. It reads dify's own binding table because
// dify resolves it with two key lookups and no logic of its own, and because
// app-deploy reads it once while building a revision and never at run time.
type WorkflowToolProviderRepo interface {
	Resolve(ctx context.Context, tenantID, providerID uuid.UUID) (*WorkflowToolProvider, error)
}

// WorkflowToolProvider is a workflow tool binding resolved to one concrete
// published workflow version.
type WorkflowToolProvider struct {
	AppID          uuid.UUID
	WorkflowID     uuid.UUID
	Version        string
	SourceType     string
	ParameterNames []string
}

type WorkflowBuilder struct {
	workflows                  workflow.PublishedReader
	exporter                   DSLExporter
	runtimeRequirementsBuilder *RuntimeRequirementsBuilder
	workflowToolProviders      WorkflowToolProviderRepo
	workflowApps               WorkflowAppMetadataRepo
}

func NewWorkflowBuilder(
	workflows workflow.PublishedReader,
	exporter DSLExporter,
	runtimeRequirementsBuilder *RuntimeRequirementsBuilder,
	workflowToolProviders WorkflowToolProviderRepo,
	workflowApps WorkflowAppMetadataRepo,
) *WorkflowBuilder {
	return &WorkflowBuilder{
		workflows:                  workflows,
		exporter:                   exporter,
		runtimeRequirementsBuilder: runtimeRequirementsBuilder,
		workflowToolProviders:      workflowToolProviders,
		workflowApps:               workflowApps,
	}
}

func (b *WorkflowBuilder) Build(ctx context.Context, tenantID, appID, workflowID uuid.UUID) (*WorkflowBuild, error) {
	source, err := b.ResolveSource(ctx, tenantID, appID, workflowID)
	if err != nil {
		return nil, err
	}
	return b.BuildSource(ctx, source)
}

type WorkflowSource struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Kind        appdeploy.Kind
	Workflow    *PublishedWorkflow
	AppMetadata *WorkflowAppMetadata
}

func (b *WorkflowBuilder) ResolveSource(
	ctx context.Context,
	tenantID, appID, sourceVersionID uuid.UUID,
) (*WorkflowSource, error) {
	metadata, err := b.workflowApps.Get(ctx, tenantID, appID)
	if err != nil {
		return nil, err
	}
	kind, err := deployableAppKind(metadata.Mode)
	if err != nil {
		return nil, err
	}
	wf, err := b.publishedWorkflow(ctx, tenantID, appID, sourceVersionID)
	if err != nil {
		return nil, err
	}
	if wf.AppType != sourceTypeOfKind(kind) {
		return nil, ErrSourceTypeMismatch
	}
	return &WorkflowSource{
		ID:          sourceVersionID,
		TenantID:    tenantID,
		AppID:       appID,
		Kind:        kind,
		Workflow:    wf,
		AppMetadata: metadata,
	}, nil
}

func (b *WorkflowBuilder) BuildSource(ctx context.Context, source *WorkflowSource) (*WorkflowBuild, error) {
	raw, err := exportPublishedDSL(ctx, b.exporter, source.AppID, source.ID)
	if err != nil {
		return nil, err
	}
	root, err := b.prepareRootWorkflow(ctx, source, raw)
	if err != nil {
		return nil, err
	}
	resolver, err := newWorkflowToolResolver(b, root)
	if err != nil {
		return nil, err
	}
	if err := resolver.collectCalls(ctx, root.parsed, rootWorkflowName, rootTemplateID, nil, 0); err != nil {
		return nil, err
	}
	workflowPaths, err := buildWorkflowPaths(resolver.bindings, resolver.workflowScopes)
	if err != nil {
		return nil, err
	}
	if resolver.compatibility != nil {
		resolver.compatibility.attachWorkflowPaths(workflowPaths)
		return nil, resolver.compatibility
	}

	artifact := root.artifact
	artifact.EnvVars = resolver.envVars
	artifact.CredentialSlots = resolver.credentials
	artifact.WorkflowTemplates = resolver.templates
	artifact.WorkflowToolBindings = resolver.bindings
	return &WorkflowBuild{
		Artifact:           artifact,
		ConfiguredValues:   root.configuredValues,
		TemplateEnvValues:  resolver.templateEnv,
		SourceVersionID:    source.ID,
		CredentialIcons:    resolver.credentialIcons,
		WorkflowScopes:     resolver.workflowScopes,
		WorkflowPaths:      workflowPaths,
		CredentialUsages:   resolver.credentialUsages,
		MemoryMessageLimit: graphMemoryMessageLimit(root.parsed.Nodes),
		FilePolicy:         graphFilePolicy(root.parsed),
		ModelRefs:          resolver.modelRefs,
	}, nil
}

type rootWorkflow struct {
	source           *WorkflowSource
	parsed           *dsl.ParsedApp
	compatibility    *RuntimeCompatibilityError
	requirements     *RuntimeRequirements
	configuredValues map[string]string
	artifact         *appdeploy.Artifact
}

func (b *WorkflowBuilder) prepareRootWorkflow(
	ctx context.Context,
	source *WorkflowSource,
	raw []byte,
) (*rootWorkflow, error) {
	parsed, err := dsl.ParseApp(raw)
	if err != nil {
		return nil, err
	}
	compatibility, err := runtimeCompatibilityForTemplate(parsed, rootTemplateID)
	if err != nil {
		return nil, err
	}
	requirements, err := b.runtimeRequirementsBuilder.Build(ctx, source.TenantID, parsed)
	if err != nil {
		return nil, err
	}
	configuredValues := make(map[string]string, len(requirements.EnvVars))
	for _, env := range requirements.EnvVars {
		if env.DefaultValue != nil {
			configuredValues[env.Name] = *env.DefaultValue
		}
	}
	sanitized, err := dsl.SanitizeDeploymentDSL(raw)
	if err != nil {
		return nil, err
	}
	artifact := &appdeploy.Artifact{Kind: source.Kind, DSL: sanitized}
	artifact.DSLHash = artifact.ComputeDSLHash()
	return &rootWorkflow{
		source:           source,
		parsed:           parsed,
		compatibility:    compatibility,
		requirements:     requirements,
		configuredValues: configuredValues,
		artifact:         artifact,
	}, nil
}

// rootTemplateID is the scope a declaration or call site carries when it
// belongs to the deployed workflow itself rather than to one it calls. It is
// empty so an artifact with no workflow tool keeps the exact bytes -- and so
// the exact digest -- it had before templates existed.
const rootTemplateID = ""

const rootWorkflowName = "root"

func runtimeCompatibilityForTemplate(parsed *dsl.ParsedApp, templateID string) (*RuntimeCompatibilityError, error) {
	err := validateRuntimeCompatibilityForTemplate(parsed, templateID)
	if err == nil {
		return nil, nil
	}
	var compatibility *RuntimeCompatibilityError
	if errors.As(err, &compatibility) {
		return compatibility, nil
	}
	return nil, err
}

// defaultFileNumberLimits is how many images dify allows when the app declares
// no limit of its own. See constants.DEFAULT_FILE_NUMBER_LIMITS.
const defaultFileNumberLimits = 3

const (
	fileVariableType     = "file"
	fileListVariableType = "file-list"
	jsonVariableType     = "json_object"
)

// graphFilePolicy reads the app's file rules the way dify assembles them at
// run time: the app-level feature governs the run's system files, while each
// file input variable carries its own rules and stays configured even when the
// app-level feature is off. See core/app/app_config/features/file_upload.
func graphFilePolicy(parsed *dsl.ParsedApp) appdeploy.FilePolicy {
	policy := appdeploy.FilePolicy{}
	if upload := parsed.FileUpload; upload != nil && upload.Enabled {
		policy.Enabled = true
		policy.ImageNumberLimits = defaultFileNumberLimits
		if upload.NumberLimits != nil {
			policy.NumberLimits = *upload.NumberLimits
			policy.ImageNumberLimits = *upload.NumberLimits
		}
		policy.AllowedTypes = upload.AllowedTypes
		policy.AllowedExtensions = upload.AllowedExtensions
		policy.AllowedMethods = upload.AllowedMethods
	}
	for _, variable := range parsed.InputVariables {
		if variable.Name == "" {
			continue
		}
		switch variable.Type {
		case fileVariableType, fileListVariableType:
			policy.FileVariables = append(policy.FileVariables, appdeploy.FileVariablePolicy{
				Name:              variable.Name,
				List:              variable.Type == fileListVariableType,
				MaxLength:         fileVariableMaxLength(variable.MaxLength),
				AllowedTypes:      variable.AllowedTypes,
				AllowedExtensions: variable.AllowedExtensions,
				AllowedMethods:    variable.AllowedMethods,
			})
		case jsonVariableType:
			// A json object is the one non-file type dify lets a mapping sit under.
		default:
			policy.PlainVariables = append(policy.PlainVariables, variable.Name)
		}
	}
	return policy
}

func fileVariableMaxLength(maxLength *int) int {
	if maxLength == nil || *maxLength < 0 {
		return 0
	}
	return *maxLength
}

// maxMemoryMessageLimit is dify's own ceiling on how many messages a memory
// window may replay, and the limit it falls back to when a node leaves the
// window unset. See core/memory/token_buffer_memory.py.
const maxMemoryMessageLimit = 500

// graphMemoryMessageLimit keeps the deepest window any node asks for, because
// a run fetches history once for the whole graph and each node then trims it
// down to its own window. Iteration and loop children sit in the same flat
// node list, so a plain scan reaches them.
func graphMemoryMessageLimit(nodes []dsl.NodeRef) int {
	deepest := 0
	for _, node := range nodes {
		deepest = max(deepest, nodeMemoryMessageLimit(node))
	}
	return deepest
}

// nodeMemoryMessageLimit is how many messages one node replays, or zero for a
// node that reads no history at all.
func nodeMemoryMessageLimit(node dsl.NodeRef) int {
	if node.Memory == nil {
		return 0
	}
	switch node.Type {
	case "llm":
		// An LLM node honours its window only while the window is on; off
		// leaves the limit unset, which reads as the ceiling.
		if !node.Memory.WindowEnabled {
			return maxMemoryMessageLimit
		}
	case "question-classifier", "parameter-extractor":
		// Both read window.size without consulting enabled: graphon
		// question_classifier_node.py:563, parameter_extractor_node.py:983.
	default:
		return 0
	}
	return memoryWindowSize(node.Memory.WindowSize)
}

// memoryWindowSize clamps a declared window the way dify does: a size that is
// missing or not positive means "no window", which reads as the ceiling.
func memoryWindowSize(size *int) int {
	if size == nil || *size <= 0 {
		return maxMemoryMessageLimit
	}
	return min(*size, maxMemoryMessageLimit)
}

func deployableAppKind(mode string) (appdeploy.Kind, error) {
	switch mode {
	case "workflow":
		return appdeploy.KindWorkflow, nil
	case "advanced-chat":
		return appdeploy.KindChatflow, nil
	default:
		return "", ErrAppModeUnsupported
	}
}

// sourceTypeOfKind is the workflow row type Dify stores for each kind, and the
// app mode and the published row must agree before either is deployed.
func sourceTypeOfKind(kind appdeploy.Kind) string {
	if kind == appdeploy.KindChatflow {
		return workflow.TypeChat
	}
	return workflow.TypeWorkflow
}

type PublishedWorkflow struct {
	ID                   uuid.UUID
	AppType              string
	Version              string
	MarkedName           string
	MarkedComment        string
	VersionNumber        *int32
	EnvironmentVariables string
}

func (b *WorkflowBuilder) publishedWorkflow(
	ctx context.Context,
	tenantID, appID, sourceVersionID uuid.UUID,
) (*PublishedWorkflow, error) {
	wf, err := b.workflows.GetPublished(ctx, tenantID, appID, sourceVersionID)
	if err != nil {
		switch {
		case errors.Is(err, workflow.ErrWorkflowVersionNotPublished):
			return nil, ErrSourceVersionNotDeployable
		case errors.Is(err, workflow.ErrWorkflowNotFound):
			return nil, ErrSourceVersionNotFound
		default:
			return nil, err
		}
	}
	id, err := uuid.Parse(wf.ID)
	if err != nil {
		return nil, fmt.Errorf("workflow kernel returned invalid id %q: %w", wf.ID, err)
	}
	return &PublishedWorkflow{
		ID:                   id,
		AppType:              wf.AppType,
		Version:              wf.Version,
		MarkedName:           wf.MarkedName,
		MarkedComment:        wf.MarkedComment,
		VersionNumber:        wf.VersionNumber,
		EnvironmentVariables: wf.EnvironmentVariables,
	}, nil
}

type DSLExporter interface {
	ExportApp(ctx context.Context, cmd dsl.ExportAppCmd) (*dsl.ExportedApp, error)
}

func exportPublishedDSL(ctx context.Context, e DSLExporter, appID, workflowID uuid.UUID) ([]byte, error) {
	exported, err := e.ExportApp(ctx, dsl.ExportAppCmd{
		AppID:          appID,
		WorkflowID:     workflowID,
		IncludeSecrets: true,
	})
	if err != nil {
		switch {
		case errors.Is(err, dsl.ErrWorkflowVersionNotFound):
			return nil, ErrSourceVersionNotFound
		case errors.Is(err, dsl.ErrWorkflowVersionNotPublished):
			return nil, ErrSourceVersionNotDeployable
		}
		return nil, err
	}
	return exported.DSL, nil
}
