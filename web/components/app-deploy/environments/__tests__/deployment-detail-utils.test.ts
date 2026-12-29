import {
  failedDeploymentHistoryHref,
  operationOutcomeFromSearchParam,
  operationOutcomeSearchParam,
} from '../deployment-detail-utils'

describe('deployment history navigation', () => {
  test.each([
    ['in-progress', 'DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS'],
    ['succeeded', 'DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED'],
    ['failed', 'DEPLOYMENT_OPERATION_OUTCOME_FAILED'],
  ] as const)('maps %s to the operation outcome', (searchParam, outcome) => {
    expect(operationOutcomeFromSearchParam(searchParam)).toBe(outcome)
    expect(operationOutcomeSearchParam(outcome)).toBe(searchParam)
  })

  test.each([null, '', 'all', 'DEPLOYMENT_OPERATION_OUTCOME_FAILED'])('rejects unsupported outcome %s', (value) => {
    expect(operationOutcomeFromSearchParam(value)).toBeUndefined()
  })

  test('links directly to failed deployment history', () => {
    expect(failedDeploymentHistoryHref('environment-id')).toBe(
      '/dashboard/environments/environment-id?tab=history&outcome=failed',
    )
  })

  test('requires an environment id', () => {
    expect(() => failedDeploymentHistoryHref(undefined)).toThrow('environment id is required')
  })
})
