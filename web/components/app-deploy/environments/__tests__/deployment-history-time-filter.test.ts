import { createDeploymentHistoryTimeFilter } from '../deployment-history-time-filter'

describe('deployment history time filter', () => {
  test.each([
    ['24h', 24],
    ['7d', 7 * 24],
    ['30d', 30 * 24],
  ] as const)('creates a rolling %s window', (type, hours) => {
    const now = new Date('2026-09-02T08:00:00.000Z')
    const filter = createDeploymentHistoryTimeFilter(type, now)

    expect(filter.type).toBe(type)
    expect(filter.until).toBe(now.toISOString())
    expect(new Date(filter.until).getTime() - new Date(filter.since).getTime())
      .toBe(hours * 60 * 60 * 1000)
  })
})
