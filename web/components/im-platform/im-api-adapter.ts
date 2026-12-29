import type { Contact, ImIdentity, ImProvider } from '@/components/contacts/types'
import type {
  ApiContact, ApiContactDetail, ApiContactIMIdentity, ApiContactSummary, ApiFeishuLarkCredentials,
  ApiIMChannelDetail, ApiIMCredentials, ApiIMDirectoryEntry, ApiIMIdentity,
  ApiIMSyncResult, ApiIMSyncRun, ApiPage, IMProvider,
} from '@/services/human-input-api'
import type { ImPlatform, SyncIdentityTag, SyncRecord, SyncReport, SyncTagState } from './types'
import type { PlatformSaveValues } from './platform-dialog'

export async function readAllPages<T>(loader: (params: {
  page: number,
  limit: number
}) => Promise<ApiPage<T>>): Promise<T[]> {
  const data: T[] = []
  let page = 1
  let limit = 100
  let total: number | undefined
  while (true) {
    const response = await loader({
      page,
      limit,
    })
    if (response.page !== page || !Number.isInteger(response.limit) || response.limit <= 0
      || !Number.isInteger(response.total) || response.total < 0
      || (total !== undefined && (response.limit !== limit || response.total !== total)))
      throw new Error('The paginated response changed while loading. Please retry.')

    const remaining = response.total - data.length
    if (response.data.length !== Math.min(response.limit, remaining))
      throw new Error('The paginated response is incomplete. Please retry.')

    data.push(...response.data)
    if (data.length === response.total)
      return data

    page = response.page + 1
    limit = response.limit
    total = response.total
  }
}

export function toUiProvider(provider: IMProvider): ImProvider | undefined {
  switch (provider) {
    case 'IM_PROVIDER_FEISHU':
      return 'feishu'
    case 'IM_PROVIDER_LARK':
      return 'lark'
    case 'IM_PROVIDER_SLACK':
      return 'slack'
    case 'IM_PROVIDER_DING_TALK':
      return 'dingtalk'
    case 'IM_PROVIDER_MS_TEAMS':
      return 'ms_teams'
    case 'IM_PROVIDER_WE_COM':
      return 'we_com'
    default:
      return undefined
  }
}

function identityDetails(identity: ApiContactIMIdentity): ImIdentity {
  return {
    id: identity.id,
    name: identity.displayName || identity.email || identity.providerUserId || identity.id,
    email: identity.email ?? '',
    providerUserId: identity.providerUserId,
  }
}

export function mapIdentity(identity: ApiIMIdentity): ImIdentity {
  return {
    ...identityDetails(identity),
    // Keep the existing picker interaction: only explicitly unbound identities
    // are available, with the current contact's identity handled by the picker.
    bound: identity.bindingStatus !== 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
  }
}

function mapContact(contact: ApiContact): Contact {
  return {
    id: contact.id,
    name: contact.name || contact.email || contact.id,
    email: contact.email ?? '',
    avatarUrl: contact.avatarUrl,
    joinedAt: contact.joinedAt ?? '',
    bindings: (contact.imBindings ?? []).flatMap((binding) => {
      const provider = toUiProvider(binding.provider)
      return provider ? [{
        id: binding.id,
        provider,
      }] : []
    }),
  }
}

export function mapContactDetail(detail: ApiContactDetail): Contact {
  const contact = mapContact(detail.contact)
  return {
    ...contact,
    bindings: contact.bindings.map((binding) => {
      const full = detail.imBindingDetails.find(item => item.id === binding.id)
      return full?.identity ? {
        ...binding,
        identity: {
          ...identityDetails(full.identity),
          bound: true,
        },
      } : binding
    }),
  }
}

export function mapPlatforms(providers: IMProvider[], current: ApiIMChannelDetail | null): ImPlatform[] {
  const currentProvider = current ? toUiProvider(current.summary.provider) : undefined
  if (current && !currentProvider)
    throw new Error('The configured IM provider is not supported by this page.')

  const available = new Set(providers.map(toUiProvider).filter(provider => provider !== undefined))
  if (currentProvider)
    available.add(currentProvider)

  const order: ImProvider[] = ['slack', 'feishu', 'lark', 'dingtalk', 'ms_teams', 'we_com']
  return order.filter(provider => available.has(provider)).map((provider) => {
    if (!current || provider !== currentProvider) {
      return {
        provider,
        appId: null,
        enabled: false,
        lastSync: null,
        credentials: provider === 'feishu' || provider === 'lark' ? {
          region: provider,
          hasVerificationToken: false,
          hasEncryptKey: false,
        } : undefined,
      }
    }

    const { summary, credentials } = current
    const region = summary.provider === 'IM_PROVIDER_LARK' ? 'lark' : 'feishu'
    const feishu = credentials[region]
    const appId = provider === 'feishu' || provider === 'lark' ? feishu?.appId
      : provider === 'slack' ? credentials.slack?.clientId
        : provider === 'dingtalk' ? credentials.dingTalk?.clientId
          : provider === 'ms_teams' ? credentials.msTeams?.clientId : credentials.weCom?.agentId
    return {
      provider,
      channelId: summary.id,
      configVersion: summary.configVersion,
      webhookUrl: summary.webhookUrl,
      appId: appId || summary.displayIdentifier,
      corpId: credentials.dingTalk?.corpId ?? credentials.weCom?.corpId,
      tenantId: credentials.msTeams?.tenantId,
      hasAppToken: credentials.slack?.hasAppToken,
      enabled: true,
      lastSync: null,
      credentials: provider === 'feishu' || provider === 'lark' ? {
        region,
        hasVerificationToken: feishu?.hasVerificationToken ?? false,
        hasEncryptKey: feishu?.hasEncryptKey ?? false,
      } : undefined,
      displayIdentifier: summary.displayIdentifier,
      status: summary.status,
      statusDescription: summary.statusDescription,
    }
  })
}

export function hasCompletePlatformCredentials(values: PlatformSaveValues): boolean {
  if (!values.appId.trim() || !values.secret?.trim())
    return false
  if ([values.verificationToken, values.encryptKey, values.appToken].some(value => value !== undefined && value !== '' && !value.trim()))
    return false
  if (values.provider === 'slack') {
    return Boolean(values.signingSecret?.trim() && values.botToken?.startsWith('xoxb-')
      && (!values.appToken || values.appToken.startsWith('xapp-')))
  }
  if (values.provider === 'dingtalk' || values.provider === 'we_com')
    return Boolean(values.corpId?.trim())
  return values.provider !== 'ms_teams' || Boolean(values.tenantId?.trim())
}

export function buildFeishuCredentials(values: {
  appId: string
  secret?: string
  verificationToken?: string
  encryptKey?: string
  clearedFields?: PlatformSaveValues['clearedFields']
}, region: 'feishu' | 'lark', currentAppId?: string): {
  credentials: ApiIMCredentials,
  updateMask: string[]
} {
  const fields: ApiFeishuLarkCredentials = {}
  const updateMask: string[] = []
  const appId = values.appId.trim()
  if (appId && appId !== currentAppId) {
    fields.appId = appId
    updateMask.push(`${region}.app_id`)
  }
  if (values.secret?.trim()) {
    fields.appSecret = values.secret
    updateMask.push(`${region}.app_secret`)
  }
  if (values.clearedFields?.includes('verificationToken') || values.verificationToken?.trim()) {
    fields.verificationToken = values.clearedFields?.includes('verificationToken') ? '' : values.verificationToken
    updateMask.push(`${region}.verification_token`)
  }
  if (values.clearedFields?.includes('encryptKey') || values.encryptKey?.trim()) {
    fields.encryptKey = values.clearedFields?.includes('encryptKey') ? '' : values.encryptKey
    updateMask.push(`${region}.encrypt_key`)
  }
  return {
    credentials: region === 'feishu' ? { feishu: fields } : { lark: fields },
    updateMask,
  }
}

function reportContact(contact?: ApiContactSummary): SyncRecord['contact'] {
  return {
    id: contact?.id ?? '',
    name: contact?.name || '—',
    email: contact?.email ?? '',
    avatarUrl: contact?.avatarUrl,
  }
}

function reportTag(provider: ImProvider, state: SyncTagState, entry?: ApiIMDirectoryEntry): SyncIdentityTag {
  return {
    provider,
    state,
    identity: entry ? {
      // This is a report label, never a synchronized identity suitable for PUT.
      id: entry.providerUserId,
      providerUserId: entry.providerUserId,
      name: entry.displayName ?? '',
      email: entry.email ?? '',
    } : null,
  }
}

export function mapSyncRecord(record: ApiIMSyncResult, provider: ImProvider): SyncRecord {
  if (record.added) {
    return {
      id: record.id,
      status: 'added',
      contact: reportContact(record.added.contact),
      tags: [reportTag(provider, 'added', record.added.entry)],
    }
  }
  if (record.notMatched) {
    return {
      id: record.id,
      status: 'unmatched',
      contact: reportContact(),
      tags: record.notMatched.entry ? [reportTag(provider, 'unbound', record.notMatched.entry)] : [],
    }
  }
  if (record.failed) {
    return {
      id: record.id,
      status: 'failed',
      reasonText: record.failed.reason,
      contact: reportContact(),
      tags: [reportTag(provider, 'failed', record.failed.entry)],
    }
  }
  if (record.removed) {
    return {
      id: record.id,
      status: 'removed',
      removalReason: record.removed.reason,
      contact: reportContact(record.removed.contact),
      tags: [reportTag(provider, 'removed', record.removed.lastKnownIdentity)],
    }
  }
  if (record.skipped) {
    return {
      id: record.id,
      status: 'skipped',
      contact: reportContact(record.skipped.contact),
      tags: record.skipped.entry ? [reportTag(provider, 'unchanged', record.skipped.entry)] : [],
    }
  }
  throw new Error('The synchronization result has no supported result type.')
}

export function mapSyncReport(run: ApiIMSyncRun, results: ApiIMSyncResult[] = []): SyncReport | null {
  const provider = toUiProvider(run.provider)
  if (!run.finishedAt || !provider)
    return null

  return {
    runId: run.id,
    channelId: run.channelId,
    provider,
    syncedAt: run.finishedAt,
    syncedBy: run.initiatorDisplayName ?? '',
    failed: run.status === 'IM_SYNC_RUN_STATUS_FAILED',
    errorMessage: run.status === 'IM_SYNC_RUN_STATUS_FAILED' ? run.errorMessage : undefined,
    counts: {
      added: run.resultCounts?.added ?? 0,
      unmatched: run.resultCounts?.notMatched ?? 0,
      failed: run.resultCounts?.failed ?? 0,
      removed: run.resultCounts?.removed ?? 0,
      skipped: run.resultCounts?.skipped ?? 0,
    },
    records: results.map(record => mapSyncRecord(record, provider)),
  }
}
