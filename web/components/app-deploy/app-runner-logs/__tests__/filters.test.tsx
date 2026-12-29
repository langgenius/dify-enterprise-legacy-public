import { fireEvent, render, screen, within } from '@testing-library/react'
import { initialAppRunnerLogFilterValue } from '../filter-value'
import { AppRunnerLogFilters } from '../filters'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

jest.mock('@/components/base/combobox', () => ({
  __esModule: true,
  default: ({ options, value, placeholder, onChange }: {
    options: Array<{
      label: string
      value: string
    }>
    value: string
    placeholder?: string
    onChange: (value: string) => void
  }) => (
    <div data-testid={placeholder} data-value={value}>
      {options.map(option => (
        <span key={option.value} data-testid="combobox-option">{option.label}</span>
      ))}
      <button type="button" onClick={() => onChange('all')}>select all</button>
    </div>
  ),
}))

const idleOptionState = {
  search: '',
  loading: false,
  loadingMore: false,
  hasMore: false,
  onSearchChange: jest.fn(),
  onLoadMore: jest.fn(),
}

describe('AppRunnerLogFilters', () => {
  it('puts the all option first and selects it by default', () => {
    render(
      <AppRunnerLogFilters
        value={initialAppRunnerLogFilterValue}
        environments={{
          ...idleOptionState,
          items: [{
            value: 'environment-1',
            label: 'Production',
          }],
        }}
        workspaces={{
          ...idleOptionState,
          items: [{
            value: 'workspace-1',
            label: 'Engineering',
          }],
        }}
        environmentManagementEnabled
        onChange={jest.fn()}
        onReset={jest.fn()}
      />,
    )

    const environments = screen.getByTestId('filter.allEnvironments')
    const workspaces = screen.getByTestId('filter.allWorkspaces')

    expect(environments).toHaveAttribute('data-value', 'all')
    expect(within(environments).getAllByTestId('combobox-option').map(option => option.textContent)).toEqual([
      'filter.allEnvironments',
      'filter.builtInEnvironment',
      'Production',
    ])
    expect(workspaces).toHaveAttribute('data-value', 'all')
    expect(within(workspaces).getAllByTestId('combobox-option').map(option => option.textContent)).toEqual([
      'filter.allWorkspaces',
      'Engineering',
    ])
  })

  it('maps the all option back to an empty filter value', () => {
    const onChange = jest.fn()
    const value = {
      ...initialAppRunnerLogFilterValue,
      environmentId: 'environment-1',
      workspaceId: 'workspace-1',
    }
    render(
      <AppRunnerLogFilters
        value={value}
        environments={{
          ...idleOptionState,
          items: [],
        }}
        workspaces={{
          ...idleOptionState,
          items: [],
        }}
        environmentManagementEnabled
        onChange={onChange}
        onReset={jest.fn()}
      />,
    )

    fireEvent.click(within(screen.getByTestId('filter.allEnvironments')).getByRole('button'))
    fireEvent.click(within(screen.getByTestId('filter.allWorkspaces')).getByRole('button'))

    expect(onChange).toHaveBeenNthCalledWith(1, {
      ...value,
      environmentId: '',
    })
    expect(onChange).toHaveBeenNthCalledWith(2, {
      ...value,
      workspaceId: '',
    })
  })

  it('hides the environment filter when environment management is disabled', () => {
    render(
      <AppRunnerLogFilters
        value={initialAppRunnerLogFilterValue}
        environments={{
          ...idleOptionState,
          items: [],
        }}
        workspaces={{
          ...idleOptionState,
          items: [],
        }}
        environmentManagementEnabled={false}
        onChange={jest.fn()}
        onReset={jest.fn()}
      />,
    )

    expect(screen.queryByTestId('filter.allEnvironments')).not.toBeInTheDocument()
    expect(screen.getByTestId('filter.allWorkspaces')).toBeInTheDocument()
  })

  it('shows the app a drill-down narrowed to and lets it go', () => {
    const onChange = jest.fn()
    const value = {
      ...initialAppRunnerLogFilterValue,
      appId: 'app-1',
    }
    render(
      <AppRunnerLogFilters
        value={value}
        appLabel="support-bot"
        environments={{
          ...idleOptionState,
          items: [],
        }}
        workspaces={{
          ...idleOptionState,
          items: [],
        }}
        environmentManagementEnabled
        onChange={onChange}
        onReset={jest.fn()}
      />,
    )

    expect(screen.getByText('filter.app')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'filter.clearApp' }))
    expect(onChange).toHaveBeenCalledWith({
      ...value,
      appId: '',
    })
  })

  it('shows no app chip without a drill-down', () => {
    render(
      <AppRunnerLogFilters
        value={initialAppRunnerLogFilterValue}
        environments={{
          ...idleOptionState,
          items: [],
        }}
        workspaces={{
          ...idleOptionState,
          items: [],
        }}
        environmentManagementEnabled
        onChange={jest.fn()}
        onReset={jest.fn()}
      />,
    )

    expect(screen.queryByRole('button', { name: 'filter.clearApp' })).not.toBeInTheDocument()
  })
})
