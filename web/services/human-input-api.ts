import type {
  ClientTransport,
  Contact,
  ContactIMBinding,
  ContactIMIdentityDetail,
  ContactSummary,
  FeishuLarkIMCredentials,
  IMChannel,
  IMChannelConfiguration,
  IMChannelCredentials,
  IMDirectoryEntry,
  IMIdentity,
  IMProvider,
  IMSyncResult,
  IMSyncResultCounts,
  IMSyncRun,
  ListIMIdentitiesRequest,
  TestIMChannelResponse,
} from '@/server/api/enterprise'
import {
  createDefaultTransport,
  createEnterpriseContactClient,
  createEnterpriseIMChannelClient,
  createEnterpriseIMSyncClient,
} from '@/server/api/enterprise'
import { request } from './base'

export type {
  IMChannelStatus,
  IMProvider,
  IMSyncRemovalReason,
  IMSyncRunStatus,
} from '@/server/api/enterprise'
export type IMSyncResultType = Exclude<import('@/server/api/enterprise').IMSyncResultType, 'IM_SYNC_RESULT_TYPE_UNSPECIFIED'>

type Defaulted<T, K extends keyof T> = Partial<T> & { [P in K]-?: NonNullable<T[P]> }
type OneOf<T> = {
  [K in keyof T]: Pick<T, K> & Partial<Record<Exclude<keyof T, K>, never>>
}[keyof T]
type PartialProviders<T> = { [K in keyof T]-?: Partial<NonNullable<T[K]>> }

export type ApiPage<T> = {
  data: T[]
  page: number
  limit: number
  total: number
}
export type ApiListParams = Defaulted<ListIMIdentitiesRequest, 'page' | 'limit'>
export type ApiContactIMBinding = Defaulted<ContactIMBinding, 'id' | 'provider'>
export type ApiContact = Omit<Defaulted<Contact, 'id' | 'name' | 'email'>, 'imBindings'> & {
  imBindings?: ApiContactIMBinding[]
}
export type ApiContactIMIdentity = Defaulted<ContactIMIdentityDetail, 'id' | 'providerUserId'>
type ApiContactIMBindingDetail = ApiContactIMBinding & { identity: ApiContactIMIdentity }
export type ApiContactDetail = {
  contact: ApiContact
  imBindingDetails: ApiContactIMBindingDetail[]
}
export type ApiIMIdentity = Defaulted<IMIdentity, 'id' | 'providerUserId' | 'provider' | 'bindingStatus'>
export type ApiFeishuLarkCredentials = Partial<FeishuLarkIMCredentials>
// Masked edits may omit fields; the generated SDK still requires their keys.
export type ApiIMCredentials = OneOf<PartialProviders<IMChannelCredentials>>
export type ApiIMConfiguration = OneOf<PartialProviders<IMChannelConfiguration>>
export type ApiIMChannel = Defaulted<IMChannel, 'id' | 'provider' | 'displayIdentifier' | 'status' | 'configVersion'>
export type ApiIMChannelDetail = {
  summary: ApiIMChannel,
  credentials: ApiIMConfiguration
}
export type ApiIMChannelUpdate = {
  expectedConfigVersion: string
  credentials: ApiIMCredentials
  // Proto field paths, relative to credentials (e.g. feishu.app_secret).
  updateMask: readonly string[]
}
export type ApiIMChannelTest = { expectedConfigVersion: string } & (
  | {
    credentials?: never,
    updateMask?: never
  }
  | {
    credentials: ApiIMCredentials,
    updateMask: readonly string[]
  }
)
export type ApiIMTestResult = Defaulted<TestIMChannelResponse, 'status'>
type ApiIMSyncCounts = Partial<IMSyncResultCounts>
export type ApiIMSyncRun = Omit<Defaulted<IMSyncRun, 'id' | 'status' | 'provider' | 'channelId'>, 'channelConfigVersion' | 'resultCounts'> & {
  // ProtoJSON int64 can arrive as a string despite the SDK's number type.
  // Preserve it without conversion; channel writes use the separate opaque token.
  channelConfigVersion: string | number
  resultCounts?: ApiIMSyncCounts
}
export type ApiContactSummary = Defaulted<ContactSummary, 'id' | 'name'>
export type ApiIMDirectoryEntry = Defaulted<IMDirectoryEntry, 'providerUserId'>
export type ApiIMSyncResult = { id: string } & OneOf<{
  added: {
    contact: ApiContactSummary,
    entry: ApiIMDirectoryEntry
  }
  notMatched: { entry?: ApiIMDirectoryEntry }
  failed: {
    entry?: ApiIMDirectoryEntry,
    reason: string
  }
  removed: {
    contact: ApiContactSummary
    lastKnownIdentity: ApiIMDirectoryEntry & { identityId: string }
    reason: NonNullable<NonNullable<IMSyncResult['removed']>['reason']>
  }
  skipped: {
    contact: ApiContactSummary,
    entry?: ApiIMDirectoryEntry
  }
}>

export function getHumanInputErrorReason(error: unknown): string | undefined {
  if (typeof error === 'object' && error !== null && 'reason' in error && typeof error.reason === 'string')
    return error.reason
  return undefined
}

function transport(rawId?: { contactId: string } | { channelId: string }): ClientTransport {
  return {
    // Defer fetch access so importing the unary SDK also works during SSR/tests.
    ...createDefaultTransport({ request: (...args) => globalThis.fetch(...args) }),
    unary(path, method, body, meta) {
      // The SDK interpolates path IDs verbatim and also includes them in bodies.
      // Give it an encoded path ID, restoring the original value only in JSON.
      if (body && rawId) {
        const payload: unknown = JSON.parse(body)
        if (!payload || typeof payload !== 'object' || Array.isArray(payload))
          throw new Error('Expected an IM API request object')
        body = JSON.stringify({
          ...payload,
          ...rawId,
        })
      }
      return request({
        path: `/${path}`,
        method,
        body,
      }, meta, meta.method === 'GetLatestIMSyncRun'
        ? { silentErrorReasons: ['HUMAN_INPUT_CHANNEL_NOT_CONFIGURED', 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND'] }
        : meta.method === 'UpdateIMChannel'
          ? { silentErrorReasons: ['HUMAN_INPUT_REPLACEMENT_REQUIRED'] }
          : undefined)
    },
  }
}

const contacts = createEnterpriseContactClient(transport())
const channels = createEnterpriseIMChannelClient(transport())
const sync = createEnterpriseIMSyncClient(transport())
const contactClient = (contactId: string) => createEnterpriseContactClient(transport({ contactId }))
const channelClient = (channelId: string) => createEnterpriseIMChannelClient(transport({ channelId }))

function required<T>(value: T | undefined, name: string): T {
  if (value === undefined)
    throw new Error(`Missing ${name} in IM API response`)
  return value
}

function contactBinding(value: ContactIMBinding): ApiContactIMBinding {
  return {
    ...value,
    id: value.id ?? '',
    provider: value.provider ?? 'IM_PROVIDER_UNSPECIFIED',
  }
}

function contact(value: Contact | undefined): ApiContact {
  const data = required(value, 'contact')
  return {
    ...data,
    id: data.id ?? '',
    name: data.name ?? '',
    email: data.email ?? '',
    imBindings: data.imBindings?.map(contactBinding),
  }
}

function contactIdentity(value: ContactIMIdentityDetail | undefined): ApiContactIMIdentity {
  const data = required(value, 'identity')
  return {
    ...data,
    id: data.id ?? '',
    providerUserId: data.providerUserId ?? '',
  }
}

function channel(value: IMChannel | undefined): ApiIMChannel {
  const data = required(value, 'channel')
  return {
    ...data,
    id: data.id ?? '',
    provider: data.provider ?? 'IM_PROVIDER_UNSPECIFIED',
    displayIdentifier: data.displayIdentifier ?? '',
    status: data.status ?? 'IM_CHANNEL_STATUS_UNSPECIFIED',
    configVersion: data.configVersion ?? '',
  }
}

function configuration(value: IMChannelConfiguration | undefined): ApiIMConfiguration {
  const data = required(value, 'configuration')
  if (data.feishu)
    return { feishu: data.feishu }
  if (data.lark)
    return { lark: data.lark }
  if (data.slack)
    return { slack: data.slack }
  if (data.dingTalk)
    return { dingTalk: data.dingTalk }
  if (data.msTeams)
    return { msTeams: data.msTeams }
  if (data.weCom)
    return { weCom: data.weCom }
  throw new Error('Missing provider configuration in IM API response')
}

function credentials(value: ApiIMCredentials): IMChannelCredentials {
  // Undefined keys satisfy the SDK's message types and are omitted by JSON.
  return {
    feishu: value.feishu && {
      appId: undefined,
      appSecret: undefined,
      verificationToken: undefined,
      encryptKey: undefined,
      ...value.feishu,
    },
    lark: value.lark && {
      appId: undefined,
      appSecret: undefined,
      verificationToken: undefined,
      encryptKey: undefined,
      ...value.lark,
    },
    slack: value.slack && {
      clientId: undefined,
      clientSecret: undefined,
      signingSecret: undefined,
      botToken: undefined,
      appToken: undefined,
      ...value.slack,
    },
    dingTalk: value.dingTalk && {
      corpId: undefined,
      clientId: undefined,
      clientSecret: undefined,
      ...value.dingTalk,
    },
    msTeams: value.msTeams && {
      tenantId: undefined,
      clientId: undefined,
      clientSecret: undefined,
      ...value.msTeams,
    },
    weCom: value.weCom && {
      corpId: undefined,
      agentId: undefined,
      secret: undefined,
      ...value.weCom,
    },
  }
}

function syncRun(value: IMSyncRun | undefined): ApiIMSyncRun {
  const data = required(value, 'sync run')
  return {
    ...data,
    id: data.id ?? '',
    status: data.status ?? 'IM_SYNC_RUN_STATUS_UNSPECIFIED',
    provider: data.provider ?? 'IM_PROVIDER_UNSPECIFIED',
    channelId: data.channelId ?? '',
    channelConfigVersion: data.channelConfigVersion ?? '0',
  }
}

function summary(value: ContactSummary | undefined): ApiContactSummary {
  const data = required(value, 'contact summary')
  return {
    ...data,
    id: data.id ?? '',
    name: data.name ?? '',
  }
}

function entry(value: IMDirectoryEntry | undefined): ApiIMDirectoryEntry {
  const data = required(value, 'directory entry')
  return {
    ...data,
    providerUserId: data.providerUserId ?? '',
  }
}

function syncResult(value: IMSyncResult): ApiIMSyncResult {
  const id = value.id ?? ''
  if (value.added) {
    return {
      id,
      added: {
        contact: summary(value.added.contact),
        entry: entry(value.added.entry),
      },
    }
  }
  if (value.notMatched) {
    return {
      id,
      notMatched: { entry: value.notMatched.entry && entry(value.notMatched.entry) },
    }
  }
  if (value.failed) {
    return {
      id,
      failed: {
        entry: value.failed.entry && entry(value.failed.entry),
        reason: value.failed.reason ?? '',
      },
    }
  }
  if (value.removed) {
    const identity = required(value.removed.lastKnownIdentity, 'historical identity')
    return {
      id,
      removed: {
        contact: summary(value.removed.contact),
        lastKnownIdentity: {
          ...entry(identity),
          identityId: identity.identityId ?? '',
        },
        reason: value.removed.reason ?? 'IM_SYNC_REMOVAL_REASON_UNSPECIFIED',
      },
    }
  }
  if (value.skipped) {
    return {
      id,
      skipped: {
        contact: summary(value.skipped.contact),
        entry: value.skipped.entry && entry(value.skipped.entry),
      },
    }
  }
  throw new Error('Missing result in IM API response')
}

function fieldMask(paths: readonly string[]) {
  // google.protobuf.FieldMask is a comma-separated lowerCamelCase JSON string.
  return paths.map(path => path.replace(/_([a-z])/g, (_, letter: string) => letter.toUpperCase())).join(',')
}

function pageDefaults<T, U>(result: Partial<ApiPage<T>>, params: {
  page: number,
  limit: number
}, convert: (item: T) => U): ApiPage<U> {
  return {
    data: (result.data ?? []).map(convert),
    page: result.page ?? (params.page || 1),
    limit: result.limit ?? (params.limit || 20),
    total: result.total ?? 0,
  }
}

function testResult(value: TestIMChannelResponse): ApiIMTestResult {
  return {
    ...value,
    status: value.status ?? 'IM_CONNECTION_TEST_STATUS_UNSPECIFIED',
  }
}

export const humanInputApi = {
  async getContact(contactId: string): Promise<ApiContactDetail> {
    const result = await contactClient(contactId).GetContact({ contactId: encodeURIComponent(contactId) })
    return {
      contact: contact(result.contact),
      imBindingDetails: (result.imBindingDetails ?? []).map(binding => ({
        ...contactBinding(binding),
        identity: contactIdentity(binding.identity),
      })),
    }
  },
  async listIdentities(params: ApiListParams): Promise<ApiPage<ApiIMIdentity>> {
    const result = await contacts.ListIMIdentities({
      ...params,
      keyword: params.keyword,
    })
    return pageDefaults(result, params, identity => ({
      ...identity,
      id: identity.id ?? '',
      providerUserId: identity.providerUserId ?? '',
      provider: identity.provider ?? 'IM_PROVIDER_UNSPECIFIED',
      bindingStatus: identity.bindingStatus ?? 'IM_IDENTITY_BINDING_STATUS_UNSPECIFIED',
    }))
  },
  async setBinding(contactId: string, identityId: string): Promise<{ contact: ApiContact }> {
    const result = await contactClient(contactId).SetContactIMBinding({
      contactId: encodeURIComponent(contactId),
      identityId,
    })
    return { contact: contact(result.contact) }
  },
  deleteBinding(contactId: string) {
    return contactClient(contactId).DeleteContactIMBinding({ contactId: encodeURIComponent(contactId) })
  },
  async listProviders(): Promise<{ providers: IMProvider[] }> {
    const result = await channels.ListIMChannelProviders({})
    return { providers: result.providers ?? [] }
  },
  async listChannels(): Promise<{ channels: ApiIMChannel[] }> {
    const result = await channels.ListIMChannels({})
    return { channels: (result.channels ?? []).map(channel) }
  },
  async getChannel(channelId: string): Promise<ApiIMChannelDetail> {
    const result = await channelClient(channelId).GetIMChannel({ channelId: encodeURIComponent(channelId) })
    return {
      summary: channel(result.summary),
      credentials: configuration(result.credentials),
    }
  },
  async createChannel(value: ApiIMCredentials): Promise<ApiIMChannel> {
    return channel(await channels.CreateIMChannel({ credentials: credentials(value) }))
  },
  async updateChannel(channelId: string, values: ApiIMChannelUpdate): Promise<ApiIMChannel> {
    return channel(await channelClient(channelId).UpdateIMChannel({
      channelId: encodeURIComponent(channelId),
      expectedConfigVersion: values.expectedConfigVersion,
      credentials: credentials(values.credentials),
      updateMask: fieldMask(values.updateMask),
    }))
  },
  async replaceChannel(channelId: string, values: Pick<ApiIMChannelUpdate, 'expectedConfigVersion' | 'credentials'>): Promise<ApiIMChannel> {
    return channel(await channelClient(channelId).ReplaceIMChannel({
      channelId: encodeURIComponent(channelId),
      expectedConfigVersion: values.expectedConfigVersion,
      credentials: credentials(values.credentials),
    }))
  },
  async deleteChannel(channelId: string, expectedConfigVersion: string): Promise<{ channelId: string }> {
    const result = await channelClient(channelId).DeleteIMChannel({
      channelId: encodeURIComponent(channelId),
      expectedConfigVersion,
    })
    return { channelId: result.channelId ?? '' }
  },
  async testChannel(value: ApiIMCredentials): Promise<ApiIMTestResult> {
    return testResult(await channels.TestIMChannel({ credentials: credentials(value) }))
  },
  async testSavedChannel(channelId: string, values: ApiIMChannelTest): Promise<ApiIMTestResult> {
    return testResult(await channelClient(channelId).TestSavedIMChannel({
      channelId: encodeURIComponent(channelId),
      expectedConfigVersion: values.expectedConfigVersion,
      credentials: values.credentials === undefined ? undefined : credentials(values.credentials),
      updateMask: values.updateMask === undefined ? undefined : fieldMask(values.updateMask),
    }))
  },
  async createSyncRun(): Promise<{ run: ApiIMSyncRun }> {
    return { run: syncRun((await sync.CreateIMSyncRun({})).run) }
  },
  async getLatestSyncRun(): Promise<{ run: ApiIMSyncRun }> {
    return { run: syncRun((await sync.GetLatestIMSyncRun({})).run) }
  },
  async getLatestSyncResults(params: {
    result: IMSyncResultType,
    page: number,
    limit: number
  }): Promise<ApiPage<ApiIMSyncResult>> {
    return pageDefaults(await sync.ListLatestIMSyncRunResults(params), params, syncResult)
  },
}
