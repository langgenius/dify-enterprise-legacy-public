import type { Workspace } from '@/server/api/plugin_manager'

export enum CredentialType {
  CREDENTIAL_TYPE_MODEL = 'CREDENTIAL_TYPE_MODEL',
  CREDENTIAL_TYPE_PLUGIN = 'CREDENTIAL_TYPE_PLUGIN',
}

export type WorkspaceWithTenantJoinId = Workspace & {
  tenantJoinId?: string
}
