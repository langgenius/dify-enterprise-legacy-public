import type { TFunction } from 'i18next'
import { getAppRunnerLogColumns } from '../columns'

const translate = ((key: string) => key) as TFunction

describe('app runner log columns', () => {
  it('hides the environment column when environment management is disabled', () => {
    const columns = getAppRunnerLogColumns(translate, false)

    expect(columns.map(column => column.header)).not.toContain('table.environment')
  })

  it('shows the environment column when environment management is enabled', () => {
    const columns = getAppRunnerLogColumns(translate, true)

    expect(columns.map(column => column.header)).toContain('table.environment')
  })
})
