import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type {
  CreateEnvironmentRequest,
  DeploymentOperationOutcome,
  Environment,
  EnvironmentBackend,
  EnvironmentDeployedAppSortBy,
  EnvironmentDeployedAppSortOrder,
  EnvironmentMode,
  EnvironmentStatus,
  ListEnvironmentDeployedAppsResponse,
  ListEnvironmentsRequest,
  RuntimeState,
  UndeployEnvironmentAppRequest,
  UpdateEnvironmentDeployedAppResourcesRequest,
  UpdateEnvironmentRequest,
} from '@/server/api/appdeploy/v1'
import { dashboardDeploymentOperationClient, dashboardEnvironmentClient } from '.'

export type {
  Environment,
  EnvironmentActivity,
  EnvironmentBackend,
  EnvironmentDeployedApp,
  EnvironmentMode,
} from '@/server/api/appdeploy/v1'

const ENVIRONMENT_QUERY_KEY = ['app-deploy', 'environments'] as const
const environmentListQueryKey = () => [...ENVIRONMENT_QUERY_KEY, 'list'] as const
const environmentQueryKeys = {
  lists: environmentListQueryKey,
  list: (input: ListEnvironmentsRequest) => [...environmentListQueryKey(), input] as const,
  detail: (environmentId: string) => [...ENVIRONMENT_QUERY_KEY, 'detail', environmentId] as const,
  capabilities: [...ENVIRONMENT_QUERY_KEY, 'capabilities'] as const,
  deployedApps: (input: EnvironmentDeployedAppsParams) => [...ENVIRONMENT_QUERY_KEY, 'deployed-apps', input] as const,
  deploymentOperations: (input: DeploymentOperationsParams) => [...ENVIRONMENT_QUERY_KEY, 'deployment-operations', input] as const,
}

export function isEnvironmentManagementEnabled(backend: EnvironmentBackend | undefined) {
  return backend === 'ENVIRONMENT_BACKEND_KUBERNETES'
}

function normalizeInt64(value: number | string | undefined): number | undefined {
  return value === undefined ? undefined : Number(value)
}

function normalizeEnvironmentDeployedApps(
  response: ListEnvironmentDeployedAppsResponse,
): ListEnvironmentDeployedAppsResponse {
  return {
    ...response,
    data: response.data?.map(app => ({
      ...app,
      recentInvocationCount: normalizeInt64(app.recentInvocationCount),
    })),
  }
}

export type VisibleEnvironmentStatus = Exclude<
  EnvironmentStatus,
  'ENVIRONMENT_STATUS_DELETING'
>

function isTransitionalStatus(status: EnvironmentStatus | undefined): boolean {
  return status === 'ENVIRONMENT_STATUS_PENDING'
}

export function useEnvironments(input: ListEnvironmentsRequest) {
  return useQuery({
    queryKey: environmentQueryKeys.list(input),
    queryFn: () => dashboardEnvironmentClient.ListEnvironments(input),
    refetchInterval(query) {
      const environments = query.state.data?.data ?? []
      return environments.some(environment => isTransitionalStatus(environment.status))
        ? 3000
        : undefined
    },
  })
}

export function useEnvironment(environmentId: string) {
  return useQuery({
    queryKey: environmentQueryKeys.detail(environmentId),
    queryFn: () => dashboardEnvironmentClient.GetEnvironment({ environmentId }),
    enabled: Boolean(environmentId),
  })
}

// Asking for the ids explicitly is what makes a missing row mean zero rather
// than unknown: the server answers for every id it was handed.
export function useEnvironmentActivity(environmentIds: string[]) {
  const ids = [...environmentIds].sort()
  return useQuery({
    queryKey: [...ENVIRONMENT_QUERY_KEY, 'activity', ids] as const,
    queryFn: async () => {
      const response = await dashboardEnvironmentClient.GetEnvironmentActivity({ environmentIds: ids })
      return {
        ...response,
        data: response.data?.map(activity => ({
          ...activity,
          invocationCount: normalizeInt64(activity.invocationCount),
          failedInvocationCount: normalizeInt64(activity.failedInvocationCount),
          failedDeploymentCount: normalizeInt64(activity.failedDeploymentCount),
          deployedAppCount: normalizeInt64(activity.deployedAppCount),
        })),
      }
    },
    enabled: ids.length > 0,
  })
}

export type EnvironmentDeployedAppsParams = {
  environmentId: string
  search?: string
  workspaceId?: string
  runtimeState?: RuntimeState
  sortBy: EnvironmentDeployedAppSortBy
  sortOrder: EnvironmentDeployedAppSortOrder
  pageNumber: number
  resultsPerPage: number
}

export function useEnvironmentDeployedApps(params: EnvironmentDeployedAppsParams) {
  return useQuery({
    queryKey: environmentQueryKeys.deployedApps(params),
    queryFn: async () => normalizeEnvironmentDeployedApps(
      await dashboardEnvironmentClient.ListEnvironmentDeployedApps({
        environmentId: params.environmentId,
        search: params.search?.trim() || undefined,
        appIds: [],
        workspaceIds: params.workspaceId?.trim() ? [params.workspaceId.trim()] : [],
        runtimeStates: params.runtimeState ? [params.runtimeState] : [],
        sortBy: params.sortBy,
        sortOrder: params.sortOrder,
        pageNumber: params.pageNumber,
        resultsPerPage: params.resultsPerPage,
      }),
    ),
    enabled: Boolean(params.environmentId),
    refetchInterval(query) {
      return query.state.data?.data?.some(app => app.runtimeState === 'RUNTIME_STATE_STARTING' || app.runtimeState === 'RUNTIME_STATE_STOPPING')
        ? 3000
        : undefined
    },
  })
}

const BLOCKING_APP_NAME_LIMIT = 20
const BLOCKING_APP_PAGE_SIZE = 100
const BLOCKING_RUNTIME_STATES: RuntimeState[] = [
  'RUNTIME_STATE_RUNNING',
  'RUNTIME_STATE_STARTING',
  'RUNTIME_STATE_STOPPING',
  'RUNTIME_STATE_ERROR',
  'RUNTIME_STATE_UNKNOWN',
]

async function listEnvironmentBlockingApps(environmentId: string) {
  const deployedApps: NonNullable<ListEnvironmentDeployedAppsResponse['data']> = []
  let pageNumber = 1
  let totalPages = 1
  do {
    const response = await dashboardEnvironmentClient.ListEnvironmentDeployedApps({
      environmentId,
      search: undefined,
      appIds: [],
      workspaceIds: [],
      runtimeStates: BLOCKING_RUNTIME_STATES,
      pageNumber,
      resultsPerPage: BLOCKING_APP_PAGE_SIZE,
    })
    if (!response.pagination || !response.data || response.pagination.totalPages === undefined)
      throw new Error('ListEnvironmentDeployedApps returned an invalid response')
    deployedApps.push(...response.data)
    totalPages = response.pagination.totalPages
    pageNumber++
  } while (pageNumber <= totalPages)

  const requiresUndeploy = deployedApps.filter(app => app.runtimeState !== 'RUNTIME_STATE_STOPPING')
  const stopping = deployedApps.filter(app => app.runtimeState === 'RUNTIME_STATE_STOPPING')
  const namedApps = requiresUndeploy.length > 0 ? requiresUndeploy : stopping
  return {
    undeployRequiredCount: requiresUndeploy.length,
    stoppingCount: stopping.length,
    names: namedApps
      .slice(0, BLOCKING_APP_NAME_LIMIT)
      .map(deployed => deployed.app?.displayName)
      .filter((name): name is string => Boolean(name)),
    hasTransitionalApps: deployedApps.some(app => app.runtimeState === 'RUNTIME_STATE_STARTING' || app.runtimeState === 'RUNTIME_STATE_STOPPING'),
  }
}

export function useEnvironmentBlockingApps(environmentId: string, enabled: boolean) {
  return useQuery({
    queryKey: [...ENVIRONMENT_QUERY_KEY, 'blocking-apps', environmentId],
    queryFn: () => listEnvironmentBlockingApps(environmentId),
    enabled: enabled && Boolean(environmentId),
    refetchInterval(query) {
      return query.state.data?.hasTransitionalApps ? 3000 : undefined
    },
  })
}

export type DeploymentOperationsParams = {
  environmentId: string
  appId?: string
  since: string
  until: string
  type?: 'DEPLOYMENT_OPERATION_TYPE_DEPLOY' | 'DEPLOYMENT_OPERATION_TYPE_UNDEPLOY'
  outcome?: DeploymentOperationOutcome
  pageNumber: number
  resultsPerPage: number
}

export function useDeploymentOperations(params: DeploymentOperationsParams) {
  return useQuery({
    queryKey: environmentQueryKeys.deploymentOperations(params),
    queryFn: () => dashboardDeploymentOperationClient.ListDeploymentOperations({
      since: params.since,
      until: params.until,
      environmentIds: [params.environmentId],
      appIds: params.appId ? [params.appId] : [],
      workspaceIds: [],
      operatorIds: [],
      operationTypes: params.type ? [params.type] : [],
      outcomes: params.outcome ? [params.outcome] : [],
      failureCodes: [],
      pageNumber: params.pageNumber,
      resultsPerPage: params.resultsPerPage,
    }),
    enabled: Boolean(params.environmentId),
    refetchInterval(query) {
      return query.state.data?.data?.some(operation => operation.outcome === 'DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS')
        ? 3000
        : undefined
    },
  })
}

export function useEnvironmentDeploymentAppOptions(environmentId: string, displayName: string) {
  return useInfiniteQuery({
    queryKey: [...ENVIRONMENT_QUERY_KEY, 'deployment-app-options', environmentId, displayName],
    queryFn: ({ pageParam }) => dashboardDeploymentOperationClient.ListOperationApps({
      environmentId,
      search: displayName.trim() || undefined,
      pageNumber: pageParam,
      resultsPerPage: 20,
    }),
    initialPageParam: 1,
    getNextPageParam: (lastPage) => {
      const currentPage = lastPage.pagination?.currentPage ?? 0
      const totalPages = lastPage.pagination?.totalPages ?? 0
      return currentPage < totalPages ? currentPage + 1 : undefined
    },
  })
}

export function useEnvironmentOptions(displayName: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...environmentQueryKeys.lists(), 'options', displayName],
    queryFn: ({ pageParam }) => dashboardEnvironmentClient.ListEnvironments({
      displayName: displayName.trim() || undefined,
      pageNumber: pageParam,
      resultsPerPage: 20,
    }),
    initialPageParam: 1,
    enabled,
    getNextPageParam: (lastPage) => {
      const currentPage = lastPage.pagination?.currentPage ?? 0
      const totalPages = lastPage.pagination?.totalPages ?? 0
      return currentPage < totalPages ? currentPage + 1 : undefined
    },
  })
}

export function useEnvironmentCapabilities(enabled: boolean) {
  return useQuery({
    queryKey: environmentQueryKeys.capabilities,
    queryFn: () => dashboardEnvironmentClient.GetEnvironmentCapabilities({}),
    enabled,
  })
}

function useInvalidateEnvironmentQueries() {
  const queryClient = useQueryClient()
  return () => {
    queryClient.invalidateQueries({ queryKey: environmentQueryKeys.lists() })
    queryClient.invalidateQueries({ queryKey: ['license'] })
  }
}

export function useCreateEnvironment() {
  const invalidate = useInvalidateEnvironmentQueries()
  return useMutation({
    mutationKey: ['app-deploy', 'create-environment'],
    mutationFn: async (input: CreateEnvironmentRequest) => {
      const response = await dashboardEnvironmentClient.CreateEnvironment(input)
      if (!response.environment)
        throw new Error('CreateEnvironment returned no environment')
      return response.environment
    },
    onSuccess: invalidate,
  })
}

export function useUpdateEnvironment() {
  const invalidate = useInvalidateEnvironmentQueries()
  return useMutation({
    mutationKey: ['app-deploy', 'update-environment'],
    mutationFn: async (input: UpdateEnvironmentRequest) => {
      const response = await dashboardEnvironmentClient.UpdateEnvironment(input)
      if (!response.environment)
        throw new Error('UpdateEnvironment returned no environment')
      return response.environment
    },
    onSuccess: invalidate,
  })
}

export function useDeleteEnvironment() {
  const invalidate = useInvalidateEnvironmentQueries()
  return useMutation({
    mutationKey: ['app-deploy', 'delete-environment'],
    mutationFn: (environmentId: string) => dashboardEnvironmentClient.DeleteEnvironment({ environmentId }),
    onSuccess: invalidate,
  })
}

// A deployed app's own queries are the detail page's, and its share moves the
// environment's pool, so both lists have to come back.
function useInvalidateDeployedApps() {
  const queryClient = useQueryClient()
  return (environmentId: string) => {
    queryClient.invalidateQueries({ queryKey: [...ENVIRONMENT_QUERY_KEY, 'deployed-apps'] })
    queryClient.invalidateQueries({ queryKey: environmentQueryKeys.detail(environmentId) })
  }
}

export function useUndeployEnvironmentApp() {
  const invalidate = useInvalidateDeployedApps()
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['app-deploy', 'undeploy-environment-app'],
    mutationFn: (input: UndeployEnvironmentAppRequest) => dashboardEnvironmentClient.UndeployEnvironmentApp(input),
    onSuccess: (_response, input) => {
      invalidate(input.environmentId ?? '')
      queryClient.invalidateQueries({ queryKey: [...ENVIRONMENT_QUERY_KEY, 'deployment-operations'] })
      queryClient.invalidateQueries({ queryKey: [...ENVIRONMENT_QUERY_KEY, 'activity'] })
    },
  })
}

export function useUpdateEnvironmentDeployedAppResources() {
  const invalidate = useInvalidateDeployedApps()
  return useMutation({
    mutationKey: ['app-deploy', 'update-environment-deployed-app-resources'],
    mutationFn: (input: UpdateEnvironmentDeployedAppResourcesRequest) =>
      dashboardEnvironmentClient.UpdateEnvironmentDeployedAppResources(input),
    onSuccess: (_response, input) => invalidate(input.environmentId ?? ''),
  })
}

export function environmentModeFilter(mode: string): EnvironmentMode | undefined {
  if (mode === 'ENVIRONMENT_MODE_SHARED' || mode === 'ENVIRONMENT_MODE_ISOLATED')
    return mode
  return undefined
}

export function environmentStatusFilter(status: string | undefined): VisibleEnvironmentStatus | undefined {
  switch (status) {
    case 'ENVIRONMENT_STATUS_UNSPECIFIED':
    case 'ENVIRONMENT_STATUS_PENDING':
    case 'ENVIRONMENT_STATUS_READY':
    case 'ENVIRONMENT_STATUS_FAILED':
      return status
    default:
      return undefined
  }
}

// Mirrors appRunnerCPUAllocationQuery on the server, which is what produces the
// licensed total these segments have to add up to. It turns on status alone --
// a failed or deleting environment has no pool to hold -- and deliberately not
// on backend: an external environment's pool is counted too.
export function countsTowardCpuQuota(environment: Environment): boolean {
  return environment.status !== 'ENVIRONMENT_STATUS_FAILED'
    && environment.status !== 'ENVIRONMENT_STATUS_DELETING'
}

// Isolated environments hand each app its own runner out of the pool; a shared
// one has a single runner and nothing to divide. Mirrors
// EnvironmentDividesCPUPool on the server.
export function dividesCpuPool(environment: Environment): boolean {
  return environment.mode === 'ENVIRONMENT_MODE_ISOLATED'
}

// Only a failed environment carries a status message worth surfacing: every
// other status writes a progress note ('environment deleting') that tells an
// operator nothing the badge has not already said.
export function environmentFailure(environment: Environment): string | undefined {
  if (environment.status !== 'ENVIRONMENT_STATUS_FAILED')
    return undefined
  return environment.lastError?.message || environment.statusMessage || undefined
}
