// Package appdeploy owns the deployment control-plane model.
package appdeploy

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type PreparationFailureKind string

const (
	PreparationFailureRevisionInvalid       PreparationFailureKind = "revision_invalid"
	PreparationFailureInputInvalid          PreparationFailureKind = "input_invalid"
	PreparationFailureCredentialUnavailable PreparationFailureKind = "credential_unavailable"
	PreparationFailureRuntimeUnavailable    PreparationFailureKind = "runtime_unavailable"
	PreparationFailureInternal              PreparationFailureKind = "internal"
)

var preparationFailureKinds = memberSet[PreparationFailureKind]{
	PreparationFailureRevisionInvalid,
	PreparationFailureInputInvalid,
	PreparationFailureCredentialUnavailable,
	PreparationFailureRuntimeUnavailable,
	PreparationFailureInternal,
}

func (k PreparationFailureKind) Valid() bool { return preparationFailureKinds.valid(k) }

// FailureMessageLimit bounds a failure's text on both sides of the control
// protocol: the runner that reports one, and the control plane that stores it.
const FailureMessageLimit = 1024

func TruncateFailureMessage(message string) string {
	if utf8.RuneCountInString(message) <= FailureMessageLimit {
		return message
	}
	return string([]rune(message)[:FailureMessageLimit-1]) + "\u2026"
}

type memberSet[T ~string] []T

func (ms memberSet[T]) valid(v T) bool {
	return slices.Contains(ms, v)
}

func (ms memberSet[T]) strings() []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = string(m)
	}
	return out
}

type RevisionStatus string

const (
	RevisionStatusPreparing RevisionStatus = "preparing"
	RevisionStatusReady     RevisionStatus = "ready"
	RevisionStatusApplied   RevisionStatus = "applied"
	RevisionStatusFailed    RevisionStatus = "failed"
)

var revisionStatuses = memberSet[RevisionStatus]{
	RevisionStatusPreparing,
	RevisionStatusReady,
	RevisionStatusApplied,
	RevisionStatusFailed,
}

func (s RevisionStatus) String() string { return string(s) }

func (RevisionStatus) Values() []string { return revisionStatuses.strings() }

type EnvironmentStatus string

const (
	EnvironmentStatusPending  EnvironmentStatus = "pending"
	EnvironmentStatusReady    EnvironmentStatus = "ready"
	EnvironmentStatusFailed   EnvironmentStatus = "failed"
	EnvironmentStatusDeleting EnvironmentStatus = "deleting"
)

var environmentStatuses = memberSet[EnvironmentStatus]{
	EnvironmentStatusPending,
	EnvironmentStatusReady,
	EnvironmentStatusFailed,
	EnvironmentStatusDeleting,
}

func (s EnvironmentStatus) String() string { return string(s) }

func (EnvironmentStatus) Values() []string { return environmentStatuses.strings() }

type EnvironmentMode string

const (
	EnvironmentModeShared   EnvironmentMode = "shared"
	EnvironmentModeIsolated EnvironmentMode = "isolated"
)

var environmentModes = memberSet[EnvironmentMode]{EnvironmentModeShared, EnvironmentModeIsolated}

func (m EnvironmentMode) Valid() bool { return environmentModes.valid(m) }

func (m EnvironmentMode) String() string { return string(m) }

func (EnvironmentMode) Values() []string { return environmentModes.strings() }

type EnvironmentBackend string

const (
	EnvironmentBackendKubernetes EnvironmentBackend = "kubernetes"
	EnvironmentBackendExternal   EnvironmentBackend = "external"
)

var environmentBackends = memberSet[EnvironmentBackend]{EnvironmentBackendKubernetes, EnvironmentBackendExternal}

func (b EnvironmentBackend) Valid() bool { return environmentBackends.valid(b) }

func (b EnvironmentBackend) String() string { return string(b) }

func (EnvironmentBackend) Values() []string { return environmentBackends.strings() }

type DeploymentStatus string

const (
	DeploymentStatusUndeployed  DeploymentStatus = "undeployed"
	DeploymentStatusDeploying   DeploymentStatus = "deploying"
	DeploymentStatusUndeploying DeploymentStatus = "undeploying"
	DeploymentStatusRunning     DeploymentStatus = "running"
	DeploymentStatusInvalid     DeploymentStatus = "invalid"
)

var deploymentStatuses = memberSet[DeploymentStatus]{
	DeploymentStatusUndeployed,
	DeploymentStatusDeploying,
	DeploymentStatusUndeploying,
	DeploymentStatusRunning,
	DeploymentStatusInvalid,
}

func (s DeploymentStatus) Valid() bool { return deploymentStatuses.valid(s) }

func (s DeploymentStatus) String() string { return string(s) }

// InstanceState is what a deployment's runtime instance is doing, read from the
// app-runner's own reports. DeploymentStatus above answers a different
// question — how far the control plane got with the last deploy — and the two
// are never interchangeable.
type InstanceState string

const (
	InstanceStateUndeployed InstanceState = "undeployed"
	InstanceStateStarting   InstanceState = "starting"
	InstanceStateRunning    InstanceState = "running"
	InstanceStateStopping   InstanceState = "stopping"
	InstanceStateError      InstanceState = "error"
	InstanceStateUnknown    InstanceState = "unknown"
)

var instanceStates = memberSet[InstanceState]{
	InstanceStateUndeployed,
	InstanceStateStarting,
	InstanceStateRunning,
	InstanceStateStopping,
	InstanceStateError,
	InstanceStateUnknown,
}

func (s InstanceState) Valid() bool { return instanceStates.valid(s) }

// WorkflowStatusAbandoned is the one workflow status the app runner writes that
// graphon does not define: a run whose worker died before reporting any verdict.
// It lives here because the runner writes it and the console reads it, and the
// two agree on nothing else about workflow status -- every other value passes
// through from graphon untouched.
const WorkflowStatusAbandoned = "abandoned"

type PluginCategory string

const (
	PluginCategoryModel PluginCategory = "model"
	PluginCategoryTool  PluginCategory = "tool"
)

var pluginCategories = memberSet[PluginCategory]{PluginCategoryModel, PluginCategoryTool}

func (c PluginCategory) Valid() bool { return pluginCategories.valid(c) }

func (c PluginCategory) String() string { return string(c) }

func (PluginCategory) Values() []string { return pluginCategories.strings() }

type EnvVarValueSource string

const (
	EnvVarValueSourceConfigured   EnvVarValueSource = "configured"
	EnvVarValueSourceLastDeployed EnvVarValueSource = "last_deployed"
	EnvVarValueSourceCustom       EnvVarValueSource = "custom"
)

var envVarValueSources = memberSet[EnvVarValueSource]{
	EnvVarValueSourceConfigured,
	EnvVarValueSourceLastDeployed,
	EnvVarValueSourceCustom,
}

func (s EnvVarValueSource) Valid() bool { return envVarValueSources.valid(s) }

func (s EnvVarValueSource) String() string { return string(s) }

func (EnvVarValueSource) Values() []string { return envVarValueSources.strings() }

// EnvVarValueType is the canonical type of an environment variable value as
// surfaced to the deploy UI and carried to the runtime. The DSL's finer
// integer/float tokens collapse to number; only secret values are encrypted at
// rest and masked on readback.
type EnvVarValueType string

const (
	EnvVarValueTypeString EnvVarValueType = "string"
	EnvVarValueTypeNumber EnvVarValueType = "number"
	EnvVarValueTypeSecret EnvVarValueType = "secret"
	EnvVarValueTypeLLM    EnvVarValueType = "llm"
)

var envVarValueTypes = memberSet[EnvVarValueType]{
	EnvVarValueTypeString,
	EnvVarValueTypeNumber,
	EnvVarValueTypeSecret,
	EnvVarValueTypeLLM,
}

func (t EnvVarValueType) Valid() bool { return envVarValueTypes.valid(t) }

func (t EnvVarValueType) String() string { return string(t) }

func (EnvVarValueType) Values() []string { return envVarValueTypes.strings() }

// NormalizeEnvVarValueType maps a raw DSL value_type token onto the canonical
// taxonomy. integer/float/number collapse to number.
func NormalizeEnvVarValueType(raw string) EnvVarValueType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "string":
		return EnvVarValueTypeString
	case "secret":
		return EnvVarValueTypeSecret
	case "number", "integer", "float":
		return EnvVarValueTypeNumber
	case "llm":
		return EnvVarValueTypeLLM
	default:
		return ""
	}
}

type RevisionRetirementState string

const (
	RevisionRetirementStatePending RevisionRetirementState = "PENDING"
	RevisionRetirementStatePruned  RevisionRetirementState = "PRUNED"
)

var revisionRetirementStates = memberSet[RevisionRetirementState]{
	RevisionRetirementStatePending,
	RevisionRetirementStatePruned,
}

func (s RevisionRetirementState) String() string { return string(s) }

func (RevisionRetirementState) Values() []string { return revisionRetirementStates.strings() }
