import type { IMChannelStatus, IMSyncRemovalReason } from '@/services/human-input-api'
import type { Contact, ImIdentity, ImProvider } from '@/components/contacts/types'

export const syncStatuses = ['added', 'unmatched', 'failed', 'removed', 'skipped'] as const
export type SyncStatus = typeof syncStatuses[number]
export type SyncTagState = 'unbound' | 'added' | 'unchanged' | 'removed' | 'failed'

export type SyncIdentityTag = {
  provider: ImProvider
  state: SyncTagState
  identity: ImIdentity | null
}

export type SyncRecord = {
  id: string
  status: SyncStatus
  reasonText?: string
  removalReason?: IMSyncRemovalReason
  contact: Pick<Contact, 'id' | 'name' | 'email' | 'avatarUrl' | 'avatarColor'>
  tags: SyncIdentityTag[]
}

export type SyncReport = {
  runId: string
  channelId: string
  provider: ImProvider
  syncedAt: string
  syncedBy: string
  failed?: boolean
  errorMessage?: string
  records: SyncRecord[]
  counts: Record<SyncStatus, number>
}

export type PlatformCredentials = {
  hasVerificationToken: boolean
  hasEncryptKey: boolean
  region: 'feishu' | 'lark'
}

export type ImPlatform = {
  channelId?: string
  configVersion?: string
  webhookUrl?: string
  provider: ImProvider
  appId: string | null
  corpId?: string
  tenantId?: string
  hasAppToken?: boolean
  enabled: boolean
  lastSync: SyncReport | null
  credentials?: PlatformCredentials
  displayIdentifier?: string
  status?: IMChannelStatus
  statusDescription?: string
}
