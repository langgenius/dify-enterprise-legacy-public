import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { PropsWithChildren } from 'react'
import type { ListEnvironmentDeployedAppsResponse, RuntimeState } from '@/server/api/appdeploy/v1'
import { dashboardEnvironmentClient } from '..'
import { useEnvironmentBlockingApps } from '../environments'

jest.mock('..', () => ({
  dashboardEnvironmentClient: {
    ListEnvironmentDeployedApps: jest.fn(),
  },
}))

const listEnvironmentDeployedApps = jest.mocked(dashboardEnvironmentClient.ListEnvironmentDeployedApps)

function response(states: RuntimeState[]): ListEnvironmentDeployedAppsResponse {
  return {
    data: states.map((runtimeState, index) => ({
      deploymentId: `deployment-${index}`,
      workspace: undefined,
      app: {
        id: `app-${index}`,
        displayName: `App ${index}`,
      },
      runtimeState,
      currentVersion: undefined,
      deployedAt: undefined,
      deployedBy: undefined,
      latestAttempt: undefined,
      occupiesPool: false,
      recentInvocationCount: 0,
    })),
    pagination: {
      totalCount: states.length,
      perPage: 100,
      currentPage: 1,
      totalPages: states.length > 0 ? 1 : 0,
    },
    workspaceOptions: [],
  }
}

function pagedResponse(
  states: RuntimeState[],
  currentPage: number,
  totalPages: number,
): ListEnvironmentDeployedAppsResponse {
  return {
    ...response(states),
    pagination: {
      totalCount: states.length,
      perPage: 100,
      currentPage,
      totalPages,
    },
  }
}

function wrapper({ children }: PropsWithChildren) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

describe('useEnvironmentBlockingApps', () => {
  beforeEach(() => {
    jest.useFakeTimers()
    listEnvironmentDeployedApps.mockReset()
  })

  afterEach(() => {
    jest.useRealTimers()
  })

  it('refreshes transitional blockers until undeploy completes', async () => {
    listEnvironmentDeployedApps
      .mockResolvedValueOnce(response(['RUNTIME_STATE_STOPPING']))
      .mockResolvedValue(response([]))

    const { result } = renderHook(() => useEnvironmentBlockingApps('environment-1', true), { wrapper })
    await waitFor(() => expect(result.current.data?.stoppingCount).toBe(1))
    expect(listEnvironmentDeployedApps).toHaveBeenCalledTimes(1)

    await act(async () => {
      jest.advanceTimersByTime(3000)
    })
    await waitFor(() => expect(result.current.data?.stoppingCount).toBe(0))
    expect(listEnvironmentDeployedApps).toHaveBeenCalledTimes(2)

    await act(async () => {
      jest.advanceTimersByTime(3000)
    })
    expect(listEnvironmentDeployedApps).toHaveBeenCalledTimes(2)
  })

  it('keeps starting apps in the undeploy-required group while polling them', async () => {
    listEnvironmentDeployedApps.mockResolvedValue(response([
      'RUNTIME_STATE_STARTING',
      'RUNTIME_STATE_STOPPING',
    ]))

    const { result } = renderHook(() => useEnvironmentBlockingApps('environment-1', true), { wrapper })
    await waitFor(() => expect(result.current.data).toMatchObject({
      undeployRequiredCount: 1,
      stoppingCount: 1,
      hasTransitionalApps: true,
      names: ['App 0'],
    }))
  })

  it('includes blockers from every page', async () => {
    listEnvironmentDeployedApps
      .mockResolvedValueOnce(pagedResponse(['RUNTIME_STATE_RUNNING'], 1, 2))
      .mockResolvedValueOnce(pagedResponse(['RUNTIME_STATE_STOPPING'], 2, 2))

    const { result } = renderHook(() => useEnvironmentBlockingApps('environment-1', true), { wrapper })
    await waitFor(() => expect(result.current.data).toMatchObject({
      undeployRequiredCount: 1,
      stoppingCount: 1,
      hasTransitionalApps: true,
      names: ['App 0'],
    }))
    expect(listEnvironmentDeployedApps).toHaveBeenNthCalledWith(2, expect.objectContaining({
      pageNumber: 2,
    }))
  })
})
