import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { CreateSecretKeyReq, DeleteSecretKeyReq, ListSecretKeysReq } from '../server/api/enterprise'
import { adminSecretKeyClient } from '.'

export function useAdminApis(params: ListSecretKeysReq) {
  return useQuery({
    queryKey: ['adminApis', params],
    queryFn: () => {
      const data = { ...params }
      if (data.status === 'all')
        delete data.status
      return adminSecretKeyClient.ListSecretKeys(params)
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

export const useAddAdminApi = () => {
  const client = useQueryClient()
  return useMutation({
    mutationKey: ['addAdminApi'],
    mutationFn: (params: CreateSecretKeyReq) => adminSecretKeyClient.CreateSecretKey(params),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['adminApis'] })
    },
  })
}

export const useDeleteAdminApi = () => {
  const client = useQueryClient()
  return useMutation({
    mutationKey: ['deleteAdminApi'],
    mutationFn: (params: DeleteSecretKeyReq) => adminSecretKeyClient.DeleteSecretKey(params),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['adminApis'] })
    },
  })
}
