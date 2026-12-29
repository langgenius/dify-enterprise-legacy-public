const hourMilliseconds = 60 * 60 * 1000

export const deploymentHistoryTimeRangeTypes = ['24h', '7d', '30d'] as const

export type DeploymentHistoryTimeRangeType = typeof deploymentHistoryTimeRangeTypes[number]

const rangeMilliseconds: Record<DeploymentHistoryTimeRangeType, number> = {
  '24h': 24 * hourMilliseconds,
  '7d': 7 * 24 * hourMilliseconds,
  '30d': 30 * 24 * hourMilliseconds,
}

export type DeploymentHistoryTimeFilter = {
  type: DeploymentHistoryTimeRangeType
  since: string
  until: string
}

export function createDeploymentHistoryTimeFilter(
  type: DeploymentHistoryTimeRangeType,
  now = new Date(),
): DeploymentHistoryTimeFilter {
  return {
    type,
    since: new Date(now.getTime() - rangeMilliseconds[type]).toISOString(),
    until: now.toISOString(),
  }
}
