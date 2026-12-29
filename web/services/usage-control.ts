import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type {
  AppStatus,
  ListAppsInGroupReply,
  ListAppsInGroupReq,
  ListResourceGroupsReply,
  ListResourceGroupsReq,
  ResourceGroup,
  ResourceGroupSettings,
} from '@/types/usage-control'
import type {
  AppStatus as BackendAppStatus,
  LimitAction,
  LimitStatus,
} from '@/server/api/enterprise'
import { resourceGroupClient } from './index'

function mapLimitStatus(status: LimitStatus | undefined): ResourceGroup['rpmStatus'] {
  switch (status) {
    case 'LIMIT_STATUS_NA':
    case 'LIMIT_STATUS_UNSPECIFIED':
      return null
    case 'LIMIT_STATUS_NORMAL':
      return 'normal'
    case 'LIMIT_STATUS_THROTTLED':
      return 'throttled'
    default:
      return null
  }
}

function mapLimitAction(action: LimitAction | undefined): 'block' | 'track' | 'none' {
  switch (action) {
    case 'LIMIT_ACTION_BLOCK':
      return 'block'
    case 'LIMIT_ACTION_TRACK':
      return 'track'
    default:
      return 'none'
  }
}

function mapToLimitAction(action?: 'block' | 'track' | 'none'): LimitAction | undefined {
  if (action === 'block') return 'LIMIT_ACTION_BLOCK'
  if (action === 'track') return 'LIMIT_ACTION_TRACK'
  return undefined
}

function mapAppStatus(status: BackendAppStatus | undefined): AppStatus {
  switch (status) {
    case 'APP_STATUS_PUBLISHED':
      return 'published'
    case 'APP_STATUS_UNPUBLISHED':
      return 'unpublished'
    case 'APP_STATUS_DELETED':
      return 'deleted'
    default:
      return 'deleted'
  }
}

export function useResourceGroups(params: ListResourceGroupsReq) {
  return useQuery({
    queryKey: ['resource-groups', { ...params }],
    queryFn: async () => {
      const response = await resourceGroupClient.ListResourceGroups({
        search: params.search,
        sort_by: undefined,
        sort_order: undefined,
      })
      const allData = response.items ?? []
      const pageNumber = params.pageNumber ?? 1
      const perPage = params.resultsPerPage ?? 10
      const start = (pageNumber - 1) * perPage
      const end = start + perPage
      const paginatedData = allData.slice(start, end)
      return {
        data: paginatedData.map(item => ({
          id: item.id ?? '',
          name: item.name ?? '',
          description: item.description ?? '',
          appCount: item.app_count ?? 0,
          tokenUsageUsed: item.token_usage ?? 0,
          tokenUsageLimit: item.token_quota ?? 0,
          rpmStatus: mapLimitStatus(item.rpm_status),
          concurrencyStatus: mapLimitStatus(item.conc_status),
          policyEnabled: item.enabled ?? false,
          createdAt: item.created_at,
          updatedAt: item.updated_at,
        })),
        pagination: {
          totalCount: response.total ?? 0,
          totalPages: Math.ceil((response.total ?? 0) / perPage),
          currentPage: pageNumber,
          perPage,
        },
      } as ListResourceGroupsReply
    },
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    } as ListResourceGroupsReply,
  })
}

export const useResourceGroupById = (id: string) => {
  return useQuery({
    queryKey: ['resourceGroup', id],
    queryFn: async () => {
      const response = await resourceGroupClient.GetResourceGroup({ id })
      if (!response.id)
        return null
      return {
        id: response.id ?? '',
        name: response.name ?? '',
        description: response.description ?? '',
        appCount: 0,
        tokenUsageUsed: 0,
        tokenUsageLimit: response.token_quota ?? 0,
        rpmStatus: null,
        concurrencyStatus: null,
        createdAt: response.created_at,
        updatedAt: response.updated_at,
      } as ResourceGroup
    },
  })
}

export function useCreateResourceGroup() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (params: {
      name: string;
      description: string
    }) => {
      return await resourceGroupClient.CreateResourceGroup({
        name: params.name,
        description: params.description,
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['resource-groups'] })
    },
  })
}

export function useResourceGroupSettings(id: string) {
  return useQuery({
    queryKey: ['resourceGroupSettings', id],
    queryFn: async () => {
      const response = await resourceGroupClient.GetResourceGroup({ id })
      return {
        name: response.name ?? '',
        description: response.description ?? '',
        policyEnabled: response.enabled ?? false,
        tokenQuota: response.token_quota ?? 0,
        rpmLimit: response.rpm_limit ?? 0,
        concurrencyLimit: response.concurrency_limit ?? 0,
        rpmAction: mapLimitAction(response.rpm_action),
        concurrencyAction: mapLimitAction(response.concurrency_action),
        tokenAction: mapLimitAction(response.token_action),
      } as ResourceGroupSettings
    },
  })
}

export function useUpdateResourceGroup() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (params: {
      id: string
      name: string
      description: string
      policyEnabled: boolean
      tokenQuota: number
      rpmLimit: number
      concurrencyLimit: number
      rpmAction?: 'block' | 'track' | 'none'
      concurrencyAction?: 'block' | 'track' | 'none'
      tokenAction?: 'block' | 'track' | 'none'
    }) => {
      return await resourceGroupClient.UpdateResourceGroup({
        id: params.id,
        name: params.name,
        description: params.description,
        enabled: params.policyEnabled,
        token_quota: params.tokenQuota,
        rpm_limit: params.rpmLimit,
        concurrency_limit: params.concurrencyLimit,
        rpm_action: mapToLimitAction(params.rpmAction),
        concurrency_action: mapToLimitAction(params.concurrencyAction),
        token_action: mapToLimitAction(params.tokenAction),
      })
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ['resource-groups'] })
      queryClient.invalidateQueries({ queryKey: ['resourceGroup', variables.id] })
      queryClient.invalidateQueries({ queryKey: ['resourceGroupSettings', variables.id] })
    },
  })
}

export function useDeleteResourceGroup() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (id: string) => {
      return await resourceGroupClient.DeleteResourceGroup({ id })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['resource-groups'] })
    },
  })
}

export function useRemoveGroupApp() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (params: {
      resourceGroupId: string;
      appId: string
    }) => {
      return await resourceGroupClient.RemoveGroupApp({
        id: params.resourceGroupId,
        app_id: params.appId,
      })
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ['apps-in-group', { resourceGroupId: variables.resourceGroupId }] })
      queryClient.invalidateQueries({ queryKey: ['resource-groups'] })
    },
  })
}

export function useAddGroupApps() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (params: {
      resourceGroupId: string;
      appIds: string[]
    }) => {
      return await resourceGroupClient.AddGroupApps({
        id: params.resourceGroupId,
        app_ids: params.appIds,
      })
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ['apps-in-group', { resourceGroupId: variables.resourceGroupId }] })
      queryClient.invalidateQueries({ queryKey: ['resource-groups'] })
    },
  })
}

export function useSearchApps(resourceGroupId: string, search?: string, workspaceName?: string) {
  return useQuery({
    queryKey: ['search-apps', resourceGroupId, search, workspaceName],
    queryFn: async () => {
      const response = await resourceGroupClient.SearchApps({
        id: resourceGroupId,
        q: search,
        workspace_name: workspaceName,
        page: 1,
        limit: 100,
      })
      return (response.items ?? [])
        .filter(item => item.workspace_name)
        .map(item => ({
          id: item.app_id ?? '',
          name: item.app_name ?? '',
          workspace: item.workspace_name ?? '',
          status: mapAppStatus(item.app_status),
          createdBy: item.created_by_name ?? '',
        }))
    },
    enabled: !!resourceGroupId,
  })
}

export function useAppsInGroup(params: ListAppsInGroupReq) {
  return useQuery({
    queryKey: ['apps-in-group', { ...params }],
    queryFn: async () => {
      const page = params.pageNumber ?? 1
      const limit = params.resultsPerPage ?? 10
      const response = await resourceGroupClient.ListGroupApps({
        id: params.resourceGroupId,
        page,
        limit,
        search: params.search,
        workspace_name: params.workspaceName,
        sort_by: undefined,
        sort_order: undefined,
      })
      return {
        data: (response.items ?? []).map(item => ({
          id: item.app_id ?? '',
          name: item.app_name ?? '',
          workspace: item.workspace_name ?? '',
          status: mapAppStatus(item.app_status),
          tokenUsage: item.token_usage ?? 0,
          rpm: item.rpm ?? 0,
          concurrency: item.concurrency ?? 0,
        })),
        pagination: {
          totalCount: response.total ?? 0,
          totalPages: Math.ceil((response.total ?? 0) / limit),
          currentPage: page,
          perPage: limit,
        },
      } as ListAppsInGroupReply
    },
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    } as ListAppsInGroupReply,
  })
}
