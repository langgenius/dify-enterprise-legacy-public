import { pluginManageMutationKeys, pluginManageQueryKeys } from '../query-keys'

describe('plugin manage query keys', () => {
  it('preserves list keys and prefix keys', () => {
    const params = {
      category: 'model',
      pageNumber: 1,
      resultsPerPage: 10,
    }

    expect(pluginManageQueryKeys.listInstalledPlugins.list(params)).toEqual(['list-installed-plugins', params])
    expect(pluginManageQueryKeys.listInstalledPlugins.all()).toEqual(['list-installed-plugins'])
    expect(pluginManageQueryKeys.listPluginInstallTasks.list({ enabled: true })).toEqual(['list-plugin-install-tasks', { enabled: true }])
    expect(pluginManageQueryKeys.listPluginInstallTasks.all()).toEqual(['list-plugin-install-tasks'])
  })

  it('preserves mutation key parameters', () => {
    expect(pluginManageMutationKeys.scalePluginInstance('instance')).toEqual(['scale-plugin-instance', 'instance'])
    expect(pluginManageMutationKeys.updateResourceConfig('instance')).toEqual(['update-resource-config', 'instance'])
  })
})
