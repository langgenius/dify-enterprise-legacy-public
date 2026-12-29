import type { Workspace } from '@/server/api/enterprise'
import { create } from 'zustand'

type WorkspaceStore = {
  workspace: Workspace | null
  updateWorkspace: (workspace: Workspace) => void
}

export const useWorkspaceStore = create<WorkspaceStore>(set => ({
  workspace: null,
  updateWorkspace: workspace => set({ workspace }),
}))
