import { enterpriseMemberClient, webAppAuthClient } from '.'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { DeleteMemberReq, ListMemberOptionsReq, ListMembersReq, ResetMemberPasswordReq, UpdateJoinedGroupsReq, UpdateMemberReq } from '../server/api/enterprise'
import { nextPageNumber } from './pagination'

export const membersQueryKey = ['members'] as const
export const memberWorkspacesQueryKey = [...membersQueryKey, 'workspaces'] as const

export function useMembers(params: ListMembersReq) {
  return useQuery({
    queryKey: [...membersQueryKey, { ...params }],
    queryFn: () => {
      const data = { ...params }
      if (data.status === 'all')
        delete data.status
      return enterpriseMemberClient.ListMembers(data)
    },
    initialData: {
      data: [],
      imContactsByAccountId: {},
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    },
  })
}

export function useInfiniteMemberOptions(params: Omit<ListMemberOptionsReq, 'pageNumber'>, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...membersQueryKey, 'options', params],
    queryFn: ({ pageParam }) => enterpriseMemberClient.ListMemberOptions({
      ...params,
      pageNumber: pageParam,
    }),
    initialPageParam: 1,
    getNextPageParam: nextPageNumber,
    enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useMemberWorkspaces(accountId: string | undefined, language: string | undefined, enabled: boolean) {
  return useQuery({
    queryKey: [...memberWorkspacesQueryKey, accountId, language],
    queryFn: () => enterpriseMemberClient.ListMemberWorkspaces({
      id: accountId!,
      language,
    }),
    enabled: enabled && Boolean(accountId),
    staleTime: 30_000,
    retry: false,
  })
}

export function useCreateMember() {
  const queryCLient = useQueryClient()
  return useMutation({
    mutationKey: ['createMember'],
    mutationFn: (params: {
      name: string;
      email: string;
      status: string
    }) => {
      return enterpriseMemberClient.CreateMember(params)
    },
    onSuccess: () => {
      queryCLient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useUpdateMember() {
  const queryCLient = useQueryClient()
  return useMutation({
    mutationKey: ['updateMember'],
    mutationFn: (params: UpdateMemberReq) => {
      return enterpriseMemberClient.UpdateMember(params)
    },
    onSuccess: () => {
      queryCLient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useResetMemberPassword() {
  return useMutation({
    mutationKey: ['resetPassword'],
    mutationFn: (params: ResetMemberPasswordReq) => {
      return enterpriseMemberClient.ResetMemberPassword(params)
    },
  })
}

export function useDeleteMember() {
  const queryCLient = useQueryClient()
  return useMutation({
    mutationKey: ['deleteMember'],
    mutationFn: (params: DeleteMemberReq) => {
      return enterpriseMemberClient.DeleteMember(params)
    },
    onSuccess: () => {
      queryCLient.invalidateQueries({ queryKey: membersQueryKey })
    },
  })
}

export function useGetJoinedGroups(accountId?: string) {
  return useQuery({
    queryKey: ['GetJoinedGroups', accountId],
    queryFn: () => webAppAuthClient.GetJoinedGroups({ accountId }),
    enabled: !!accountId,
  })
}

export function useUpdateJoinedGroups() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['UpdateJoinedGroups'],
    mutationFn: (data: UpdateJoinedGroupsReq) => webAppAuthClient.UpdateJoinedGroups(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: membersQueryKey })
      queryClient.invalidateQueries({ queryKey: ['GetJoinedGroups'] })
    },
  })
}
