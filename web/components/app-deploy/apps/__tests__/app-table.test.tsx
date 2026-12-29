import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, screen, render as testingLibraryRender, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useApps } from '@/services/apps'
import { AppTable } from '../app-table'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

const mockPush = jest.fn()

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: mockPush }),
}))

jest.mock('@/services/apps', () => ({
  useApps: jest.fn(),
}))

let mockBackend: string | undefined = 'ENVIRONMENT_BACKEND_KUBERNETES'

jest.mock('@/services/environments', () => ({
  isEnvironmentManagementEnabled: (backend: string | undefined) => backend === 'ENVIRONMENT_BACKEND_KUBERNETES',
  useEnvironmentCapabilities: () => ({ data: { backend: mockBackend } }),
}))

jest.mock('@/services/workspaces', () => ({
  useWorkspaceOptions: () => ({
    data: {
      pages: [{
        data: [{
          id: 'ws-1',
          name: 'Support',
        }],
      }],
    },
    hasNextPage: false,
  }),
}))

Element.prototype.scrollIntoView = jest.fn()

const mockUseApps = jest.mocked(useApps)

let queryClient: QueryClient

beforeEach(() => {
  queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
})

afterEach(() => queryClient.clear())

function render(ui: ReactNode) {
  return testingLibraryRender(ui, {
    wrapper: ({ children }) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
  })
}

function lastRequest() {
  return mockUseApps.mock.lastCall![0]
}

const supportBot = {
  appId: 'app-1',
  name: 'support-bot',
  type: 'APP_TYPE_WORKFLOW',
  workspace: {
    id: 'ws-1',
    displayName: 'Support',
  },
  environments: [],
}

function returnApps(data: object[], invocationsUnavailable = false, extra: object = {}) {
  mockUseApps.mockReturnValue({
    isSuccess: true,
    isError: false,
    isFetching: false,
    ...extra,
    data: {
      data,
      pagination: {
        totalCount: data.length,
        totalPages: 1,
      },
      invocationsUnavailable,
    },
  } as unknown as ReturnType<typeof useApps>)
}

const busyBot = {
  ...supportBot,
  environments: [
    {
      builtIn: true,
      status: 'APP_DEPLOYMENT_STATUS_RUNNING',
    },
    {
      builtIn: false,
      environment: {
        id: 'prod-id',
        displayName: 'prod',
      },
      status: 'APP_DEPLOYMENT_STATUS_RUNNING',
    },
  ],
  invocations: {
    total: 1500,
    environments: [
      {
        builtIn: true,
        count: 100,
      },
      {
        builtIn: false,
        environment: {
          id: 'prod-id',
          displayName: 'prod',
        },
        count: 1400,
      },
    ],
  },
}

describe('AppTable', () => {
  it('shows an empty state instead of an empty table when there are no apps', () => {
    returnApps([])
    render(<AppTable />)

    expect(screen.getByText('list.emptyTitle')).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })

  it('opens an app from its name', () => {
    returnApps([supportBot])
    render(<AppTable />)

    expect(screen.getByRole('link', { name: 'support-bot' })).toHaveAttribute('href', '/dashboard/apps/app-1')
  })

  it('shows the complete app name and its ID when the name link receives focus', async () => {
    const name = 'A long application name '.repeat(20)
    returnApps([{
      ...supportBot,
      name,
    }])
    render(<AppTable />)

    fireEvent.focus(screen.getByRole('link', { name: name.trim() }))
    const tooltip = await screen.findByRole('tooltip')
    expect(tooltip).toHaveTextContent(name.trim())
    expect(tooltip).toHaveTextContent(supportBot.appId)
  })

  it('shows the complete creator name and email on focus', async () => {
    const creator = {
      name: 'A long creator name '.repeat(20).trim(),
      email: `${'long.email.'.repeat(20)}@example.com`,
    }
    returnApps([{
      ...supportBot,
      creator,
    }])
    render(<AppTable />)

    fireEvent.focus(screen.getByText(creator.name).parentElement!)
    const tooltip = await screen.findByRole('tooltip')
    expect(tooltip).toHaveTextContent(creator.name)
    expect(tooltip).toHaveTextContent(creator.email)
  })

  it('keeps the complete workspace ID accessible when its name is unavailable', async () => {
    const id = 'aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa'
    returnApps([{
      ...supportBot,
      workspace: { id },
    }])
    render(<AppTable />)

    fireEvent.focus(screen.getByText(id).parentElement!)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(id)
  })

  it('opens an app from anywhere on its row', () => {
    mockPush.mockClear()
    returnApps([supportBot])
    render(<AppTable />)

    fireEvent.click(screen.getByText('Support'))
    expect(mockPush).toHaveBeenCalledWith('/dashboard/apps/app-1')
  })

  it('does not navigate twice when the name link is clicked', () => {
    mockPush.mockClear()
    returnApps([supportBot])
    render(<AppTable />)

    fireEvent.click(screen.getByRole('link', { name: 'support-bot' }))
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('shows a readable placeholder for a creator who is gone', () => {
    returnApps([{
      appId: 'app-1',
      name: 'support-bot',
      type: 'APP_TYPE_WORKFLOW',
      workspace: {
        id: 'ws-1',
        displayName: 'Support',
      },
      environments: [],
    }])
    render(<AppTable />)

    expect(screen.getByText('support-bot')).toBeInTheDocument()
    expect(screen.getByText('type.APP_TYPE_WORKFLOW')).toBeInTheDocument()
    expect(screen.getByText('Support')).toBeInTheDocument()
    expect(screen.getByText('creator.unavailable')).toBeInTheDocument()
    expect(screen.getByText('environments.notDeployed')).toBeInTheDocument()
  })

  it('narrows by every selected status and marks the filter active with the count', async () => {
    const user = userEvent.setup()
    returnApps([supportBot])
    render(<AppTable />)

    await user.click(screen.getByRole('button', { name: 'filters.status' }))
    const options = screen.getAllByRole('menuitemcheckbox').map(option => option.textContent)
    expect(options).toEqual([
      'status.APP_DEPLOYMENT_STATUS_RUNNING',
      'status.APP_DEPLOYMENT_STATUS_DEPLOYING',
      'status.APP_DEPLOYMENT_STATUS_FAILED',
      'status.APP_DEPLOYMENT_STATUS_ABNORMAL',
      'environments.notDeployed',
    ])
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'status.APP_DEPLOYMENT_STATUS_FAILED' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'status.APP_DEPLOYMENT_STATUS_ABNORMAL' }))

    expect(lastRequest().statuses).toEqual([
      'DASHBOARD_APP_STATUS_FILTER_FAILED',
      'DASHBOARD_APP_STATUS_FILTER_ABNORMAL',
    ])
    expect(within(screen.getByRole('button', { name: 'filters.status' })).getByText('2')).toBeInTheDocument()
  })

  it('sends workspaces and types alongside statuses', async () => {
    const user = userEvent.setup()
    returnApps([supportBot])
    render(<AppTable />)

    await user.click(screen.getByRole('button', { name: 'filters.workspace' }))
    await user.click(screen.getByRole('option', { name: 'Support' }))
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'filters.type' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'type.APP_TYPE_WORKFLOW' }))

    expect(lastRequest()).toMatchObject({
      workspaceIds: ['ws-1'],
      appTypes: ['APP_TYPE_WORKFLOW'],
      statuses: [],
      pageNumber: 1,
    })
  })

  it('asks for an environment on its way out under the deploying option', async () => {
    const user = userEvent.setup()
    returnApps([supportBot])
    render(<AppTable />)

    await user.click(screen.getByRole('button', { name: 'filters.status' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'status.APP_DEPLOYMENT_STATUS_DEPLOYING' }))

    expect(lastRequest().statuses).toEqual([
      'DASHBOARD_APP_STATUS_FILTER_DEPLOYING',
      'DASHBOARD_APP_STATUS_FILTER_UNDEPLOYING',
    ])
  })

  it('keeps the search and filters up while a cleared filter is still unanswered', () => {
    returnApps([], false, { isPlaceholderData: true })
    render(<AppTable />)

    expect(screen.queryByText('list.emptyTitle')).not.toBeInTheDocument()
    expect(screen.queryByText('list.clearFilters')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'filters.status' })).toBeInTheDocument()
  })

  it('covers the previous rows while a new sort or filter is still loading', () => {
    returnApps([supportBot], false, {
      isFetching: true,
      isPlaceholderData: true,
    })
    const { unmount } = render(<AppTable />)

    expect(screen.getByText('support-bot')).toBeInTheDocument()
    expect(screen.getByTestId('table-refreshing')).toBeInTheDocument()
    unmount()

    returnApps([supportBot], false, { isFetching: true })
    render(<AppTable />)
    expect(screen.queryByTestId('table-refreshing')).not.toBeInTheDocument()
  })

  it('offers to clear the filters when nothing matches', async () => {
    const user = userEvent.setup()
    returnApps([supportBot])
    render(<AppTable />)
    await user.click(screen.getByRole('button', { name: 'filters.type' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'type.APP_TYPE_CHAT' }))

    returnApps([])
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'type.APP_TYPE_COMPLETION' }))
    expect(screen.getByText('list.noMatchTitle')).toBeInTheDocument()
    expect(screen.queryByText('list.emptyTitle')).not.toBeInTheDocument()

    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'list.clearFilters' }))
    expect(lastRequest().appTypes).toEqual([])
  })

  it('cycles the name sort through ascending, descending and back to the busiest first', () => {
    returnApps([supportBot])
    render(<AppTable />)
    const header = () => screen.getByRole('button', { name: 'columns.name' })

    expect(lastRequest()).toMatchObject({
      sortBy: 'DASHBOARD_APP_SORT_BY_INVOCATIONS',
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_DESCENDING',
    })
    fireEvent.click(header())
    expect(lastRequest()).toMatchObject({
      sortBy: 'DASHBOARD_APP_SORT_BY_NAME',
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_ASCENDING',
    })
    fireEvent.click(header())
    expect(lastRequest().sortOrder).toBe('DASHBOARD_APP_SORT_ORDER_DESCENDING')
    fireEvent.click(header())
    expect(lastRequest()).toMatchObject({
      sortBy: 'DASHBOARD_APP_SORT_BY_INVOCATIONS',
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_DESCENDING',
    })
  })

  it('flips the call sort to the quietest first and back', () => {
    returnApps([supportBot])
    render(<AppTable />)
    const header = () => screen.getByRole('button', { name: 'columns.invocations' })

    fireEvent.click(header())
    expect(lastRequest()).toMatchObject({
      sortBy: 'DASHBOARD_APP_SORT_BY_INVOCATIONS',
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_ASCENDING',
    })
    fireEvent.click(header())
    expect(lastRequest().sortOrder).toBe('DASHBOARD_APP_SORT_ORDER_DESCENDING')
  })

  it('totals calls across environments and splits them on focus', async () => {
    returnApps([busyBot])
    render(<AppTable />)

    fireEvent.focus(screen.getByText('1,500').closest('[tabindex]') as HTMLElement)
    const tooltip = await screen.findByRole('tooltip')
    expect(tooltip).toHaveTextContent('environments.builtIn100')
    expect(tooltip).toHaveTextContent('prod1,400')
  })

  it('shows 0 for a deployed app nobody called and — for one never deployed', () => {
    returnApps([
      {
        ...busyBot,
        appId: 'app-2',
        invocations: {
          total: 0,
          environments: [],
        },
      },
      supportBot,
    ])
    render(<AppTable />)

    expect(screen.getByText('0')).toBeInTheDocument()
    expect(screen.getByText('—')).toBeInTheDocument()
  })

  it('never shows 0 when call counts cannot be read, and says why the order changed', () => {
    returnApps([supportBot, {
      ...busyBot,
      appId: 'app-2',
      invocations: undefined,
    }], true)
    render(<AppTable />)

    expect(screen.getAllByText('—')).toHaveLength(2)
    expect(screen.queryByText('0')).not.toBeInTheDocument()
    expect(screen.getByText('invocations.sortFallback')).toBeInTheDocument()
  })

  it('names the column by deployment status where environments are not in use', () => {
    returnApps([supportBot])
    const { unmount } = render(<AppTable />)
    expect(screen.getByRole('columnheader', { name: 'columns.environments' })).toBeInTheDocument()
    unmount()

    mockBackend = undefined
    render(<AppTable />)
    expect(screen.getByRole('columnheader', { name: 'columns.deploymentStatus' })).toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'columns.environments' })).not.toBeInTheDocument()
    mockBackend = 'ENVIRONMENT_BACKEND_KUBERNETES'
  })
})
