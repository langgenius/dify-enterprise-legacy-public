import {
  appRunnerLogFilterValueFrom,
  appRunnerLogsHref,
  builtInEnvironmentValue,
  initialAppRunnerLogFilterValue,
  normalizeSelectedTimeRange,
  toAppRunnerLogFilter,
} from '../filter-value'

describe('app runner log time range', () => {
  test('defaults to the 24 hour preset', () => {
    expect(initialAppRunnerLogFilterValue.timeRange).toEqual({ type: '24h' })
  })

  test.each([
    ['24h', 24],
    ['7d', 24 * 7],
    ['30d', 24 * 30],
  ] as const)('converts the %s preset to a rolling window', (type, hours) => {
    const value = {
      ...initialAppRunnerLogFilterValue,
      timeRange: { type },
    }
    const filter = toAppRunnerLogFilter(value, true)

    expect(new Date(filter.until!).getTime() - new Date(filter.since!).getTime()).toBe(hours * 60 * 60 * 1000)
  })

  test('expands selected dates to inclusive local calendar days', () => {
    const now = new Date(2026, 7, 31, 12, 30)
    const value = normalizeSelectedTimeRange({
      from: new Date(2026, 7, 29, 14, 20),
      to: new Date(2026, 7, 30, 8, 10),
    }, now)

    expect(value.from).toEqual(new Date(2026, 7, 29, 0, 0, 0, 0))
    expect(value.to).toEqual(new Date(2026, 7, 30, 23, 59, 59, 999))
  })

  test('does not query beyond the current time', () => {
    const now = new Date(2026, 7, 31, 12, 30)
    const value = normalizeSelectedTimeRange({
      from: new Date(2026, 7, 31),
      to: new Date(2026, 7, 31),
    }, now)

    expect(value.to).toEqual(now)
  })

  test('rejects an incomplete range', () => {
    const value = {
      ...initialAppRunnerLogFilterValue,
      timeRange: {
        type: 'custom' as const,
        range: { from: new Date(2026, 7, 31) },
      },
    }

    expect(() => toAppRunnerLogFilter(value, true)).toThrow('app runner log time range is incomplete')
  })

  test('trims the application name keyword', () => {
    const filter = toAppRunnerLogFilter({
      ...initialAppRunnerLogFilterValue,
      appName: '  support  ',
    }, true)

    expect(filter.appName).toBe('support')
    expect(filter.appIds).toEqual([])
  })

  test('forces the built-in scope when environment management is disabled', () => {
    const filter = toAppRunnerLogFilter({
      ...initialAppRunnerLogFilterValue,
      environmentId: 'managed-environment-id',
    }, false)

    expect(filter.environmentScope).toBe('ENVIRONMENT_SCOPE_BUILT_IN')
    expect(filter.environmentIds).toEqual([])
  })
})

describe('drilling down into app runner logs', () => {
  const appId = '0b6f9f4e-6b1e-4d44-9d7e-3d8f0b3c1a11'
  const environmentId = '5a1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d'

  test('arrives filtered by the app and environment the link named', () => {
    const value = appRunnerLogFilterValueFrom(new URL(appRunnerLogsHref(appId, environmentId), 'http://console').searchParams)
    const filter = toAppRunnerLogFilter(value, true)

    expect(filter.appIds).toEqual([appId])
    expect(filter.environmentScope).toBe('ENVIRONMENT_SCOPE_MANAGED')
    expect(filter.environmentIds).toEqual([environmentId])
  })

  test('keeps every environment when the link names only the app', () => {
    const value = appRunnerLogFilterValueFrom(new URL(appRunnerLogsHref(appId), 'http://console').searchParams)

    expect(toAppRunnerLogFilter(value, true)).toMatchObject({
      appIds: [appId],
      environmentScope: 'ENVIRONMENT_SCOPE_ALL',
    })
  })

  test('reads built-in as its own environment', () => {
    const value = appRunnerLogFilterValueFrom(new URL(appRunnerLogsHref(appId, builtInEnvironmentValue), 'http://console').searchParams)

    expect(toAppRunnerLogFilter(value, true).environmentScope).toBe('ENVIRONMENT_SCOPE_BUILT_IN')
  })

  test('drops parameters the server would reject instead of failing the page', () => {
    const value = appRunnerLogFilterValueFrom(new URLSearchParams({
      appId: 'not-an-id',
      environmentId: 'prod',
    }))

    expect(value).toEqual(initialAppRunnerLogFilterValue)
  })
})
