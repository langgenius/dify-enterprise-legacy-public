import { useMutation, useQueryClient } from '@tanstack/react-query'
import { pluginInstallTaskClient, pluginInstanceClient, pluginManagerClient } from '..'
import type { ApplyPluginRequest, EnvItem, InstallPluginRequest, PluginInstanceSimpleRequest, PluginRollbackRequest, PluginSimpleRequest, SetPluginAllWorkspacePolicyRequest } from '../../server/api/plugin_manager'
import type { PluginFromLocal } from '@/types/common'
import { ContentType, request } from '../base'
import { pluginManageMutationKeys, pluginManageQueryKeys } from './query-keys'

export function useCleanUpPluginInstallTasks() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.cleanUpPluginInstallTasks(),
    mutationFn: async () => {
      return pluginInstallTaskClient.CleanUpPluginInstallTask({})
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstallTasks.all() })
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstallTasksCounts() })
    },
  })
}

export function useInstallPlugin() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.installPluginFromMarketplace(),
    mutationFn: async (params: InstallPluginRequest) => {
      return pluginManagerClient.InstallPlugin(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listInstalledPlugins.all() })
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstallTasksCounts() })
    },
  })
}

export function useUninstallPlugin() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.uninstallPlugin(),
    mutationFn: async (params: PluginSimpleRequest) => {
      return pluginManagerClient.UninstallPlugin(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listInstalledPlugins.all() })
    },
  })
}

export function useDownloadPluginUninstallAffectScope() {
  return useMutation({
    mutationKey: pluginManageMutationKeys.downloadPluginUninstallAffectScope(),
    mutationFn: (data: PluginSimpleRequest) => {
      return request({
        path: '/v1/plugin-manager/plugins/download-check',
        method: 'POST',
        body: JSON.stringify(data),
      }, {
        service: 'plugin-manager',
        method: 'download-check',
      }, { forceDownload: true })
    },
  })
}

export function useApplyPluginToWorkspaces() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.applyPluginToWorkspaces(),
    mutationFn: async (params: ApplyPluginRequest) => {
      return pluginManagerClient.ApplyPlugin(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listInstalledPlugins.all() })
    },
  })
}

export function useSetPluginAllWorkspacePolicy() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.setPluginAllWorkspacePolicy(),
    mutationFn: async (params: SetPluginAllWorkspacePolicyRequest) => {
      return pluginManagerClient.SetPluginAllWorkspacePolicy(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listInstalledPlugins.all() })
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstallTasksCounts() })
    },
  })
}

export function useScalePluginInstance(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.scalePluginInstance(pluginInstanceId),
    mutationFn: async (params: { replicas: number }) => {
      return pluginInstanceClient.ScalePluginInstance({
        id: pluginInstanceId,
        replicas: params.replicas,
      })
    },
    onSuccess() {
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstancePods.item(pluginInstanceId) }),
        queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listInstalledPlugins.all() }),
      ])
    },
  })
}

export function useRestartPluginInstance() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.restartPluginInstance(),
    mutationFn: async (params: PluginInstanceSimpleRequest) => {
      return pluginInstanceClient.RestartPluginInstance(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstancePods.all() })
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.all() })
    },
  })
}

export function useRollbackPluginInstance() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.rollbackPluginInstance(),
    mutationFn: async (params: PluginRollbackRequest) => {
      return pluginInstanceClient.RollbackPlugin(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstances.all() })
    },
  })
}

export function useDeletePluginInstance() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.deletePluginInstance(),
    mutationFn: async (params: PluginInstanceSimpleRequest) => {
      return pluginInstanceClient.DeletePluginInstance(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstances.all() })
    },
  })
}

export function useCreateOrUpdateGlobalEnv() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.createOrUpdateGlobalEnv(),
    mutationFn: async (env: EnvItem) => {
      return pluginInstanceClient.CreateOrUpdateGlobalEnv({
        env,
        id: '',
      })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listGlobalEnv() })
    },
  })
}

export function useDeleteGlobalEnv() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.deleteGlobalEnv(),
    mutationFn: async (name: string) => {
      return pluginInstanceClient.DeleteGlobalEnv({ name })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listGlobalEnv() })
    },
  })
}

export function useParseLocalPackageFile() {
  return useMutation({
    mutationKey: pluginManageMutationKeys.parseLocalPackageFile(),
    mutationFn: async (file: File): Promise<PluginFromLocal> => {
      const formData = new FormData()
      formData.append('dify_plugin', file)
      const resp = await request<PluginFromLocal>({
        method: 'POST',
        path: '/v1/plugin-manager/plugins/upload-package',
        body: formData,
        headers: {
          'Content-Type': ContentType.upload,
        },
      }, {
        service: 'plugin-manager',
        method: 'upload-package',
      }, {
        bodyStringify: false,
      })
      return resp
    },
  })
}

export function useAbortEnvConfigChanges(pluginInstanceId: string) {
  return useMutation({
    mutationKey: pluginManageMutationKeys.abortEnvConfigChanges(pluginInstanceId),
    mutationFn: async () => {
      return pluginInstanceClient.AbortPluginInstanceEnvConfig({ id: pluginInstanceId })
    },
  })
}

export function useAbortResourceConfigChanges(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.abortResourceConfigChanges(pluginInstanceId),
    mutationFn: async () => {
      return pluginInstanceClient.AbortPluginInstanceResourceConfig({ id: pluginInstanceId })
    },
    onSuccess() {
      return queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId) })
    },
  })
}

export function useUpdateResourceConfig(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.updateResourceConfig(pluginInstanceId),
    mutationFn: async (params: {
      cpuLimit: string
      memoryLimit: string
    }) => {
      return pluginInstanceClient.UpdatePluginInstanceResourceConfig({
        id: pluginInstanceId,
        cpuLimit: params.cpuLimit,
        memoryLimit: params.memoryLimit,
      })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId) })
    },
  })
}

export function useSavePluginInstanceEnv(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.savePluginInstanceEnv(pluginInstanceId),
    mutationFn: async (env: EnvItem) => {
      return pluginInstanceClient.SavePluginInstanceEnv({
        id: pluginInstanceId,
        env: {
          name: env.name,
          value: env.value,
        },
      })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId) })
    },
  })
}

export function useDeletePluginInstanceEnv(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.deletePluginInstanceEnv(pluginInstanceId),
    mutationFn: async (name: string) => {
      return pluginInstanceClient.DeletePluginInstanceEnv({
        id: pluginInstanceId,
        name,
      })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId) })
    },
  })
}

export function useAbortPluginInstanceEnvConfig(pluginInstanceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.abortPluginInstanceEnvConfig(pluginInstanceId),
    mutationFn: async () => {
      return pluginInstanceClient.AbortPluginInstanceEnvConfig({ id: pluginInstanceId })
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.getPluginInstanceConfig.item(pluginInstanceId) })
    },
  })
}

export function useReinstallPlugin() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: pluginManageMutationKeys.reinstallPlugin(),
    mutationFn: async (params: PluginSimpleRequest) => {
      return pluginInstanceClient.ReinstallPlugin(params)
    },
    onSuccess() {
      queryClient.invalidateQueries({ queryKey: pluginManageQueryKeys.listPluginInstances.all() })
    },
  })
}
