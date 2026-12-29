import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { scimClient } from '.'
import type { ScimSettings } from '../server/api/enterprise'

export function useGetSCIM({ enabled = true }) {
  return useQuery({
    queryKey: ['getScim'],
    queryFn: () => scimClient.GetBearerToken({}),
    enabled,
  })
}

export function useCreateSCIM() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['createScim'],
    mutationFn: () => scimClient.CreateBearerToken({}),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['getScim'],
      })
    },
  })
}

export function useGetSCIMSettings() {
  return useQuery({
    queryKey: ['getScimSettings'],
    queryFn: () => scimClient.GetSettings({}),
  })
}

export function useUpdateSCIMSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateScimSettings'],
    mutationFn: (params: ScimSettings) => scimClient.UpdateSettings(params),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['getScimSettings'] })
      queryClient.invalidateQueries({ queryKey: ['loginTypes'] })
    },
  })
}
