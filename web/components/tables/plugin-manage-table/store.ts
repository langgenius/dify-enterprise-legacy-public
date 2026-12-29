import type { ListFeaturesReply, PluginItem } from '@/server/api/plugin_manager'
import { create } from 'zustand'

type PluginManageStore = {
  plugin: PluginItem | null
  updatePlugin: (plugin: PluginItem) => void
  features: ListFeaturesReply
  setFeatures: (features: ListFeaturesReply) => void
}

export const usePluginManageStore = create<PluginManageStore>(set => ({
  plugin: null,
  updatePlugin: plugin => set({ plugin }),
  features: {
    serverless: {
      enabled: false,
    },
    metrics: {
      enabled: false,
    },
    env: {
      enabled: false,
    },
  },
  setFeatures: features => set({ features }),
}))
