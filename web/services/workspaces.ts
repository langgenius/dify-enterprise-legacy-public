import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { enterpriseWorkspaceClient } from '.'
import { membersQueryKey } from './members'
import type { ClearDefaultWorkspaceReq, CreateWorkspaceReq, DeleteWorkspaceReq, GetWorkspacePermissionReply, GetWorkspacePermissionReq, JoinWorkspaceReq, ListWorkSpacesReq, SetDefaultWorkspaceReq, TransferWorkspaceOwnershipReq, UpdateWorkspacePermissionReq, UpdateWorkspaceReq } from '@/server/api/enterprise'

export function useWorkspaces(params: ListWorkSpacesReq) {
  return useQuery({
    queryKey: ['workspaces', { ...params }],
    queryFn: () => {
      const data = { ...params }
      if (data.status === 'all')
        delete data.status
      return enterpriseWorkspaceClient.ListWorkSpaces(data)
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

export function useWorkspaceOptions(name: string) {
  return useInfiniteQuery({
    queryKey: ['workspaces', 'options', name],
    queryFn: ({ pageParam }) => enterpriseWorkspaceClient.ListWorkSpaces({
      name: name.trim() || undefined,
      status: undefined,
      workspaceId: undefined,
      pageNumber: pageParam,
      resultsPerPage: 20,
      reverse: true,
    }),
    initialPageParam: 1,
    getNextPageParam: (lastPage) => {
      const currentPage = lastPage.pagination?.currentPage ?? 0
      const totalPages = lastPage.pagination?.totalPages ?? 0
      return currentPage < totalPages ? currentPage + 1 : undefined
    },
  })
}

export function useCreateWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['create-workspace'],
    mutationFn: (params: CreateWorkspaceReq) =>
      enterpriseWorkspaceClient.CreateWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useUpdateWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-workspace'],
    mutationFn: (params: UpdateWorkspaceReq) =>
      enterpriseWorkspaceClient.UpdateWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useDeleteWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['delete-workspace'],
    mutationFn: (params: DeleteWorkspaceReq) => enterpriseWorkspaceClient.DeleteWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useJoinWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['join-workspace'],
    mutationFn: (params: JoinWorkspaceReq) =>
      enterpriseWorkspaceClient.JoinWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useTransferOwner() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['transfer-owner'],
    mutationFn: (params: TransferWorkspaceOwnershipReq) =>
      enterpriseWorkspaceClient.TransferWorkspaceOwnership(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useGetWorkspacePermission(params: GetWorkspacePermissionReq, enabled: boolean) {
  return useQuery({
    queryKey: ['get-workspace-permission', { ...params }],
    queryFn: () => enterpriseWorkspaceClient.GetWorkspacePermission(params),
    enabled,
    staleTime: 5 * 60 * 1000,
  })
}

export function useUpdateWorkspacePermission() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-workspace-permission'],
    mutationFn: (params: UpdateWorkspacePermissionReq) => enterpriseWorkspaceClient.UpdateWorkspacePermission(params),
    onSuccess(data, variables) {
      if (!data || !data.permission) return
      queryClient.setQueryData(['get-workspace-permission', { id: variables.id }],
        (old: GetWorkspacePermissionReply | undefined) => {
          if (!old) return undefined
          return {
            ...old,
            permission: {
              ...data.permission,
            },
          }
        },
      )
    },
  })
}

export function useGetDefaultWorkspace() {
  return useQuery({
    queryKey: ['default-workspace'],
    queryFn: () => enterpriseWorkspaceClient.GetDefaultWorkspace({}),
    retry: false,
    initialData: {
      workspace: undefined,
      workspaceId: undefined,
    },
  })
}

export function useSetDefaultWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['set-default-workspace'],
    mutationFn: (params: SetDefaultWorkspaceReq) =>
      enterpriseWorkspaceClient.SetDefaultWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['default-workspace'] })
    },
  })
}
export function useUnsetDefaultWorkspace() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['unset-default-workspace'],
    mutationFn: (params: ClearDefaultWorkspaceReq) =>
      enterpriseWorkspaceClient.ClearDefaultWorkspace(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['default-workspace'] })
    },
  })
}
