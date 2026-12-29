import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, waitFor } from '@testing-library/react'
import { useEffect } from 'react'
import { toast } from 'sonner'
import { identityDirectoryOptions } from '@/components/contacts/im-identity-directory'
import { enterpriseMemberClient } from '@/services'
import type { ContactIMBinding, ListMembersReply, ListMembersReq } from '@/server/api/enterprise'
import { membersQueryKey, useMembers } from '@/services/members'
import { humanInputApi } from '@/services/human-input-api'
import type { ApiContact, ApiIMChannel, ApiIMConfiguration, ApiIMCredentials, ApiIMSyncRun } from '@/services/human-input-api'
import { ImManagementProvider, useImManagement } from '../im-management'
import type { PlatformSaveValues } from '../platform-dialog'

const mockT = (key: string) => key
jest.mock('react-i18next', () => ({ useTranslation: () => ({ t: mockT }) }))
jest.mock('sonner', () => ({
  toast: {
    success: jest.fn(),
    error: jest.fn(),
    warning: jest.fn(),
    info: jest.fn(),
  },
}))
jest.mock('@/services/human-input-api', () => {
  const actual = jest.requireActual('@/services/human-input-api')
  return {
    ...actual,
    humanInputApi: Object.fromEntries(Object.keys(actual.humanInputApi).map(key => [key, jest.fn()])),
  }
})

jest.mock('@/services', () => ({ enterpriseMemberClient: { ListMembers: jest.fn() } }))

const api = jest.mocked(humanInputApi)
const listMembers = jest.mocked(enterpriseMemberClient.ListMembers)
const accountId = 'member-1'
const contact: ApiContact = {
  id: 'contact-1',
  name: 'Real contact',
  email: 'real@example.test',
  joinedAt: '2026-01-01T00:00:00Z',
  imBindings: [],
}
const channel: ApiIMChannel = {
  id: 'channel-1',
  provider: 'IM_PROVIDER_FEISHU',
  displayIdentifier: 'app-1',
  status: 'IM_CHANNEL_STATUS_CONNECTED',
  configVersion: 'revision-1',
  webhookUrl: 'https://example.test/webhook',
}
const run: ApiIMSyncRun = {
  id: 'run-1',
  channelId: channel.id,
  channelConfigVersion: '1',
  provider: channel.provider,
  status: 'IM_SYNC_RUN_STATUS_QUEUED',
}

let management: ReturnType<typeof useImManagement>
let members: Pick<ReturnType<typeof useMembers>, 'data' | 'isFetching' | 'isError'>
const queryScope = ['human-input', 'integration-admin']
const pageParams: ListMembersReq = {
  email: undefined,
  status: 'active',
  workspaceId: undefined,
  groupName: undefined,
  pageNumber: 1,
  resultsPerPage: 10,
  reverse: true,
}

function membersReply(bindings: ContactIMBinding[] = [], name = contact.name): ListMembersReply {
  return {
    data: [{
      account: {
        id: accountId,
        name,
        email: contact.email,
      },
      workspaces: [],
      groups: [],
      ownsAnyWorkspace: false,
      status: 'active',
      createdAt: contact.joinedAt,
      lastActiveAt: undefined,
    }],
    pagination: {
      totalCount: 1,
      totalPages: 1,
      perPage: 10,
      currentPage: 1,
    },
    imContactsByAccountId: {
      [accountId]: {
        contactId: contact.id,
        imBindings: bindings,
      },
    },
  }
}
const clients: QueryClient[] = []

function Probe() {
  const value = useImManagement()
  const { data, isFetching, isError } = useMembers(pageParams)
  useEffect(() => {
    management = value
    members = {
      data,
      isFetching,
      isError,
    }
  }, [value, data, isFetching, isError])
  return null
}

async function mount() {
  const client = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        gcTime: Infinity,
      },
    },
  })
  clients.push(client)
  render(<QueryClientProvider client={client}>
    <ImManagementProvider userId="integration-admin"><Probe /></ImManagementProvider>
  </QueryClientProvider>)
  await waitFor(() => {
    expect(members.isFetching).toBe(false)
    expect(management.channelsLoading).toBe(false)
  })
  return client
}

beforeEach(() => {
  jest.clearAllMocks()
  for (const method of Object.values(api))
    method.mockReset()
  listMembers.mockReset().mockResolvedValue(membersReply())
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_FEISHU'] })
  api.listChannels.mockResolvedValue({ channels: [channel] })
  api.getChannel.mockResolvedValue({
    summary: channel,
    credentials: { feishu: { appId: 'app-1' } },
  })
  api.getLatestSyncRun.mockRejectedValue({ reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND' })
  api.getContact.mockResolvedValue({
    contact,
    imBindingDetails: [],
  })
  api.listIdentities.mockResolvedValue({
    data: [{
      id: 'identity-1',
      providerUserId: 'external-1',
      provider: 'IM_PROVIDER_FEISHU',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
    }],
    page: 1,
    limit: 100,
    total: 1,
  })
})

afterEach(() => {
  for (const client of clients.splice(0))
    client.clear()
})

test('API failures stay errors and never fall back to mock members or configured channels', async () => {
  listMembers.mockRejectedValue(new Error('Members unavailable'))
  api.listChannels.mockRejectedValue(new Error('Channels unavailable'))
  await mount()
  expect(members.isError).toBe(true)
  expect(management.channelsError).toBe(true)
  expect(members.data.data).toEqual([])
  expect(management.platforms).toEqual([])
  expect(api.createChannel).not.toHaveBeenCalled()
})

test('a bound identity remains disabled by the current interaction and never sends binding PUT', async () => {
  api.listIdentities.mockResolvedValue({
    data: [{
      id: 'identity-1',
      providerUserId: 'external-1',
      provider: 'IM_PROVIDER_FEISHU',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_BOUND',
    }],
    page: 1,
    limit: 100,
    total: 1,
  })
  await mount()
  await act(async () => {
    expect(await management.setBinding(contact.id, 'feishu', {
      provider: 'feishu',
      identity: {
        id: 'identity-1',
        providerUserId: 'external-1',
        name: 'Selected',
        email: '',
      },
    })).toBe(false)
  })
  expect(api.setBinding).not.toHaveBeenCalled()
  expect(api.listIdentities).toHaveBeenCalledWith({
    keyword: 'external-1',
    page: 1,
    limit: 20,
  })
  expect(members.data.imContactsByAccountId?.[accountId]?.imBindings).toEqual([])
  expect(toast.warning).toHaveBeenCalledWith('identity.inUse')
})

test('a failed binding write returns false without altering the cached list', async () => {
  api.setBinding.mockRejectedValue({ reason: 'HUMAN_INPUT_IM_BINDING_CONFLICT' })
  const client = await mount()
  const key = [...membersQueryKey, pageParams]
  const before = client.getQueryData(key)
  expect(before).toBeDefined()
  await act(async () => {
    expect(await management.setBinding(contact.id, 'feishu', {
      provider: 'feishu',
      identity: {
        id: 'identity-1',
        providerUserId: 'external-1',
        name: 'Selected',
        email: '',
      },
    })).toBe(false)
  })
  expect(api.setBinding).toHaveBeenCalledWith(contact.id, 'identity-1')
  expect(client.getQueryData(key)).toBe(before)
})

test('saving rechecks only provider user ID matches and writes the exact internal identity ID', async () => {
  const selected = {
    id: 'selected',
    providerUserId: 'user-1',
    name: 'Selected',
    email: '',
  }
  api.listIdentities.mockImplementation(async ({ page }) => ({
    page,
    limit: 1,
    total: 3,
    data: [{
      id: page === 2 ? selected.id : 'another',
      providerUserId: page === 2 ? selected.providerUserId : 'user-10',
      provider: 'IM_PROVIDER_FEISHU',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
    }],
  }))
  await mount()
  await act(async () => {
    expect(await management.setBinding(contact.id, 'feishu', {
      provider: 'feishu',
      identity: selected,
    })).toBe(true)
  })
  expect(api.listIdentities.mock.calls).toEqual([
    [{
      keyword: 'user-1',
      page: 1,
      limit: 20,
    }],
    [{
      keyword: 'user-1',
      page: 2,
      limit: 20,
    }],
  ])
  expect(api.setBinding).toHaveBeenCalledWith(contact.id, selected.id)
})

test('unbinding refreshes the contact even when another administrator already removed the binding', async () => {
  api.deleteBinding.mockRejectedValueOnce({ reason: 'HUMAN_INPUT_IM_BINDING_NOT_FOUND' })
  await mount()
  const reads = listMembers.mock.calls.length
  await act(async () => {
    expect(await management.setBinding(contact.id, 'feishu', null)).toBe(true)
  })
  expect(api.deleteBinding).toHaveBeenCalledWith(contact.id)
  expect(listMembers.mock.calls.length).toBeGreaterThan(reads)
  expect(api.listIdentities).not.toHaveBeenCalled()
})

test('saving uses the captured revision and only edited fields, without caching secrets', async () => {
  api.updateChannel.mockResolvedValue({
    ...channel,
    configVersion: 'revision-2',
  })
  const client = await mount()
  await act(async () => {
    expect(await management.savePlatform({
      provider: 'feishu',
      channelId: channel.id,
      configVersion: 'revision-1',
      appId: 'app-1',
      secret: 'private-new-secret',
      verificationToken: '',
    })).toMatchObject({
      channelId: channel.id,
      configVersion: 'revision-2',
    })
  })
  expect(api.updateChannel).toHaveBeenCalledWith(channel.id, {
    expectedConfigVersion: 'revision-1',
    credentials: { feishu: { appSecret: 'private-new-secret' } },
    updateMask: ['feishu.app_secret'],
  })
  expect(JSON.stringify(client.getQueryCache().getAll().map(query => query.state.data))).not.toContain('private-new-secret')
  expect(client.getMutationCache().getAll()).toHaveLength(0)

  await act(async () => {
    await expect(management.savePlatform({
      provider: 'feishu',
      channelId: channel.id,
      configVersion: 'stale-revision',
      appId: 'app-1',
      secret: 'must-not-send',
    })).rejects.toThrow()
  })
  expect(api.updateChannel).toHaveBeenCalledTimes(1)
})

test.each(['create', 'update'] as const)('a failed channel %s never claims success or updates the configured state', async (operation) => {
  if (operation === 'create')
    api.listChannels.mockResolvedValue({ channels: [] })
  api.createChannel.mockRejectedValue(new Error('Create failed'))
  api.updateChannel.mockRejectedValue(new Error('Update failed'))
  await mount()
  const original = management.platforms
  await act(async () => {
    await expect(management.savePlatform({
      provider: 'feishu',
      appId: operation === 'create' ? 'new-app' : 'app-1',
      secret: 'private-secret',
      ...(operation === 'update' ? {
        channelId: channel.id,
        configVersion: channel.configVersion,
      } : {}),
    })).rejects.toThrow()
  })
  expect(management.platforms).toEqual(original)
  expect(toast.success).not.toHaveBeenCalled()
})

test('sync waits for terminal state before refreshing member bindings and reporting success', async () => {
  const client = await mount()
  await waitFor(() => expect(api.getLatestSyncRun).toHaveBeenCalled())
  api.createSyncRun.mockResolvedValue({ run })
  api.getLatestSyncRun.mockResolvedValue({ run })
  const initialReads = listMembers.mock.calls.length
  await act(async () => { expect(await management.sync('feishu')).toBe(true) })
  await waitFor(() => expect(management.syncing).toBe(true))
  expect(listMembers).toHaveBeenCalledTimes(initialReads)
  expect(toast.success).not.toHaveBeenCalled()

  const completed = {
    ...run,
    status: 'IM_SYNC_RUN_STATUS_SUCCEEDED',
    finishedAt: '2026-11-06T00:00:00Z',
  } as const
  api.getLatestSyncRun.mockResolvedValue({ run: completed })
  await act(async () => {
    client.setQueryData(['human-input', 'integration-admin', 'sync', channel.id, channel.configVersion], completed)
  })
  await waitFor(() => expect(listMembers.mock.calls.length).toBeGreaterThan(initialReads))
  expect(management.syncing).toBe(false)
  expect(toast.success).toHaveBeenCalledTimes(1)
})

test('a delayed latest read cannot overwrite a newly created queued run', async () => {
  let resolveOldRead!: (value: { run: ApiIMSyncRun }) => void
  const oldRead = new Promise<{ run: ApiIMSyncRun }>((resolve) => { resolveOldRead = resolve })
  api.getLatestSyncRun.mockReturnValueOnce(oldRead)
  api.createSyncRun.mockResolvedValue({ run })
  const client = await mount()
  await waitFor(() => expect(api.getLatestSyncRun).toHaveBeenCalledTimes(1))
  const syncKey = ['human-input', 'integration-admin', 'sync', channel.id, channel.configVersion]

  await act(async () => { expect(await management.sync('feishu')).toBe(true) })
  await waitFor(() => expect(management.syncing).toBe(true))
  expect(client.getQueryData(syncKey)).toEqual(run)

  await act(async () => {
    resolveOldRead({
      run: {
        ...run,
        id: 'previous-run',
        status: 'IM_SYNC_RUN_STATUS_SUCCEEDED',
        finishedAt: '2026-11-05T00:00:00Z',
      },
    })
    await oldRead
  })
  expect(client.getQueryData(syncKey)).toEqual(run)
  expect(management.syncing).toBe(true)
  expect(toast.success).not.toHaveBeenCalled()
})

test('no-run 404 is normal, and dispatch 503 rechecks latest before allowing another sync', async () => {
  const client = await mount()
  const syncKey = ['human-input', 'integration-admin', 'sync', channel.id, channel.configVersion]
  await waitFor(() => expect(client.getQueryData(syncKey)).toBeNull())
  expect(members.isError).toBe(false)
  expect(management.channelsError).toBe(false)
  expect(management.syncing).toBe(false)
  api.createSyncRun.mockRejectedValue({ reason: 'HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE' })
  api.getLatestSyncRun.mockResolvedValue({ run })
  await act(async () => { expect(await management.sync('feishu')).toBe(true) })
  await waitFor(() => expect(management.syncing).toBe(true))
  expect(api.getLatestSyncRun).toHaveBeenCalledTimes(2)
  expect(api.createSyncRun).toHaveBeenCalledTimes(1)
  await act(async () => { expect(await management.sync('feishu')).toBe(false) })
  expect(api.createSyncRun).toHaveBeenCalledTimes(1)
})

test('a Lark-only deployment uses the selected Lark provider', async () => {
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_LARK', 'IM_PROVIDER_SLACK'] })
  api.listChannels.mockResolvedValue({ channels: [] })
  api.testChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await mount()
  await act(async () => {
    await management.testPlatform({
      provider: 'lark',
      appId: 'lark-app',
      secret: 'secret',
    })
  })
  expect(api.testChannel).toHaveBeenCalledWith({
    lark: {
      appId: 'lark-app',
      appSecret: 'secret',
    },
  })
})

test.each<{
  provider: PlatformSaveValues['provider'],
  summaryProvider: ApiIMChannel['provider'],
  config: ApiIMConfiguration,
  clearedFields: PlatformSaveValues['clearedFields'],
  credentials: ApiIMCredentials,
  updateMask: string[]
}>([
  {
    provider: 'feishu',
    summaryProvider: 'IM_PROVIDER_FEISHU',
    config: {
      feishu: {
        appId: 'app-1',
        hasVerificationToken: true,
        hasEncryptKey: true,
      },
    },
    clearedFields: ['verificationToken', 'encryptKey'],
    credentials: {
      feishu: {
        verificationToken: '',
        encryptKey: '',
      },
    },
    updateMask: ['feishu.verification_token', 'feishu.encrypt_key'],
  },
  {
    provider: 'lark',
    summaryProvider: 'IM_PROVIDER_LARK',
    config: {
      lark: {
        appId: 'app-1',
        hasVerificationToken: true,
        hasEncryptKey: true,
      },
    },
    clearedFields: ['verificationToken'],
    credentials: { lark: { verificationToken: '' } },
    updateMask: ['lark.verification_token'],
  },
  {
    provider: 'slack',
    summaryProvider: 'IM_PROVIDER_SLACK',
    config: {
      slack: {
        clientId: 'app-1',
        hasAppToken: true,
      },
    },
    clearedFields: ['appToken'],
    credentials: { slack: { appToken: '' } },
    updateMask: ['slack.app_token'],
  },
])('$provider tests and saves only the explicitly cleared optional secrets', async ({ provider, summaryProvider, config, clearedFields, credentials, updateMask }) => {
  const summary = {
    ...channel,
    provider: summaryProvider,
  }
  api.getChannel.mockResolvedValue({
    summary,
    credentials: config,
  })
  api.updateChannel.mockResolvedValue(summary)
  api.testSavedChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await mount()
  const values: PlatformSaveValues = {
    provider,
    appId: 'app-1',
    channelId: channel.id,
    configVersion: channel.configVersion,
    clearedFields,
  }
  await act(async () => {
    expect(await management.testPlatform(values)).toMatchObject({ connected: true })
    expect(await management.savePlatform(values)).toMatchObject({ channelId: channel.id })
  })
  const expected = {
    expectedConfigVersion: channel.configVersion,
    credentials,
    updateMask,
  }
  expect(api.testSavedChannel).toHaveBeenCalledWith(channel.id, expected)
  expect(api.updateChannel).toHaveBeenCalledWith(channel.id, expected)
  expect(api.testChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).not.toHaveBeenCalled()
})

const slackChannel: ApiIMChannel = {
  ...channel,
  provider: 'IM_PROVIDER_SLACK',
  displayIdentifier: 'slack-client',
}
const dingTalkChannel: ApiIMChannel = {
  ...channel,
  provider: 'IM_PROVIDER_DING_TALK',
  displayIdentifier: 'ding-client',
}
const slackValues: PlatformSaveValues = {
  provider: 'slack',
  appId: 'slack-client',
  secret: 'slack-private-secret',
  signingSecret: 'signing-private-secret',
  botToken: 'xoxb-demo-token',
  appToken: 'xapp-demo-token',
}
const dingTalkValues: PlatformSaveValues = {
  provider: 'dingtalk',
  appId: 'ding-client',
  corpId: 'ding-corp',
  secret: 'ding-private-secret',
}
const slackCredentials: ApiIMCredentials = {
  slack: {
    clientId: slackValues.appId,
    clientSecret: slackValues.secret,
    signingSecret: slackValues.signingSecret,
    botToken: slackValues.botToken,
    appToken: slackValues.appToken,
  },
}
const dingTalkCredentials: ApiIMCredentials = {
  dingTalk: {
    clientId: dingTalkValues.appId,
    clientSecret: dingTalkValues.secret,
    corpId: dingTalkValues.corpId,
  },
}

function mockConfiguredChannel(summary: ApiIMChannel, credentials: ApiIMConfiguration) {
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_FEISHU', 'IM_PROVIDER_SLACK', 'IM_PROVIDER_DING_TALK'] })
  api.listChannels.mockResolvedValue({ channels: [summary] })
  api.getChannel.mockResolvedValue({
    summary,
    credentials,
  })
}

const fullProviderCases: {
  values: PlatformSaveValues,
  credentials: ApiIMCredentials,
  summary: ApiIMChannel,
  config: ApiIMConfiguration
  secretCredentials: ApiIMCredentials
  secretMask: string
}[] = [
  {
    values: {
      provider: 'feishu',
      appId: 'app-1',
      secret: 'feishu-secret',
    },
    credentials: {
      feishu: {
        appId: 'app-1',
        appSecret: 'feishu-secret',
      },
    },
    summary: channel,
    config: { feishu: { appId: 'app-1' } },
    secretCredentials: { feishu: { appSecret: 'only-new-secret' } },
    secretMask: 'feishu.app_secret',
  },
  {
    values: slackValues,
    credentials: slackCredentials,
    summary: slackChannel,
    secretCredentials: { slack: { clientSecret: 'only-new-secret' } },
    secretMask: 'slack.client_secret',
    config: {
      slack: {
        clientId: 'slack-client',
        hasAppToken: true,
      },
    },
  },
  {
    values: dingTalkValues,
    credentials: dingTalkCredentials,
    summary: dingTalkChannel,
    secretCredentials: { dingTalk: { clientSecret: 'only-new-secret' } },
    secretMask: 'ding_talk.client_secret',
    config: {
      dingTalk: {
        clientId: 'ding-client',
        corpId: 'ding-corp',
      },
    },
  },
  {
    values: {
      provider: 'lark',
      appId: 'lark-app',
      secret: 'lark-secret',
    },
    credentials: {
      lark: {
        appId: 'lark-app',
        appSecret: 'lark-secret',
      },
    },
    summary: {
      ...channel,
      provider: 'IM_PROVIDER_LARK',
      displayIdentifier: 'lark-app',
    },
    config: { lark: { appId: 'lark-app' } },
    secretCredentials: { lark: { appSecret: 'only-new-secret' } },
    secretMask: 'lark.app_secret',
  },
  {
    values: {
      provider: 'ms_teams',
      appId: '11111111-1111-4111-8111-111111111111',
      tenantId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      secret: 'teams-secret',
    },
    credentials: {
      msTeams: {
        clientId: '11111111-1111-4111-8111-111111111111',
        tenantId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        clientSecret: 'teams-secret',
      },
    },
    summary: {
      ...channel,
      provider: 'IM_PROVIDER_MS_TEAMS',
      displayIdentifier: '11111111-1111-4111-8111-111111111111',
    },
    config: {
      msTeams: {
        clientId: '11111111-1111-4111-8111-111111111111',
        tenantId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      },
    },
    secretCredentials: { msTeams: { clientSecret: 'only-new-secret' } },
    secretMask: 'ms_teams.client_secret',
  },
  {
    values: {
      provider: 'we_com',
      appId: '100001',
      corpId: 'wecom-corp',
      secret: 'wecom-secret',
    },
    credentials: {
      weCom: {
        agentId: '100001',
        corpId: 'wecom-corp',
        secret: 'wecom-secret',
      },
    },
    summary: {
      ...channel,
      provider: 'IM_PROVIDER_WE_COM',
      displayIdentifier: '100001',
    },
    config: {
      weCom: {
        agentId: '100001',
        corpId: 'wecom-corp',
      },
    },
    secretCredentials: { weCom: { secret: 'only-new-secret' } },
    secretMask: 'we_com.secret',
  },
]

test.each(fullProviderCases)('creates $values.provider with all its required provider credentials', async ({ values, credentials, summary }) => {
  api.listProviders.mockResolvedValue({ providers: [summary.provider] })
  api.listChannels.mockResolvedValue({ channels: [] })
  api.createChannel.mockResolvedValue(summary)
  api.testChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  const client = await mount()
  await act(async () => {
    expect(await management.testPlatform(values)).toEqual({
      connected: true,
      description: undefined,
    })
    expect(await management.savePlatform(values)).toMatchObject({
      channelId: summary.id,
      configVersion: summary.configVersion,
    })
  })
  expect(api.testChannel).toHaveBeenCalledWith(credentials)
  expect(api.createChannel).toHaveBeenCalledWith(credentials)
  expect(api.updateChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(JSON.stringify(client.getQueryCache().getAll().map(query => query.state.data))).not.toContain(values.secret)
})

test.each(fullProviderCases)('$values.provider connection failures do not save configuration or start synchronization', async ({ values, summary, config }) => {
  mockConfiguredChannel(summary, config)
  api.testSavedChannel.mockResolvedValue({
    status: 'IM_CONNECTION_TEST_STATUS_INVALID_CREDENTIALS',
    statusDescription: 'Invalid application secret',
  })
  await mount()
  await act(async () => {
    expect(await management.testPlatform({
      ...values,
      channelId: summary.id,
      configVersion: summary.configVersion,
    })).toEqual({
      connected: false,
      description: 'Invalid application secret',
    })
  })
  expect(api.updateChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.createChannel).not.toHaveBeenCalled()
  expect(api.createSyncRun).not.toHaveBeenCalled()
})

test.each(fullProviderCases)('$values.provider replacement and draft tests require fresh complete credentials', async ({ values, summary, config }) => {
  mockConfiguredChannel(summary, config)
  await mount()
  const original = management.platforms
  const draft: PlatformSaveValues = {
    ...values,
    secret: undefined,
    channelId: summary.id,
    configVersion: summary.configVersion,
    replace: true,
  }
  await act(async () => {
    expect(await management.testPlatform(draft)).toMatchObject({ connected: false })
    await expect(management.savePlatform(draft)).rejects.toThrow('platform.dialog.completeCredentials')
  })
  expect(api.testChannel).not.toHaveBeenCalled()
  expect(api.testSavedChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.updateChannel).not.toHaveBeenCalled()
  expect(management.platforms).toEqual(original)
})

const applicationUpdates: Record<PlatformSaveValues['provider'], {
  appId: string,
  credentials: ApiIMCredentials,
  updateMask: string[]
}> = {
  feishu: {
    appId: 'new-app',
    credentials: { feishu: { appId: 'new-app' } },
    updateMask: ['feishu.app_id'],
  },
  lark: {
    appId: 'new-app',
    credentials: { lark: { appId: 'new-app' } },
    updateMask: ['lark.app_id'],
  },
  slack: {
    appId: 'new-client',
    credentials: { slack: { clientId: 'new-client' } },
    updateMask: ['slack.client_id'],
  },
  dingtalk: {
    appId: 'new-client',
    credentials: { dingTalk: { clientId: 'new-client' } },
    updateMask: ['ding_talk.client_id'],
  },
  ms_teams: {
    appId: '33333333-3333-4333-8333-333333333333',
    credentials: { msTeams: { clientId: '33333333-3333-4333-8333-333333333333' } },
    updateMask: ['ms_teams.client_id'],
  },
  we_com: {
    appId: '100002',
    credentials: { weCom: { agentId: '100002' } },
    updateMask: ['we_com.agent_id'],
  },
}

test.each(fullProviderCases)('same-tenant $values.provider application changes use saved tests and PATCH, preserving bindings', async ({ values, summary, config }) => {
  mockConfiguredChannel(summary, config)
  const bindings = [{
    id: 'existing-binding',
    provider: summary.provider,
  }]
  listMembers.mockResolvedValue(membersReply(bindings))
  api.testSavedChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  api.updateChannel.mockResolvedValue({
    ...summary,
    configVersion: 'revision-2',
  })
  await mount()
  const { appId, credentials, updateMask } = applicationUpdates[values.provider]
  const draft: PlatformSaveValues = {
    provider: values.provider,
    appId,
    corpId: values.corpId,
    tenantId: values.tenantId,
    channelId: summary.id,
    configVersion: summary.configVersion,
  }
  await act(async () => {
    expect(await management.testPlatform(draft)).toMatchObject({ connected: true })
    expect(await management.savePlatform(draft)).toMatchObject({
      channelId: summary.id,
      configVersion: 'revision-2',
    })
  })
  const expected = {
    expectedConfigVersion: summary.configVersion,
    credentials,
    updateMask,
  }
  expect(api.testSavedChannel).toHaveBeenCalledWith(summary.id, expected)
  expect(api.updateChannel).toHaveBeenCalledWith(summary.id, expected)
  expect(api.testChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(members.data.imContactsByAccountId?.[accountId]?.imBindings).toEqual(bindings)
})

test.each(fullProviderCases)('testing and editing the $values.provider secret preserves saved credentials and bindings', async ({ values, summary, config, secretCredentials, secretMask }) => {
  mockConfiguredChannel(summary, config)
  listMembers.mockResolvedValue(membersReply([{
    id: 'existing-binding',
    provider: summary.provider,
  }]))
  api.updateChannel.mockResolvedValue({
    ...summary,
    configVersion: 'revision-2',
  })
  api.testSavedChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await mount()
  const snapshot: PlatformSaveValues = {
    provider: values.provider,
    channelId: summary.id,
    configVersion: summary.configVersion,
    appId: values.appId,
    corpId: values.corpId,
    tenantId: values.tenantId,
  }
  await act(async () => {
    expect(await management.testPlatform(snapshot)).toMatchObject({ connected: true })
    expect(await management.testPlatform({
      ...snapshot,
      secret: 'only-new-secret',
    })).toMatchObject({ connected: true })
  })
  expect(api.testSavedChannel).toHaveBeenNthCalledWith(1, summary.id, { expectedConfigVersion: summary.configVersion })
  expect(api.testSavedChannel).toHaveBeenNthCalledWith(2, summary.id, {
    expectedConfigVersion: summary.configVersion,
    credentials: secretCredentials,
    updateMask: [secretMask],
  })
  await act(async () => {
    expect(await management.savePlatform({
      provider: values.provider,
      channelId: summary.id,
      configVersion: summary.configVersion,
      appId: values.appId,
      corpId: values.corpId,
      tenantId: values.tenantId,
      secret: 'only-new-secret',
      signingSecret: '',
      botToken: '',
      appToken: '',
    })).toMatchObject({
      channelId: summary.id,
      configVersion: 'revision-2',
    })
  })
  expect(api.updateChannel).toHaveBeenCalledWith(summary.id, {
    expectedConfigVersion: summary.configVersion,
    credentials: secretCredentials,
    updateMask: [secretMask],
  })
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.createChannel).not.toHaveBeenCalled()
  expect(api.testChannel).not.toHaveBeenCalled()
  expect(members.data.imContactsByAccountId?.[accountId]?.imBindings).toHaveLength(1)
  expect(members.data.imContactsByAccountId?.[accountId]?.imBindings?.[0]).toMatchObject({ provider: summary.provider })
  expect(management.platforms.find(platform => platform.enabled)?.channelId).toBe(summary.id)
})

test.each<{
  change: string,
  patch: boolean,
  summary: ApiIMChannel,
  config: ApiIMConfiguration,
  values: PlatformSaveValues
}>([
  {
    change: 'provider',
    patch: false,
    summary: channel,
    config: { feishu: { appId: 'app-1' } },
    values: slackValues,
  },
  {
    change: 'Teams tenant ID',
    patch: true,
    summary: {
      ...channel,
      provider: 'IM_PROVIDER_MS_TEAMS',
    },
    config: {
      msTeams: {
        clientId: 'client',
        tenantId: 'old-tenant',
      },
    },
    values: {
      provider: 'ms_teams',
      appId: 'client',
      tenantId: 'new-tenant',
      secret: 'secret',
    },
  },
  {
    change: 'WeCom corporation ID',
    patch: true,
    summary: {
      ...channel,
      provider: 'IM_PROVIDER_WE_COM',
    },
    config: {
      weCom: {
        agentId: 'agent',
        corpId: 'old-corp',
      },
    },
    values: {
      provider: 'we_com',
      appId: 'agent',
      corpId: 'new-corp',
      secret: 'secret',
    },
  },
  {
    change: 'client ID',
    patch: true,
    summary: slackChannel,
    config: { slack: { clientId: 'slack-client' } },
    values: {
      ...slackValues,
      appId: 'different-client',
    },
  },
  {
    change: 'corporation ID',
    patch: true,
    summary: dingTalkChannel,
    config: {
      dingTalk: {
        clientId: 'ding-client',
        corpId: 'ding-corp',
      },
    },
    values: {
      ...dingTalkValues,
      corpId: 'different-corp',
    },
  },
])('changing the $change requires confirmation before replacing the channel', async ({ summary, config, values, patch }) => {
  mockConfiguredChannel(summary, config)
  api.updateChannel.mockRejectedValue({ reason: 'HUMAN_INPUT_REPLACEMENT_REQUIRED' })
  const client = await mount()
  const before = client.getQueryData([...queryScope, 'channels'])
  await act(async () => {
    expect(await management.savePlatform({
      ...values,
      channelId: summary.id,
      configVersion: summary.configVersion,
    })).toBe('replacement-required')
  })
  expect(api.createChannel).not.toHaveBeenCalled()
  expect(api.updateChannel).toHaveBeenCalledTimes(patch ? 1 : 0)
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.deleteChannel).not.toHaveBeenCalled()
  expect(client.getQueryData([...queryScope, 'channels'])).toBe(before)
})

test('backend replacement-required is returned to the form without replacing automatically', async () => {
  api.updateChannel.mockRejectedValue({ reason: 'HUMAN_INPUT_REPLACEMENT_REQUIRED' })
  const client = await mount()
  const before = client.getQueryData([...queryScope, 'channels'])
  await act(async () => {
    expect(await management.savePlatform({
      provider: 'feishu',
      channelId: channel.id,
      configVersion: channel.configVersion,
      appId: 'app-1',
      secret: 'new-secret',
    })).toBe('replacement-required')
  })
  expect(api.updateChannel).toHaveBeenCalledTimes(1)
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(client.getQueryData([...queryScope, 'channels'])).toBe(before)
})

test('a failed confirmed replacement preserves contact, identity, channel and report caches', async () => {
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_FEISHU', 'IM_PROVIDER_SLACK'] })
  api.replaceChannel.mockRejectedValue(new Error('Replacement unavailable'))
  const client = await mount()
  const oldSyncKey = [...queryScope, 'sync', channel.id, channel.configVersion]
  await waitFor(() => expect(client.getQueryData(oldSyncKey)).toBeNull())
  await act(async () => {
    await management.getContact(contact.id)
    await client.fetchInfiniteQuery(identityDirectoryOptions(queryScope, {
      channelId: channel.id,
      configVersion: channel.configVersion,
    }, ''))
    client.setQueryData([...queryScope, 'report', 'run-1'], { id: 'old-report' })
  })
  const before = client.getQueryCache().getAll().map(query => ({
    key: query.queryKey,
    data: query.state.data,
  }))
  const memberReads = listMembers.mock.calls.length
  await act(async () => {
    await expect(management.savePlatform({
      ...slackValues,
      channelId: channel.id,
      configVersion: channel.configVersion,
      replace: true,
    })).rejects.toThrow()
  })
  expect(api.replaceChannel).toHaveBeenCalledWith(channel.id, {
    expectedConfigVersion: channel.configVersion,
    credentials: slackCredentials,
  })
  for (const cached of before)
    expect(client.getQueryData(cached.key)).toBe(cached.data)
  expect(listMembers).toHaveBeenCalledTimes(memberReads)
  expect(api.deleteChannel).not.toHaveBeenCalled()
})

test.each(fullProviderCases)('a confirmed $values.provider replacement sends complete credentials and clears old channel caches', async ({ values, credentials, summary, config }) => {
  const source = values.provider === 'feishu' ? slackChannel : channel
  mockConfiguredChannel(source, values.provider === 'feishu' ? { slack: { clientId: 'slack-client' } } : { feishu: { appId: 'app-1' } })
  const oldDirectory = identityDirectoryOptions(queryScope, {
    channelId: source.id,
    configVersion: source.configVersion,
  }, '')
  const client = await mount()
  const oldSyncKey = [...queryScope, 'sync', source.id, source.configVersion]
  await waitFor(() => expect(client.getQueryData(oldSyncKey)).toBeNull())
  await act(async () => {
    await management.getContact(contact.id)
    await client.fetchInfiniteQuery(oldDirectory)
    client.setQueryData([...queryScope, 'report', 'run-1'], { id: 'old-report' })
  })
  const memberReads = listMembers.mock.calls.length
  const replacement: ApiIMChannel = {
    ...summary,
    id: 'replacement-channel',
    configVersion: 'replacement-revision',
  }
  api.replaceChannel.mockImplementation(async () => {
    mockConfiguredChannel(replacement, config)
    listMembers.mockResolvedValue(membersReply([], 'Refreshed member'))
    return replacement
  })
  api.testChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  const draft: PlatformSaveValues = {
    ...values,
    channelId: source.id,
    configVersion: source.configVersion,
  }
  await act(async () => {
    expect(await management.savePlatform(draft)).toBe('replacement-required')
    expect(await management.testPlatform(draft)).toMatchObject({ connected: true })
  })
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.testChannel).toHaveBeenCalledWith(credentials)
  expect(api.testSavedChannel).not.toHaveBeenCalled()
  await act(async () => {
    expect(await management.savePlatform({
      ...draft,
      replace: true,
    })).toMatchObject({
      channelId: replacement.id,
      configVersion: replacement.configVersion,
    })
  })
  expect(api.replaceChannel).toHaveBeenCalledWith(source.id, {
    expectedConfigVersion: source.configVersion,
    credentials,
  })
  expect(api.createChannel).not.toHaveBeenCalled()
  expect(api.updateChannel).not.toHaveBeenCalled()
  expect(api.deleteChannel).not.toHaveBeenCalled()
  await waitFor(() => expect(management.platforms.find(platform => platform.enabled)?.channelId).toBe(replacement.id))
  expect(members.data.data?.[0].account?.name).toBe('Refreshed member')
  expect(members.data.imContactsByAccountId?.[accountId]?.imBindings).toEqual([])
  expect(listMembers.mock.calls.length).toBeGreaterThan(memberReads)
  expect(client.getQueryData([...queryScope, 'contact', contact.id])).toBeUndefined()
  expect(client.getQueryData(oldDirectory.queryKey)).toBeUndefined()
  expect(client.getQueryData([...queryScope, 'report', 'run-1'])).toBeUndefined()
  expect(client.getQueryData(oldSyncKey)).toBeUndefined()
  expect(JSON.stringify(client.getQueryCache().getAll().map(query => query.state.data))).not.toContain(values.secret)
})

test.each([
  {
    channelId: 'replaced-old-channel',
    configVersion: channel.configVersion,
  },
  {
    channelId: channel.id,
    configVersion: 'stale-revision',
  },
])('stale replacement snapshot $channelId/$configVersion never sends a write', async (snapshot) => {
  await mount()
  await act(async () => {
    await expect(management.savePlatform({
      ...slackValues,
      ...snapshot,
      replace: true,
    })).rejects.toThrow()
    expect(await management.testPlatform({
      ...slackValues,
      ...snapshot,
      replace: true,
    })).toMatchObject({ connected: false })
  })
  expect(api.replaceChannel).not.toHaveBeenCalled()
  expect(api.updateChannel).not.toHaveBeenCalled()
  expect(api.createChannel).not.toHaveBeenCalled()
  expect(api.testChannel).not.toHaveBeenCalled()
  expect(api.testSavedChannel).not.toHaveBeenCalled()
})

test('cross-provider replacement uses Lark credentials when Feishu is also available', async () => {
  mockConfiguredChannel(slackChannel, { slack: { clientId: 'slack-client' } })
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_SLACK', 'IM_PROVIDER_FEISHU', 'IM_PROVIDER_LARK'] })
  const larkChannel: ApiIMChannel = {
    ...channel,
    id: 'new-lark-channel',
    provider: 'IM_PROVIDER_LARK',
  }
  api.replaceChannel.mockResolvedValue(larkChannel)
  api.testChannel.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await mount()
  const values: PlatformSaveValues = {
    provider: 'lark',
    appId: 'lark-app',
    secret: 'lark-private-secret',
    channelId: slackChannel.id,
    configVersion: slackChannel.configVersion,
  }
  await act(async () => {
    expect(await management.savePlatform(values)).toBe('replacement-required')
    expect(await management.testPlatform(values)).toMatchObject({ connected: true })
    expect(await management.savePlatform({
      ...values,
      replace: true,
    })).toMatchObject({ channelId: larkChannel.id })
  })
  const credentials = {
    lark: {
      appId: 'lark-app',
      appSecret: 'lark-private-secret',
    },
  }
  expect(api.testChannel).toHaveBeenCalledWith(credentials)
  expect(api.testSavedChannel).not.toHaveBeenCalled()
  expect(api.replaceChannel).toHaveBeenCalledWith(slackChannel.id, {
    expectedConfigVersion: slackChannel.configVersion,
    credentials,
  })
})

test('a late old-channel sync POST cannot restore cleared caches or clear a newer sync busy state', async () => {
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_FEISHU', 'IM_PROVIDER_SLACK'] })
  let resolveSync!: (value: { run: ApiIMSyncRun }) => void
  const delayedSync = new Promise<{ run: ApiIMSyncRun }>((resolve) => { resolveSync = resolve })
  api.createSyncRun.mockReturnValue(delayedSync)
  const client = await mount()
  const oldSyncKey = [...queryScope, 'sync', channel.id, channel.configVersion]
  await waitFor(() => expect(client.getQueryData(oldSyncKey)).toBeNull())
  let pendingSync = Promise.resolve(false)
  await act(async () => { pendingSync = management.sync('feishu') })
  expect(api.createSyncRun).toHaveBeenCalledTimes(1)
  expect(management.syncing).toBe(true)

  const replacement: ApiIMChannel = {
    ...slackChannel,
    id: 'replacement-channel',
    configVersion: 'replacement-revision',
  }
  api.replaceChannel.mockImplementation(async () => {
    mockConfiguredChannel(replacement, { slack: { clientId: 'slack-client' } })
    return replacement
  })
  await act(async () => {
    expect(await management.savePlatform({
      ...slackValues,
      channelId: channel.id,
      configVersion: channel.configVersion,
      replace: true,
    })).toMatchObject({ channelId: replacement.id })
  })
  await waitFor(() => {
    expect(management.platforms.find(platform => platform.enabled)?.channelId).toBe(replacement.id)
    expect(client.getQueryData([...queryScope, 'sync', replacement.id, replacement.configVersion])).toBeNull()
  })
  expect(client.getQueryData(oldSyncKey)).toBeUndefined()
  expect(management.syncing).toBe(false)
  const readsAfterReplacement = {
    members: listMembers.mock.calls.length,
    channels: api.listChannels.mock.calls.length,
    latest: api.getLatestSyncRun.mock.calls.length,
  }

  let resolveNewSync!: (value: { run: ApiIMSyncRun }) => void
  const delayedNewSync = new Promise<{ run: ApiIMSyncRun }>((resolve) => { resolveNewSync = resolve })
  api.createSyncRun.mockReturnValueOnce(delayedNewSync)
  let pendingNewSync = Promise.resolve(false)
  await act(async () => { pendingNewSync = management.sync('slack') })
  expect(api.createSyncRun).toHaveBeenCalledTimes(2)
  expect(management.syncing).toBe(true)

  await act(async () => {
    resolveSync({ run })
    expect(await pendingSync).toBe(false)
  })
  expect(client.getQueryData(oldSyncKey)).toBeUndefined()
  expect(management.platforms.find(platform => platform.enabled)?.channelId).toBe(replacement.id)
  expect(management.syncing).toBe(true)
  expect(listMembers).toHaveBeenCalledTimes(readsAfterReplacement.members)
  expect(api.listChannels).toHaveBeenCalledTimes(readsAfterReplacement.channels)
  expect(api.getLatestSyncRun).toHaveBeenCalledTimes(readsAfterReplacement.latest)

  const newRun: ApiIMSyncRun = {
    ...run,
    id: 'new-channel-run',
    channelId: replacement.id,
    provider: replacement.provider,
    channelConfigVersion: '2',
  }
  await act(async () => {
    resolveNewSync({ run: newRun })
    expect(await pendingNewSync).toBe(true)
  })
  expect(client.getQueryData([...queryScope, 'sync', replacement.id, replacement.configVersion])).toEqual(newRun)
  expect(client.getQueryData(oldSyncKey)).toBeUndefined()
  expect(management.syncing).toBe(true)
  expect(toast.success).not.toHaveBeenCalled()
  expect(toast.error).not.toHaveBeenCalled()
})
