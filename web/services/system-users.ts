import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { enterpriseUserClient } from '.'
import type { CreateUserReq, DeleteUserReq, ListUsersReq, ResetUserPasswordReq, UpdateUserReq } from '../server/api/enterprise'

export function useSystemUsers(params: ListUsersReq) {
  return useQuery({
    queryKey: ['systemUsers', { ...params }],
    queryFn: () => {
      const data = { ...params }
      if (data.status === 'all')
        delete data.status
      return enterpriseUserClient.ListUsers(data)
    },
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        perPage: 0,
        currentPage: 0,
      },
    },
  })
}

export function useCreateSystemUser() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['createSystemUser'],
    mutationFn: (params: CreateUserReq) => {
      return enterpriseUserClient.CreateUser(params)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['systemUsers'] })
    },
  })
}

export function useUpdateSystemUser() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateSystemUser'],
    mutationFn: (params: UpdateUserReq) => {
      return enterpriseUserClient.UpdateUser(params)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['systemUsers'] })
    },
  })
}

export function useResetUserPassword() {
  return useMutation({
    mutationKey: ['resetUserPassword'],
    mutationFn: (params: ResetUserPasswordReq) => {
      return enterpriseUserClient.ResetUserPassword(params)
    },
  })
}

export function useDeleteSystemUser() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['deleteSystemUser'],
    mutationFn: (params: DeleteUserReq) => {
      return enterpriseUserClient.DeleteUser(params)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['systemUsers'] })
    },
  })
}
