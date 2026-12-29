import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { installedPluginClient, pluginManagerCredentialClient, pluginManagerCredentialPolicyClient, pluginManagerCredentialTenantJoinClient } from '.'
import type { CheckCredentialPolicyRequest, ListInstalledToolsRequest, OperateCredentialTenantJoinsRequest, UpdateCredentialPolicyRequest, UpdateCredentialRequest } from '../server/api/plugin_manager'
import type { CreateCredentialRequest, ListCredentialsRequest, ListInstalledModelsRequest, ListInstalledPluginItem, ListWorkSpacesReq } from '../server/api/plugin_manager'
import { request } from './base'
import { nextPageNumber } from './pagination'

export function useCredentialTools(params: ListCredentialsRequest) {
  return useQuery({
    queryKey: ['credential-tools', { ...params }],
    queryFn: () => pluginManagerCredentialClient.ListCredentials(params),
    initialData: {
      items: [],
      pagination: {
        currentPage: 0,
        totalPages: 0,
        totalCount: 0,
        perPage: 10,
      },
    },
  })
}

export function useCreateCredential() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['create-credential'],
    mutationFn: (data: CreateCredentialRequest) => pluginManagerCredentialClient.CreateCredential(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['credential-tools'] })
      queryClient.invalidateQueries({ queryKey: ['credential-models'] })
    },
  })
}

export function useUpdateCredential() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-credential'],
    mutationFn: (data: UpdateCredentialRequest) => pluginManagerCredentialClient.UpdateCredential(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['credential-tools'] })
      queryClient.invalidateQueries({ queryKey: ['credential-models'] })
    },
  })
}

export function useGetCredential(id: string | undefined) {
  return useQuery({
    queryKey: ['get-credential'],
    queryFn: () => pluginManagerCredentialClient.GetCredential({ id }),
    enabled: !!id,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useCheckCredentialBeforeDelete(credentialId: string | null | undefined, enabled: boolean) {
  return useQuery({
    queryKey: ['check-credential-before-delete', credentialId],
    queryFn: () => {
      if (!credentialId) return
      return pluginManagerCredentialClient.DeleteCredentialWithUsageCheck({ id: credentialId })
    },
    enabled: enabled && !!credentialId,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useDeleteCredential() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['delete-credential'],
    mutationFn: (credentialId: string) => pluginManagerCredentialClient.DeleteCredential({ id: credentialId }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['credential-tools'] })
      queryClient.invalidateQueries({ queryKey: ['credential-models'] })
    },
  })
}

export function useGetCredentialPolicyAffectScope() {
  return useMutation({
    mutationKey: ['credential-policy-used-by'],
    mutationFn: (params: CheckCredentialPolicyRequest) => {
      return pluginManagerCredentialPolicyClient.CheckCredentialPolicy(params)
    },
    gcTime: 0,
  })
}

export function useDownloadCredentialPolicyAffectScope() {
  return useMutation({
    mutationKey: ['credential-policy-download'],
    mutationFn: (data: Omit<CheckCredentialPolicyRequest, 'type'> & { type: 'CREDENTIAL_TYPE_MODEL' | 'CREDENTIAL_TYPE_PLUGIN' }) => {
      return request({
        path: '/v1/plugin-manager/credential-policy/download-check',
        method: 'POST',
        body: JSON.stringify(data),
      }, {
        service: 'credential-policy',
        method: 'POST',
      }, { forceDownload: true })
    },
  })
}

export function useGetCredentialPolicy(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: ['credential-policy'],
    queryFn: () => pluginManagerCredentialPolicyClient.GetCredentialPolicy({}),
    gcTime: 0,
    staleTime: 0,
  })
}

export function useUpdateCredentialPolicySetting() {
  return useMutation({
    mutationKey: ['update-credential-policy-setting'],
    mutationFn: (data: UpdateCredentialPolicyRequest) => pluginManagerCredentialPolicyClient.UpdateCredentialPolicy(data),
  })
}

export function useGetPluginIcon(icon: ListInstalledPluginItem['icon']) {
  return useQuery({
    queryKey: ['get-tool-icon', icon],
    queryFn: async () => {
      try {
        const ret = await installedPluginClient.GetInstalledPluginIcon({ icon }) as unknown as Response
        return ret.blob()
      }
      catch (error) { console.error(error) }
    },
    staleTime: Infinity,
  })
}

export function useGetToolInfo(pluginId: string | null) {
  return useQuery({
    queryKey: ['get-tool-info', pluginId],
    queryFn: () => {
      if (!pluginId)
        return null
      return installedPluginClient.GetInstalledTool({ pluginId })
    },
    initialData: null,
    enabled: !!pluginId,
  })
}

export function useGetInstalledToolList(params: Pick<ListInstalledToolsRequest, 'keyword' | 'resultsPerPage'>) {
  return useInfiniteQuery({
    queryKey: ['credential-installed-tool-list', params],
    queryFn: ({ pageParam }) => installedPluginClient.ListInstalledTools({
      ...params,
      pageNumber: pageParam,
    }),
    initialPageParam: 1,
    getNextPageParam: nextPageNumber,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetInstalledModelList(params: Pick<ListInstalledModelsRequest, 'keyword' | 'resultsPerPage'>) {
  return useInfiniteQuery({
    queryKey: ['credential-installed-model-list', params],
    queryFn: ({ pageParam }) => installedPluginClient.ListInstalledModels({
      ...params,
      pageNumber: pageParam,
    }),
    initialPageParam: 1,
    getNextPageParam: nextPageNumber,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetCredentialWorkspaceList(params: Pick<ListWorkSpacesReq, 'name' | 'resultsPerPage' | 'status'>, enabled: boolean, reverse: boolean = true) {
  return useInfiniteQuery({
    queryKey: ['credential-workspace-list', params],
    queryFn: ({ pageParam }) => {
      const searchParams = {
        workspaceId: undefined,
        reverse,
        pageNumber: pageParam,
        ...params,
      }
      return pluginManagerCredentialTenantJoinClient.GetWorkspaceList(searchParams)
    },
    initialPageParam: 1,
    getNextPageParam: nextPageNumber,
    enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetListCredentialTenantJoins(credentialId: string | null | undefined, enabled: boolean) {
  return useQuery({
    queryKey: ['credential-tenant-joins', credentialId],
    queryFn: () => {
      if (!credentialId)
        return null
      return pluginManagerCredentialTenantJoinClient.ListCredentialTenantJoins({ credentialId })
    },
    enabled: enabled && !!credentialId,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useCheckCredentialBeforeDistribute() {
  return useMutation({
    mutationKey: ['check-credential-before-distribute'],
    mutationFn: (joinIds: string[]) => {
      return pluginManagerCredentialTenantJoinClient.DeleteCredentialTenantJoinsWithUsageCheck({ ids: joinIds })
    },
  })
}

export function useOperateCredentialTenantJoins() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['operate-create-credential-tenant-join'],
    mutationFn: (data: OperateCredentialTenantJoinsRequest) => pluginManagerCredentialTenantJoinClient.OperateCredentialTenantJoins(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['credential-tools'] })
      queryClient.invalidateQueries({ queryKey: ['credential-models'] })
      queryClient.invalidateQueries({ queryKey: ['credential-tenant-joins'] })
    },
  })
}

export function useCredentialModels(params: ListCredentialsRequest) {
  return useQuery({
    queryKey: ['credential-models', { ...params }],
    queryFn: () => pluginManagerCredentialClient.ListCredentials(params),
    initialData: {
      items: [],
      pagination: {
        currentPage: 0,
        totalPages: 0,
        totalCount: 0,
        perPage: 10,
      },
    },
  })
}

export function useGetModelInfo(pluginId: string | null) {
  return useQuery({
    queryKey: ['get-tool-info', pluginId],
    queryFn: () => {
      if (!pluginId)
        return null
      return installedPluginClient.GetInstalledModel({ pluginId })
    },
    enabled: !!pluginId,
  })
}
