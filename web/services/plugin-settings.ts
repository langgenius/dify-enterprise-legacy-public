import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { pluginClient } from './index'
import type { UpdatePluginInstallationSettingsRequest } from '../server/api/enterprise'

export function useGetPluginSettings() {
  return useQuery({
    queryKey: ['plugin-settings'],
    queryFn: () => pluginClient.GetPluginInstallationSettings({}),
  })
}

export function useUpdatePluginSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-plugin-settings'],
    mutationFn: (data: UpdatePluginInstallationSettingsRequest) => pluginClient.UpdatePluginInstallationSettings(data),
    onSuccess: () => {
      return queryClient.invalidateQueries({
        queryKey: ['plugin-settings'],
      })
    },
  })
}
