import type { ListCredentialGroupByPluginItem, ListCredentialItem } from '@/server/api/plugin_manager'
import type { WorkspaceWithTenantJoinId } from '@/types/credential'
import { create } from 'zustand'

type CredentialStore = {
  credential: ListCredentialItem | null
  setCredential: (credential: ListCredentialItem | null) => void
  isDistributeAllWorkspace: boolean,
  setIsDistributeAllWorkspace: (isAll: boolean) => void
  credentialSelectedWorkspace: WorkspaceWithTenantJoinId[]
  setCredentialSelectedWorkspace: (workspace: WorkspaceWithTenantJoinId[]) => void
  credentialDeletedWorkspaces: WorkspaceWithTenantJoinId[]
  setCredentialDeletedWorkspaces: (workspaces: WorkspaceWithTenantJoinId[]) => void
  showDistributeCredentialDialog: boolean
  setShowDistributeCredentialDialog: (show: boolean) => void
  showDeleteCredentialDialog: boolean
  setShowDeleteCredentialDialog: (show: boolean) => void
  addCredentialDefaultValues?: Partial<ListCredentialGroupByPluginItem>
  setAddCredentialDefaultValues?: (values: Partial<ListCredentialGroupByPluginItem> | undefined) => void
  showAddCredentialDialog?: boolean
  setShowAddCredentialDialog?: (show: boolean) => void
  showEditCredentialDialog: boolean
  setShowEditCredentialDialog: (show: boolean) => void
  showErrorDialog?: boolean
  setShowErrorDialog?: (show: boolean, message: string) => void
  errorMessage?: string
}

export const useCredentialStore = create<CredentialStore>(set => ({
  credential: null,
  setCredential: (credential: ListCredentialItem | null) => set(() => ({ credential })),
  isDistributeAllWorkspace: false,
  setIsDistributeAllWorkspace: (isAll: boolean) => set(() => ({ isDistributeAllWorkspace: isAll })),
  credentialSelectedWorkspace: [],
  setCredentialSelectedWorkspace: (workspace: WorkspaceWithTenantJoinId[]) => set(() => ({ credentialSelectedWorkspace: workspace })),
  credentialDeletedWorkspaces: [],
  setCredentialDeletedWorkspaces: (workspaces: WorkspaceWithTenantJoinId[]) => set(() => ({ credentialDeletedWorkspaces: workspaces })),
  showDistributeCredentialDialog: false,
  setShowDistributeCredentialDialog: show => set(() => ({ showDistributeCredentialDialog: show })),
  showDeleteCredentialDialog: false,
  setShowDeleteCredentialDialog: show => set(() => ({ showDeleteCredentialDialog: show })),
  showEditCredentialDialog: false,
  setShowEditCredentialDialog: show => set(() => ({ showEditCredentialDialog: show })),
  showErrorDialog: false,
  errorMessage: undefined,
  setShowErrorDialog: (show, message) => set(() => ({
    showErrorDialog: show,
    errorMessage: message,
  })),
  showAddCredentialDialog: false,
  setShowAddCredentialDialog: show => set(() => ({ showAddCredentialDialog: show })),
  addCredentialDefaultValues: undefined,
  setAddCredentialDefaultValues: values => set(() => ({ addCredentialDefaultValues: values })),
}))
