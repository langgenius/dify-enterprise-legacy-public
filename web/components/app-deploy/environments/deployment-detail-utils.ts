import type {
  DeploymentOperation,
  DeploymentOperationFailureCode,
  DeploymentOperationOutcome,
  NamedRef,
  RuntimeState,
} from '@/server/api/appdeploy/v1'

export type VisibleRuntimeState = Exclude<RuntimeState, 'RUNTIME_STATE_UNSPECIFIED' | 'RUNTIME_STATE_UNDEPLOYED'>
export type VisibleDeploymentOperationOutcome = Exclude<DeploymentOperationOutcome, 'DEPLOYMENT_OPERATION_OUTCOME_UNSPECIFIED'>

const operationOutcomeBySearchParam = {
  'in-progress': 'DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS',
  'succeeded': 'DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED',
  'failed': 'DEPLOYMENT_OPERATION_OUTCOME_FAILED',
} as const satisfies Record<string, VisibleDeploymentOperationOutcome>

const searchParamByOperationOutcome: Record<VisibleDeploymentOperationOutcome, keyof typeof operationOutcomeBySearchParam> = {
  DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS: 'in-progress',
  DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED: 'succeeded',
  DEPLOYMENT_OPERATION_OUTCOME_FAILED: 'failed',
}

export const runtimeStateKeys: Record<VisibleRuntimeState, string> = {
  RUNTIME_STATE_RUNNING: 'apps.state.running',
  RUNTIME_STATE_STARTING: 'apps.state.starting',
  RUNTIME_STATE_STOPPING: 'apps.state.stopping',
  RUNTIME_STATE_ERROR: 'apps.state.error',
  RUNTIME_STATE_UNKNOWN: 'apps.state.unknown',
}

export const operationOutcomeKeys: Record<DeploymentOperationOutcome, string> = {
  DEPLOYMENT_OPERATION_OUTCOME_UNSPECIFIED: 'history.outcome.inProgress',
  DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS: 'history.outcome.inProgress',
  DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED: 'history.outcome.succeeded',
  DEPLOYMENT_OPERATION_OUTCOME_FAILED: 'history.outcome.failed',
}

export function operationOutcomeFromSearchParam(value: string | null): VisibleDeploymentOperationOutcome | undefined {
  return value && value in operationOutcomeBySearchParam
    ? operationOutcomeBySearchParam[value as keyof typeof operationOutcomeBySearchParam]
    : undefined
}

export function operationOutcomeSearchParam(outcome: VisibleDeploymentOperationOutcome): string {
  return searchParamByOperationOutcome[outcome]
}

export function failedDeploymentHistoryHref(environmentId: string | undefined): string {
  if (!environmentId)
    throw new Error('environment id is required')
  return `/dashboard/environments/${environmentId}?tab=history&outcome=${operationOutcomeSearchParam('DEPLOYMENT_OPERATION_OUTCOME_FAILED')}`
}

export function formatTimestamp(value: string | undefined): string {
  return value ? new Date(value).toLocaleString() : '—'
}

export function formatDuration(durationMilliseconds: number | undefined, requestedAt: string | undefined, finalizedAt: string | undefined): string {
  if (durationMilliseconds !== undefined)
    return `${Math.floor(durationMilliseconds / 60000)}m ${Math.floor((durationMilliseconds % 60000) / 1000)}s`

  if (requestedAt && !finalizedAt) {
    const elapsedMilliseconds = Math.max(0, Date.now() - new Date(requestedAt).getTime())
    return `${Math.floor(elapsedMilliseconds / 60000)}m ${Math.floor((elapsedMilliseconds % 60000) / 1000)}s`
  }

  return '—'
}

export function referenceName(reference: NamedRef | undefined): string | undefined {
  return reference?.displayName || undefined
}

function isFailureOutcome(outcome: DeploymentOperationOutcome | undefined): boolean {
  return outcome === 'DEPLOYMENT_OPERATION_OUTCOME_FAILED'
}

export function operationFailureMessage(operation: DeploymentOperation): string | undefined {
  if (!isFailureOutcome(operation.outcome))
    return undefined
  return operation.failureMessage || undefined
}

const failureCodePrefix = 'DEPLOYMENT_OPERATION_FAILURE_CODE_'

// The code is an identifier an operator quotes in a support thread, so it stays
// verbatim rather than being translated; only the enum prefix is dropped.
export function operationFailureCode(code: DeploymentOperationFailureCode | undefined): string | undefined {
  if (!code || code === 'DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED')
    return undefined
  return code.slice(failureCodePrefix.length)
}
