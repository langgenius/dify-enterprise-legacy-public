import type { PluginInstallationSettingsReply, UpdatePluginInstallationSettingsRequest } from '@/server/api/enterprise'
import { create } from 'zustand'

type InstallPluginStore = {
  pluginSettings: PluginInstallationSettingsReply | null
  setPluginSettings: (settings: PluginInstallationSettingsReply | null) => void
  updatePluginSettings: (settings: UpdatePluginInstallationSettingsRequest) => void
}

export const useInstallPluginStore = create<InstallPluginStore>(set => ({
  pluginSettings: null,
  setPluginSettings: (settings: PluginInstallationSettingsReply | null) => set({ pluginSettings: settings }),
  updatePluginSettings: (settings: UpdatePluginInstallationSettingsRequest) => set(state => ({
    pluginSettings: state.pluginSettings
      ? {
        ...state.pluginSettings,
        pluginInstallationScope: settings.pluginInstallationScope ?? state.pluginSettings.pluginInstallationScope,
        restrictToMarketplaceOnly: settings.restrictToMarketplaceOnly ?? state.pluginSettings.restrictToMarketplaceOnly,
      }
      : {
        pluginInstallationScope: settings.pluginInstallationScope,
        restrictToMarketplaceOnly: settings.restrictToMarketplaceOnly,
      },
  })),
}))
