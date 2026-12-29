import { webAppAuthClient } from '.'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { CreateNewGroupsReq, DeleteGroupsReq, UpdateGroupsReq } from '../server/api/enterprise'

export function useGetRootGroups() {
  return useQuery({
    queryKey: ['root_groups'],
    queryFn: () => {
      return webAppAuthClient.GetRootGroups({})
    },
  })
}

export function useCreateNewGroups() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['createNewGroups'],
    mutationFn: (params: CreateNewGroupsReq) => {
      return webAppAuthClient.CreateNewGroups(params)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['root_groups'] })
    },
  })
}

export function useUpdateGroups() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateGroups'],
    mutationFn: (params: UpdateGroupsReq) => {
      return webAppAuthClient.UpdateGroups(params)
    },
    onSuccess: () => {
      return queryClient.invalidateQueries({ queryKey: ['root_groups'] })
    },
  })
}

export function useDeleteGroups() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['deleteGroups'],
    mutationFn: (params: DeleteGroupsReq) => {
      return webAppAuthClient.DeleteGroups(params)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['root_groups'] })
    },
  })
}
