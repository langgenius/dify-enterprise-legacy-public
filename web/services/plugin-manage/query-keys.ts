import type { ListPluginIdsRequest, ListUsedWorkflowsRequest, QueryTimeseriesMetricsRequest } from '../../server/api/plugin_manager'

export const pluginManageQueryKeys = {
  listInstalledPlugins: {
    all: () => ['list-installed-plugins'] as const,
    list: (params: ListPluginIdsRequest) => ['list-installed-plugins', params] as const,
  },
  listPluginInstallTasks: {
    all: () => ['list-plugin-install-tasks'] as const,
    list: (params: {
      resultsPerPage?: number
      enabled?: boolean
    }) => ['list-plugin-install-tasks', params] as const,
  },
  getPluginInstallTaskLogs: (taskId?: string) => ['get-plugin-install-task-logs', taskId] as const,
  listPluginInstallTasksCounts: () => ['list-plugin-install-tasks-counts'] as const,
  getPluginsFromMarketplace: (key?: string, pageSize?: number) => ['get-plugins-from-marketplace', key, pageSize] as const,
  getPluginVersionsFromMarketplace: (pluginId?: string) => ['get-plugin-versions-from-marketplace', pluginId] as const,
  getPluginInstalledWorkspaces: (pluginId: string) => ['get-plugin-installed-workspaces', pluginId] as const,
  getWorkspaceInstalledPluginVersions: (pluginId?: string) => ['get-workspace-installed-plugin-versions', pluginId] as const,
  getWorkspaceUsedPluginVersions: (pluginId?: string) => ['get-workspace-used-plugin-versions', pluginId] as const,
  getPluginInstalledWorkspacesAndWorkflows: (pluginId: string) => ['get-plugin-installed-workspaces-and-workflows', pluginId] as const,
  listPluginInstances: {
    all: () => ['list-plugin-instances'] as const,
    item: (pluginUniqueIdentifier: string) => ['list-plugin-instances', pluginUniqueIdentifier] as const,
  },
  listPluginInstancePods: {
    all: () => ['list-plugin-instance-pods'] as const,
    item: (pluginInstanceId: string) => ['list-plugin-instance-pods', pluginInstanceId] as const,
  },
  listGlobalEnv: () => ['list-global-env'] as const,
  getPluginInstanceConfig: {
    all: () => ['get-plugin-instance-config'] as const,
    item: (pluginInstanceId: string) => ['get-plugin-instance-config', pluginInstanceId] as const,
  },
  getPluginResourceRequest: () => ['get-plugin-resource-request'] as const,
  getPluginInstanceMetadata: (pluginInstanceId: string) => ['get-plugin-instance-metadata', pluginInstanceId] as const,
  getPluginInstanceStatistics: (params: QueryTimeseriesMetricsRequest) => ['get-plugin-instance-statistics', params] as const,
  listFeatures: () => ['list-features'] as const,
  listUsedWorkflows: (params: ListUsedWorkflowsRequest) => ['list-used-workflows', params] as const,
}

export const pluginManageMutationKeys = {
  cleanUpPluginInstallTasks: () => ['clean-up-plugin-install-tasks'] as const,
  installPluginFromMarketplace: () => ['install-plugin-from-marketplace'] as const,
  uninstallPlugin: () => ['uninstall-plugin'] as const,
  downloadPluginUninstallAffectScope: () => ['download-plugin-uninstall-affect-scope'] as const,
  applyPluginToWorkspaces: () => ['apply-plugin-to-workspaces'] as const,
  setPluginAllWorkspacePolicy: () => ['set-plugin-all-workspace-policy'] as const,
  scalePluginInstance: (pluginInstanceId: string) => ['scale-plugin-instance', pluginInstanceId] as const,
  restartPluginInstance: () => ['restart-plugin-instance'] as const,
  rollbackPluginInstance: () => ['rollback-plugin-instance'] as const,
  deletePluginInstance: () => ['delete-plugin-instance'] as const,
  createOrUpdateGlobalEnv: () => ['create-or-update-global-env'] as const,
  deleteGlobalEnv: () => ['delete-global-env'] as const,
  parseLocalPackageFile: () => ['parse-local-package-file'] as const,
  abortEnvConfigChanges: (pluginInstanceId: string) => ['abort-env-config-changes', pluginInstanceId] as const,
  abortResourceConfigChanges: (pluginInstanceId: string) => ['abort-resource-config-changes', pluginInstanceId] as const,
  updateResourceConfig: (pluginInstanceId: string) => ['update-resource-config', pluginInstanceId] as const,
  savePluginInstanceEnv: (pluginInstanceId: string) => ['save-plugin-instance-env', pluginInstanceId] as const,
  deletePluginInstanceEnv: (pluginInstanceId: string) => ['delete-plugin-instance-env', pluginInstanceId] as const,
  abortPluginInstanceEnvConfig: (pluginInstanceId: string) => ['abort-plugin-instance-env-config', pluginInstanceId] as const,
  reinstallPlugin: () => ['reinstall-plugin'] as const,
}
