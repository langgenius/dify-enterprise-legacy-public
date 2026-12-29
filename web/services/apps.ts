import { keepPreviousData, useQuery } from '@tanstack/react-query'
import type { AppDeploymentStatus, ListAppsRequest } from '@/server/api/appdeploy/v1'
import { dashboardAppClient } from '.'

export type {
  AppDeploymentStatus,
  AppType,
  DashboardApp,
  DashboardAppAccess,
  DashboardAppDeployment,
  DashboardAppEnvironment,
  DashboardAppEnvironmentActivity,
  DashboardAppSortBy,
  DashboardAppSortOrder,
  DashboardAppStatusFilter,
  DashboardAppTriggerChannel,
} from '@/server/api/appdeploy/v1'

const transitionalStatuses: AppDeploymentStatus[] = [
  'APP_DEPLOYMENT_STATUS_DEPLOYING',
  'APP_DEPLOYMENT_STATUS_UNDEPLOYING',
]

function inTransition(status: AppDeploymentStatus | undefined) {
  return status !== undefined && transitionalStatuses.includes(status)
}

// VALIDATOR is the request validator refusing an app id that is not a uuid.
const goneReasons = ['APPDEPLOY_APP_NOT_FOUND', 'APPDEPLOY_INVALID_APP_ID', 'VALIDATOR']

export function isAppGone(error: unknown) {
  const reason = (error as { reason?: string } | null)?.reason
  return reason !== undefined && goneReasons.includes(reason)
}

export function useApps(input: ListAppsRequest) {
  return useQuery({
    queryKey: ['app-deploy', 'apps', 'list', input] as const,
    queryFn: async () => {
      const response = await dashboardAppClient.ListApps(input)
      return {
        ...response,
        data: response.data?.map(app => app.invocations
          ? {
            ...app,
            invocations: {
              total: Number(app.invocations.total ?? 0),
              environments: app.invocations.environments?.map(environment => ({
                ...environment,
                count: Number(environment.count ?? 0),
              })),
            },
          }
          : app),
      }
    },
    placeholderData: keepPreviousData,
    refetchInterval(query) {
      const apps = query.state.data?.data ?? []
      return apps.some(app => app.environments?.some(environment => inTransition(environment.status)))
        ? 3000
        : undefined
    },
  })
}

export function useApp(appId: string, enabled = true) {
  return useQuery({
    queryKey: ['app-deploy', 'apps', 'detail', appId] as const,
    queryFn: () => dashboardAppClient.GetApp({ appId }),
    enabled,
    retry: (failureCount, error) => !isAppGone(error) && failureCount < 3,
    refetchInterval(query) {
      return query.state.data?.deployments?.some(deployment => inTransition(deployment.status))
        ? 3000
        : undefined
    },
  })
}

export function useAppActivity(appId: string, enabled: boolean) {
  return useQuery({
    queryKey: ['app-deploy', 'apps', 'activity', appId] as const,
    queryFn: () => dashboardAppClient.GetAppActivity({ appId }),
    enabled,
    refetchInterval: 60_000,
  })
}
