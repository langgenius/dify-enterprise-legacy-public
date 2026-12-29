package appdeploy

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
)

type Kind string

const (
	KindWorkflow Kind = "workflow"
	KindChatflow Kind = "chatflow"
)

func (k Kind) Valid() bool { return k == KindWorkflow || k == KindChatflow }

type CredentialSlot struct {
	ProviderID string         `json:"provider_id"`
	Category   PluginCategory `json:"category"`
}

type EnvVarDeclaration struct {
	// TemplateID is the workflow that declares the variable, empty for the
	// root. Two workflows may declare the same name meaning different things,
	// so a declaration is only unique within its own template.
	TemplateID  string          `json:"template_id,omitempty"`
	Key         string          `json:"key"`
	ValueType   EnvVarValueType `json:"value_type"`
	Description string          `json:"description,omitempty"`
}

// WorkflowTemplate is a workflow reached through a workflow tool node, frozen
// at the exact published version the reference resolved to. The root workflow
// keeps its DSL on the artifact itself; only what it depends on lands here.
type WorkflowTemplate struct {
	ID               string `json:"id"`
	SourceAppID      string `json:"source_app_id"`
	SourceAppName    string `json:"source_app_name"`
	SourceWorkflowID string `json:"source_workflow_id"`
	SourceVersion    string `json:"source_version"`
	DSL              []byte `json:"dsl"`
	DSLHash          string `json:"dsl_hash"`
}

// WorkflowToolBinding binds one tool node to the template it may call. An empty
// CallerTemplateID is the root workflow, which is never a callee: a call back
// into the root is a cycle and never reaches an artifact.
type WorkflowToolBinding struct {
	CallerTemplateID string `json:"caller_template_id,omitempty"`
	ToolNodeID       string `json:"node_id"`
	CalleeTemplateID string `json:"callee_template_id"`
}

// NewWorkflowTemplateID derives a template's identity from where it came from
// and what it contains, so the same published workflow referenced from several
// tool bindings is stored once and a changed workflow is never mistaken for it.
func NewWorkflowTemplateID(sourceAppID, sourceWorkflowID, dslHash string) string {
	canonical := make([]byte, 0, len(sourceAppID)+len(sourceWorkflowID)+len(dslHash)+24)
	for _, part := range []string{sourceAppID, sourceWorkflowID, dslHash} {
		canonical = appendLengthPrefixed(canonical, part)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

type Artifact struct {
	Kind                 Kind                  `json:"kind"`
	DSL                  []byte                `json:"dsl"`
	DSLHash              string                `json:"dsl_hash"`
	EnvVars              []EnvVarDeclaration   `json:"env_vars,omitempty"`
	CredentialSlots      []CredentialSlot      `json:"credential_slots,omitempty"`
	WorkflowTemplates    []WorkflowTemplate    `json:"workflow_templates,omitempty"`
	WorkflowToolBindings []WorkflowToolBinding `json:"workflow_tool_bindings,omitempty"`
	Digest               string                `json:"-"`
}

func (a *Artifact) ComputeDSLHash() string { return DSLHash(a.DSL) }

func (t WorkflowTemplate) ComputeDSLHash() string { return DSLHash(t.DSL) }

// DSLHash identifies one DSL by its bytes, in the form a bundle carries and a
// runner checks on arrival.
func DSLHash(dsl []byte) string {
	sum := sha256.Sum256(dsl)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// appendLengthPrefixed frames a value so that no two different field sequences
// can encode to the same bytes.
func appendLengthPrefixed(dst []byte, value string) []byte {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	return append(append(dst, length[:]...), value...)
}

// ComputeDigest identifies an artifact by everything it will make a runner do:
// the root DSL, every workflow it depends on, where those are called from, and
// the declarations a deployment fills in. A stored digest is re-checked on
// every read, so the dependency section is only appended once there is a
// dependency, leaving an artifact without workflow tools byte-identical to the
// ones already in the database.
func (a *Artifact) ComputeDigest() string {
	envVars := slices.Clone(a.EnvVars)
	slices.SortFunc(envVars, func(a, b EnvVarDeclaration) int {
		if c := cmp.Compare(a.TemplateID, b.TemplateID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ValueType, b.ValueType); c != 0 {
			return c
		}
		return cmp.Compare(a.Description, b.Description)
	})
	credentials := slices.Clone(a.CredentialSlots)
	slices.SortFunc(credentials, func(a, b CredentialSlot) int {
		if c := cmp.Compare(a.ProviderID, b.ProviderID); c != 0 {
			return c
		}
		return cmp.Compare(a.Category, b.Category)
	})
	canonical := make([]byte, 0, len(a.DSLHash)+len(envVars)*64+len(credentials)*64)
	appendField := func(value string) { canonical = appendLengthPrefixed(canonical, value) }
	appendCount := func(count int) {
		var value [8]byte
		binary.BigEndian.PutUint64(value[:], uint64(count))
		canonical = append(canonical, value[:]...)
	}
	appendField(string(a.Kind))
	appendField(a.DSLHash)
	appendCount(len(envVars))
	for _, env := range envVars {
		appendField(env.Key)
		appendField(string(env.ValueType))
		appendField(env.Description)
	}
	appendCount(len(credentials))
	for _, slot := range credentials {
		appendField(slot.ProviderID)
		appendField(string(slot.Category))
	}
	if a.hasWorkflowDependencies() {
		templates := slices.Clone(a.WorkflowTemplates)
		slices.SortFunc(templates, func(a, b WorkflowTemplate) int { return cmp.Compare(a.ID, b.ID) })
		bindings := slices.Clone(a.WorkflowToolBindings)
		slices.SortFunc(bindings, func(a, b WorkflowToolBinding) int {
			if c := cmp.Compare(a.CallerTemplateID, b.CallerTemplateID); c != 0 {
				return c
			}
			if c := cmp.Compare(a.ToolNodeID, b.ToolNodeID); c != 0 {
				return c
			}
			return cmp.Compare(a.CalleeTemplateID, b.CalleeTemplateID)
		})
		appendCount(len(templates))
		for _, template := range templates {
			appendField(template.ID)
			appendField(template.SourceAppID)
			appendField(template.SourceWorkflowID)
			appendField(template.SourceVersion)
			appendField(template.DSLHash)
		}
		appendCount(len(bindings))
		for _, binding := range bindings {
			appendField(binding.CallerTemplateID)
			appendField(binding.ToolNodeID)
			appendField(binding.CalleeTemplateID)
		}
		appendCount(len(envVars))
		for _, env := range envVars {
			appendField(env.TemplateID)
			appendField(env.Key)
		}
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// hasWorkflowDependencies reports whether anything the digest's dependency
// section describes is present. Nothing is for an artifact written before
// workflow tools existed, and its stored digest is re-checked on every read.
func (a *Artifact) hasWorkflowDependencies() bool {
	if len(a.WorkflowTemplates) > 0 || len(a.WorkflowToolBindings) > 0 {
		return true
	}
	return slices.ContainsFunc(a.EnvVars, func(env EnvVarDeclaration) bool { return env.TemplateID != "" })
}
