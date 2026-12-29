import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { brandingClient } from '.'
import type { UpdateBrandingInfoReq } from '../server/api/enterprise'

export function useBrandingInfo() {
  return useQuery({
    queryKey: ['brandingInfo'],
    queryFn: () => brandingClient.GetBrandingInfo({}),
  })
}

export function useUpdateBrandingInfo() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateBrandingInfo'],
    mutationFn: (data: UpdateBrandingInfoReq) => brandingClient.UpdateBrandingInfo(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['brandingInfo'] })
    },
  })
}
