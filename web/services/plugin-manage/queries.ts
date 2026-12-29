import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { featuresClient, pluginInstallTaskClient, pluginInstanceClient, pluginManagerClient, pluginManagerMetricsClient } from '..'
import type { ListPluginIdsRequest, ListUsedWorkflowsRequest, PluginTypeSimpleRequest, QueryTimeseriesMetricsRequest } from '../../server/api/plugin_manager'
import { TaskStatus } from '@/types/common'
import { pluginManageQueryKeys } from './query-keys'

export function useListInstalledPlugins(params: ListPluginIdsRequest) {
  return useQuery({
    queryKey: pluginManageQueryKeys.listInstalledPlugins.list(params),
    queryFn: () => {
      const queryParams = { ...params }
      if (params.category === 'all')
        delete queryParams.category

      return pluginManagerClient.ListPluginIds(queryParams)
    },
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    },
  })
}

export function useListPluginInstallTasks(params: {
  resultsPerPage?: number,
  enabled?: boolean
}) {
  return useInfiniteQuery({
    queryKey: pluginManageQueryKeys.listPluginInstallTasks.list(params),
    queryFn: async ({ pageParam }) => {
      return pluginInstallTaskClient.ListPluginInstallTasks({
        pageNumber: pageParam,
        resultsPerPage: params.resultsPerPage || 10,
      })
    },
    initialPageParam: 1,
    getNextPageParam: (lastPage) => {
      const currentPage = lastPage.pagination?.currentPage
      const totalPages = lastPage.pagination?.totalPages
      if (!currentPage || !totalPages)
        return undefined
      return currentPage < totalPages ? currentPage + 1 : undefined
    },
    gcTime: 0,
    staleTime: 0,
    enabled: Boolean(params.enabled),
  })
}

export function useGetPluginInstallTaskLogs({ taskId, enabled }: {
  taskId?: string,
  enabled?: boolean
}) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginInstallTaskLogs(taskId),
    queryFn: async () => {
      return pluginInstallTaskClient.GetPluginInstallTaskLogs({
        id: taskId,
      })
    },
    enabled: Boolean(enabled && taskId),
  })
}

export function useListPluginInstallTasksCounts() {
  return useQuery({
    queryKey: pluginManageQueryKeys.listPluginInstallTasksCounts(),
    queryFn: async () => {
      try {
        const ret = await pluginInstallTaskClient.ListPluginInstallTasks({
          pageNumber: 1,
          resultsPerPage: 100,
        })
        if (!ret.data) {
          return {
            failedCount: 0,
            installingCount: 0,
          }
        }
        const failedCount = ret.data.filter(item => item.status === TaskStatus.failed).length
        const installingCount = ret.data.filter(item => item.status === TaskStatus.running).length
        return {
          failedCount,
          installingCount,
        }
      }
      catch (error) {
        console.error(error)
        return {
          failedCount: 0,
          installingCount: 0,
        }
      }
    },
    refetchInterval(query) {
      if (!query.state.data)
        return false
      if (query.state.data.installingCount > 0)
        return 5000
      return false
    },
    initialData: {
      failedCount: 0,
      installingCount: 0,
    },
  })
}

export function useGetPluginInstalledWorkspaces(pluginId: string, enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginInstalledWorkspaces(pluginId),
    queryFn: async () => {
      return pluginManagerClient.ListInstalledWorkspaces({
        pluginUniqueIdentifier: pluginId,
      })
    },
    enabled: !!pluginId && enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetWorkspaceInstalledPluginVersions(pluginId: PluginTypeSimpleRequest['pluginId'], enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getWorkspaceInstalledPluginVersions(pluginId),
    queryFn: async () => {
      return pluginManagerClient.GetPluginId({
        pluginId,
      })
    },
    enabled: !!pluginId && enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetWorkspaceUsedPluginVersions(pluginId: PluginTypeSimpleRequest['pluginId'], enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getWorkspaceUsedPluginVersions(pluginId),
    queryFn: async () => {
      return pluginManagerClient.ListInstalledWorkspacesByPluginId({
        pluginId,
      })
    },
    enabled: !!pluginId && enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetPluginInstalledWorkspacesAndWorkflows(pluginId: string, enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginInstalledWorkspacesAndWorkflows(pluginId),
    queryFn: async () => {
      return pluginManagerClient.ListInstalledWorkspacesAndWorkflows({
        pluginUniqueIdentifier: pluginId,
      })
    },
    enabled: !!pluginId && enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useListPluginInstances(pluginUniqueIdentifier: string, enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.listPluginInstances.item(pluginUniqueIdentifier),
    queryFn: async () => {
      return pluginInstanceClient.ListPluginInstances({
        pluginUniqueIdentifier,
      })
    },
    enabled: Boolean(pluginUniqueIdentifier && enabled),
    refetchOnMount: true,
  })
}

export function useListPluginInstancePods(pluginInstanceId: string) {
  return useQuery({
    queryKey: pluginManageQueryKeys.listPluginInstancePods.item(pluginInstanceId),
    queryFn: async () => {
      return pluginInstanceClient.ListPluginInstancePods({
        id: pluginInstanceId,
      })
    },
    refetchInterval: 30 * 1000,
  })
}

export function useListGlobalEnv() {
  return useQuery({
    queryKey: pluginManageQueryKeys.listGlobalEnv(),
    queryFn: async () => {
      return pluginInstanceClient.ListGlobalEnv({})
    },
  })
}

export function useGetPluginInstanceConfig(pluginInstanceId: string) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId),
    queryFn: async () => {
      return pluginInstanceClient.GetPluginInstanceConfig({ id: pluginInstanceId })
    },
  })
}

export function useGetPluginResourceRequests() {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginResourceRequest(),
    queryFn: async () => {
      return pluginInstanceClient.GetPluginInstanceRequests({})
    },
  })
}

export function useGetPluginInstanceStatistics(params: QueryTimeseriesMetricsRequest) {
  return useQuery({
    queryKey: pluginManageQueryKeys.getPluginInstanceStatistics(params),
    queryFn: async () => {
      return pluginManagerMetricsClient.QueryTimeseriesMetrics({
        ...params,
      })
    },
  })
}

export function useListFeatures() {
  return useQuery({
    queryKey: pluginManageQueryKeys.listFeatures(),
    queryFn: async () => {
      return featuresClient.ListFeatures({})
    },
  })
}

export function useListUsedWorkflows(params: ListUsedWorkflowsRequest, enabled = true) {
  return useQuery({
    queryKey: pluginManageQueryKeys.listUsedWorkflows(params),
    queryFn: async () => {
      return pluginManagerClient.ListUsedWorkflows(params)
    },
    enabled: Boolean(params.pluginUniqueIdentifier && params.tenantId && enabled),
    gcTime: 0,
    staleTime: 0,
  })
}
