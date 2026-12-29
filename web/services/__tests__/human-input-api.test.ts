import { request } from '../base'
import type { ApiIMCredentials, IMProvider } from '../human-input-api'
import { humanInputApi } from '../human-input-api'

jest.mock('../base', () => ({ request: jest.fn() }))

const mockedRequest = jest.mocked(request)

beforeEach(() => {
  mockedRequest.mockReset()
})

test('encodes IM identity searches and keeps the API page and count', async () => {
  mockedRequest.mockResolvedValue({
    data: [{
      id: 'identity-1',
      provider: 'IM_PROVIDER_SLACK',
      providerUserId: 'slack-user',
      displayName: 'Devon',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
      email: 'devon@example.com',
    }],
    page: 2,
    limit: 10,
    total: 23,
  })
  const result = await humanInputApi.listIdentities({
    keyword: '李 & a+b@example.com',
    page: 2,
    limit: 10,
  })
  const [options] = mockedRequest.mock.calls[0]
  const url = new URL(options.path, 'https://example.test')
  expect(url.pathname).toBe('/v1/dashboard/api/integrations/im/identities')
  expect(url.searchParams.get('keyword')).toBe('李 & a+b@example.com')
  expect(url.searchParams.get('page')).toBe('2')
  expect(url.searchParams.get('limit')).toBe('10')
  expect(result).toEqual({
    data: [{
      id: 'identity-1',
      provider: 'IM_PROVIDER_SLACK',
      providerUserId: 'slack-user',
      displayName: 'Devon',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
      email: 'devon@example.com',
    }],
    page: 2,
    limit: 10,
    total: 23,
  })
})

test('normalizes omitted protobuf default collections without inventing records', async () => {
  mockedRequest.mockResolvedValue({})
  await expect(humanInputApi.listIdentities({
    page: 0,
    limit: 0,
  })).resolves.toEqual({
    data: [],
    page: 1,
    limit: 20,
    total: 0,
  })
  await expect(humanInputApi.listChannels()).resolves.toEqual({ channels: [] })
  await expect(humanInputApi.listProviders()).resolves.toEqual({ providers: [] })
})

test('binding PUT submits the internal identity ID and encodes the contact path', async () => {
  mockedRequest.mockResolvedValue({ contact: { id: 'contact/1' } })
  await humanInputApi.setBinding('contact/1', 'internal-identity-42')
  expect(mockedRequest).toHaveBeenCalledWith({
    path: '/v1/dashboard/api/integrations/im/contacts/contact%2F1/bindings',
    method: 'PUT',
    body: JSON.stringify({
      contactId: 'contact/1',
      identityId: 'internal-identity-42',
    }),
  }, {
    service: 'EnterpriseContact',
    method: 'SetContactIMBinding',
  }, undefined)
})

test('masked updates preserve the opaque revision and serialize FieldMask as ProtoJSON', async () => {
  mockedRequest.mockResolvedValue({ id: 'channel' })
  await humanInputApi.updateChannel('channel', {
    expectedConfigVersion: 'revision:001/opaque==',
    credentials: { feishu: { verificationToken: '' } },
    updateMask: ['feishu.verification_token'],
  })
  expect(mockedRequest.mock.calls[0][0]).toEqual({
    path: '/v1/dashboard/api/integrations/im/channels/channel',
    method: 'PATCH',
    body: JSON.stringify({
      channelId: 'channel',
      expectedConfigVersion: 'revision:001/opaque==',
      credentials: { feishu: { verificationToken: '' } },
      updateMask: 'feishu.verificationToken',
    }),
  })
})

test('delete passes the revision in the query and does not send a DELETE body', async () => {
  mockedRequest.mockResolvedValue({ channelId: 'channel' })
  await humanInputApi.deleteChannel('channel', 'v/1+2=')
  const [options] = mockedRequest.mock.calls[0]
  const url = new URL(options.path, 'https://example.test')
  expect(url.searchParams.get('expectedConfigVersion')).toBe('v/1+2=')
  expect(options.method).toBe('DELETE')
  expect(options.body).toBeNull()
})

test('testing saved credentials omits both credentials and mask', async () => {
  const failure = {
    status: 'IM_CONNECTION_TEST_STATUS_INVALID_CREDENTIALS',
    statusDescription: 'Invalid application secret',
  }
  mockedRequest.mockResolvedValue(failure)
  // A 200 response is not automatically a successful connection test.
  await expect(humanInputApi.testSavedChannel('channel', { expectedConfigVersion: 'v1' })).resolves.toEqual(failure)
  expect(mockedRequest.mock.calls[0][0].body).toBe(JSON.stringify({
    channelId: 'channel',
    expectedConfigVersion: 'v1',
  }))
})

test('does not retry or substitute a revision after a configuration conflict', async () => {
  const error = {
    code: 409,
    reason: 'HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED',
    message: 'Reload the saved configuration',
  }
  mockedRequest.mockRejectedValue(error)
  await expect(humanInputApi.updateChannel('channel', {
    expectedConfigVersion: 'stale-v1',
    credentials: { feishu: { appSecret: 'new-secret' } },
    updateMask: ['feishu.app_secret'],
  })).rejects.toBe(error)
  expect(mockedRequest).toHaveBeenCalledTimes(1)
})

test('fetches a specific sync result bucket without assuming every row has a contact', async () => {
  const result = {
    data: [{
      id: 'failed-entry',
      failed: { reason: 'Directory entry unavailable' },
    }],
    page: 1,
    limit: 100,
    total: 1,
  }
  mockedRequest.mockResolvedValue(result)
  await expect(humanInputApi.getLatestSyncResults({
    result: 'IM_SYNC_RESULT_TYPE_FAILED',
    page: 1,
    limit: 100,
  })).resolves.toEqual(result)
  const url = new URL(mockedRequest.mock.calls[0][0].path, 'https://example.test')
  expect(url.pathname).toBe('/v1/dashboard/api/integrations/im/sync-runs/latest/records')
  expect(url.searchParams.get('result')).toBe('IM_SYNC_RESULT_TYPE_FAILED')
})

test('only suppresses expected no-run errors for the latest-run read', async () => {
  const error = { reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND' }
  mockedRequest.mockRejectedValue(error)
  await expect(humanInputApi.getLatestSyncRun()).rejects.toBe(error)
  expect(mockedRequest.mock.calls[0][2]).toEqual({
    silentErrorReasons: ['HUMAN_INPUT_CHANNEL_NOT_CONFIGURED', 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND'],
  })
})

// The generated clients are real in this suite: only the shared HTTP request is
// mocked. This catches route/verb drift while preserving its auth transport.
test.each([
  {
    method: 'GetContact',
    service: 'EnterpriseContact',
    verb: 'GET',
    path: '/contacts/contact%2F1',
    invoke: () => humanInputApi.getContact('contact/1'),
    reply: { contact: { id: 'contact/1' } },
  },
  {
    method: 'ListIMIdentities',
    service: 'EnterpriseContact',
    verb: 'GET',
    path: '/identities',
    invoke: () => humanInputApi.listIdentities({
      page: 1,
      limit: 20,
    }),
    reply: {},
  },
  {
    method: 'DeleteContactIMBinding',
    service: 'EnterpriseContact',
    verb: 'DELETE',
    path: '/contacts/contact%2F1/bindings',
    invoke: () => humanInputApi.deleteBinding('contact/1'),
    reply: {},
  },
  {
    method: 'ListIMChannelProviders',
    service: 'EnterpriseIMChannel',
    verb: 'GET',
    path: '/channel-providers',
    invoke: () => humanInputApi.listProviders(),
    reply: {},
  },
  {
    method: 'ListIMChannels',
    service: 'EnterpriseIMChannel',
    verb: 'GET',
    path: '/channels',
    invoke: () => humanInputApi.listChannels(),
    reply: {},
  },
  {
    method: 'GetIMChannel',
    service: 'EnterpriseIMChannel',
    verb: 'GET',
    path: '/channels/channel%2F1',
    invoke: () => humanInputApi.getChannel('channel/1'),
    reply: {
      summary: { id: 'channel/1' },
      credentials: { feishu: { appId: 'app-1' } },
    },
  },
  {
    method: 'CreateIMChannel',
    service: 'EnterpriseIMChannel',
    verb: 'POST',
    path: '/channels',
    invoke: () => humanInputApi.createChannel({
      feishu: {
        appId: 'app-1',
        appSecret: 'secret',
      },
    }),
    reply: { id: 'channel' },
  },
  {
    method: 'TestIMChannel',
    service: 'EnterpriseIMChannel',
    verb: 'POST',
    path: '/channels:test',
    invoke: () => humanInputApi.testChannel({
      feishu: {
        appId: 'app-1',
        appSecret: 'secret',
      },
    }),
    reply: {},
  },
  {
    method: 'CreateIMSyncRun',
    service: 'EnterpriseIMSync',
    verb: 'POST',
    path: '/sync-runs',
    invoke: () => humanInputApi.createSyncRun(),
    reply: { run: { id: 'run' } },
  },
  {
    method: 'GetLatestIMSyncRun',
    service: 'EnterpriseIMSync',
    verb: 'GET',
    path: '/sync-runs/latest',
    invoke: () => humanInputApi.getLatestSyncRun(),
    reply: { run: { id: 'run' } },
  },
])('uses the official $method stub route and metadata', async ({ method, service, verb, path, invoke, reply }) => {
  mockedRequest.mockResolvedValue(reply)
  await invoke()
  const [options, meta, extra] = mockedRequest.mock.calls[0]
  expect(new URL(options.path, 'https://example.test').pathname).toBe(`/v1/dashboard/api/integrations/im${path}`)
  expect(options.method).toBe(verb)
  expect(meta).toEqual({
    service,
    method,
  })
  if (method !== 'GetLatestIMSyncRun')
    expect(extra).toBeUndefined()
})

test('encoded channel IDs remain raw in saved-test and PATCH bodies', async () => {
  const channelId = 'channel/1?x=#%中文'
  const values = {
    expectedConfigVersion: 'opaque/0001',
    credentials: {
      feishu: {
        appSecret: 'replacement',
        encryptKey: '',
      },
    },
    updateMask: ['feishu.app_secret', 'feishu.encrypt_key'],
  }
  mockedRequest.mockResolvedValue({ id: channelId })
  await humanInputApi.updateChannel(channelId, values)
  expect(mockedRequest.mock.calls[0][2]).toEqual({ silentErrorReasons: ['HUMAN_INPUT_REPLACEMENT_REQUIRED'] })
  mockedRequest.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await humanInputApi.testSavedChannel(channelId, values)
  for (const [index, suffix] of ['', ':test'].entries()) {
    const options = mockedRequest.mock.calls[index][0]
    expect(options.path).toBe(`/v1/dashboard/api/integrations/im/channels/${encodeURIComponent(channelId)}${suffix}`)
    expect(JSON.parse(String(options.body))).toEqual({
      channelId,
      expectedConfigVersion: values.expectedConfigVersion,
      credentials: values.credentials,
      updateMask: 'feishu.appSecret,feishu.encryptKey',
    })
  }
})

test('preserves int64 string revisions and the initiator from the server', async () => {
  const run = {
    id: 'run-1',
    status: 'IM_SYNC_RUN_STATUS_FAILED',
    provider: 'IM_PROVIDER_FEISHU',
    channelId: 'channel-1',
    channelConfigVersion: '9007199254740993',
    initiatorDisplayName: 'Oliver',
    errorMessage: 'Directory request timed out',
  }
  mockedRequest.mockResolvedValue({ run })
  await expect(humanInputApi.getLatestSyncRun()).resolves.toEqual({ run })
})

test('normalizes omitted scalar defaults and detail collections', async () => {
  mockedRequest.mockResolvedValue({ contact: { id: 'contact-1' } })
  await expect(humanInputApi.getContact('contact-1')).resolves.toEqual({
    contact: {
      id: 'contact-1',
      name: '',
      email: '',
    },
    imBindingDetails: [],
  })
  mockedRequest.mockResolvedValue({})
  await expect(humanInputApi.listIdentities({
    page: 1,
    limit: 100,
  })).resolves.toEqual({
    data: [],
    page: 1,
    limit: 100,
    total: 0,
  })
  await expect(humanInputApi.getLatestSyncResults({
    result: 'IM_SYNC_RESULT_TYPE_ADDED',
    page: 1,
    limit: 100,
  })).resolves.toEqual({
    data: [],
    page: 1,
    limit: 100,
    total: 0,
  })
  await expect(humanInputApi.getLatestSyncRun()).rejects.toThrow('Missing sync run')
})

test.each([
  {
    name: 'added contact email and directory identity',
    row: {
      id: 'added-1',
      added: {
        contact: {
          id: 'contact-1',
          name: 'Devon',
          email: 'devon@example.com',
        },
        entry: {
          providerUserId: 'provider-1',
          displayName: 'Devon IM',
          email: 'devon-im@example.com',
        },
      },
    },
  },
  {
    name: 'unmatched entry without a contact',
    row: {
      id: 'unmatched-1',
      notMatched: {
        entry: {
          providerUserId: 'provider-2',
          email: 'external@example.com',
        },
      },
    },
  },
  {
    name: 'unmatched result without an available directory entry',
    row: {
      id: 'unmatched-2',
      notMatched: {},
    },
  },
  {
    name: 'removed contact and historical identity',
    row: {
      id: 'removed-1',
      removed: {
        contact: {
          id: 'contact-2',
          name: 'Oliver',
          email: 'oliver@example.com',
        },
        lastKnownIdentity: {
          identityId: 'historical-identity-1',
          providerUserId: 'provider-3',
          displayName: 'Oliver IM',
          email: 'old-oliver@example.com',
        },
        reason: 'IM_SYNC_REMOVAL_REASON_NOT_PRESENT_IN_DIRECTORY',
      },
    },
  },
  {
    name: 'skipped contact without an available directory entry',
    row: {
      id: 'skipped-1',
      skipped: {
        contact: {
          id: 'contact-3',
          name: 'Jane',
          email: 'jane@example.com',
        },
      },
    },
  },
])('preserves $name in generated sync responses', async ({ row }) => {
  mockedRequest.mockResolvedValue({
    data: [row],
    page: 1,
    limit: 20,
    total: 1,
  })
  const response = await humanInputApi.getLatestSyncResults({
    result: 'IM_SYNC_RESULT_TYPE_ADDED',
    page: 1,
    limit: 20,
  })
  expect(response.data).toEqual([row])
})

const providerCases: {
  provider: IMProvider,
  credentials: ApiIMCredentials
  secretCredentials: ApiIMCredentials
  updateMask: string[]
  jsonMask: string
}[] = [
  {
    provider: 'IM_PROVIDER_FEISHU',
    secretCredentials: { feishu: { appSecret: 'new-secret' } },
    updateMask: ['feishu.app_secret'],
    jsonMask: 'feishu.appSecret',
    credentials: {
      feishu: {
        appId: 'demo-feishu',
        appSecret: 'demo-secret',
      },
    },
  },
  {
    provider: 'IM_PROVIDER_SLACK',
    secretCredentials: { slack: { clientSecret: 'new-secret' } },
    updateMask: ['slack.client_secret'],
    jsonMask: 'slack.clientSecret',
    credentials: {
      slack: {
        clientId: 'demo-slack',
        clientSecret: 'demo-secret',
        signingSecret: 'demo-signing',
        botToken: 'xoxb-demo',
        appToken: 'xapp-demo',
      },
    },
  },
  {
    provider: 'IM_PROVIDER_DING_TALK',
    secretCredentials: { dingTalk: { clientSecret: 'new-secret' } },
    updateMask: ['ding_talk.client_secret'],
    jsonMask: 'dingTalk.clientSecret',
    credentials: {
      dingTalk: {
        corpId: 'demo-corp',
        clientId: 'demo-dingtalk',
        clientSecret: 'demo-secret',
      },
    },
  },
  {
    provider: 'IM_PROVIDER_LARK',
    credentials: {
      lark: {
        appId: 'lark-app',
        appSecret: 'secret',
        verificationToken: 'token',
        encryptKey: 'key',
      },
    },
    secretCredentials: { lark: { appSecret: 'new-secret' } },
    updateMask: ['lark.app_secret'],
    jsonMask: 'lark.appSecret',
  },
  {
    provider: 'IM_PROVIDER_MS_TEAMS',
    credentials: {
      msTeams: {
        tenantId: '11111111-1111-4111-8111-111111111111',
        clientId: '22222222-2222-4222-8222-222222222222',
        clientSecret: 'secret',
      },
    },
    secretCredentials: { msTeams: { clientSecret: 'new-secret' } },
    updateMask: ['ms_teams.client_secret'],
    jsonMask: 'msTeams.clientSecret',
  },
  {
    provider: 'IM_PROVIDER_WE_COM',
    credentials: {
      weCom: {
        corpId: 'corp',
        agentId: '100001',
        secret: 'secret',
      },
    },
    secretCredentials: { weCom: { secret: 'new-secret' } },
    updateMask: ['we_com.secret'],
    jsonMask: 'weCom.secret',
  },
]

test.each(providerCases)('$provider creation and draft tests send complete credentials through the generated stubs', async ({ provider, credentials }) => {
  mockedRequest.mockResolvedValue({
    id: 'created-channel',
    provider,
  })
  await humanInputApi.createChannel(credentials)
  expect(mockedRequest.mock.calls[0][0]).toEqual({
    path: '/v1/dashboard/api/integrations/im/channels',
    method: 'POST',
    body: JSON.stringify({ credentials }),
  })
  const failure = {
    status: 'IM_CONNECTION_TEST_STATUS_CONNECTION_FAILURE',
    statusDescription: 'Provider unavailable',
  }
  mockedRequest.mockResolvedValue(failure)
  await expect(humanInputApi.testChannel(credentials)).resolves.toEqual(failure)
  expect(mockedRequest.mock.calls[1][0]).toEqual({
    path: '/v1/dashboard/api/integrations/im/channels:test',
    method: 'POST',
    body: JSON.stringify({ credentials }),
  })
})

test.each(providerCases)('$provider saved tests and PATCH preserve revisions and use the provider field mask', async ({ secretCredentials, updateMask, jsonMask }) => {
  const channelId = 'channel/1'
  const expectedConfigVersion = 'opaque:0001/revision=='
  mockedRequest.mockResolvedValue({ status: 'IM_CONNECTION_TEST_STATUS_CONNECTED' })
  await humanInputApi.testSavedChannel(channelId, { expectedConfigVersion })
  expect(mockedRequest.mock.calls[0][0]).toEqual({
    path: '/v1/dashboard/api/integrations/im/channels/channel%2F1:test',
    method: 'POST',
    body: JSON.stringify({
      channelId,
      expectedConfigVersion,
    }),
  })
  const edits = {
    expectedConfigVersion,
    credentials: secretCredentials,
    updateMask,
  }
  await humanInputApi.testSavedChannel(channelId, edits)
  mockedRequest.mockResolvedValue({ id: channelId })
  await humanInputApi.updateChannel(channelId, edits)
  for (const [index, method, suffix] of [[1, 'POST', ':test'], [2, 'PATCH', '']] as const) {
    expect(mockedRequest.mock.calls[index][0]).toEqual({
      path: `/v1/dashboard/api/integrations/im/channels/channel%2F1${suffix}`,
      method,
      body: JSON.stringify({
        channelId,
        expectedConfigVersion,
        credentials: secretCredentials,
        updateMask: jsonMask,
      }),
    })
  }
})

test.each(providerCases)('replaces a channel with complete $provider credentials through the generated stub', async ({ provider, credentials }) => {
  const channelId = 'old/channel?x=#%中文'
  const expectedConfigVersion = 'opaque:0001/revision=='
  mockedRequest.mockResolvedValue({
    id: 'new-channel',
    provider,
  })
  await expect(humanInputApi.replaceChannel(channelId, {
    expectedConfigVersion,
    credentials,
  })).resolves.toEqual({
    id: 'new-channel',
    provider,
    displayIdentifier: '',
    status: 'IM_CHANNEL_STATUS_UNSPECIFIED',
    configVersion: '',
  })
  expect(mockedRequest).toHaveBeenCalledTimes(1)
  expect(mockedRequest).toHaveBeenCalledWith({
    path: `/v1/dashboard/api/integrations/im/channels/${encodeURIComponent(channelId)}:replace`,
    method: 'POST',
    body: JSON.stringify({
      channelId,
      expectedConfigVersion,
      credentials,
    }),
  }, {
    service: 'EnterpriseIMChannel',
    method: 'ReplaceIMChannel',
  }, undefined)
})

test('replacement conflicts are propagated without a delete/create fallback or retry', async () => {
  const error = {
    code: 409,
    reason: 'HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED',
    message: 'Reload the saved configuration',
  }
  mockedRequest.mockRejectedValue(error)
  await expect(humanInputApi.replaceChannel('old-channel', {
    expectedConfigVersion: 'stale-revision',
    credentials: {
      dingTalk: {
        corpId: 'demo-corp',
        clientId: 'demo-app',
        clientSecret: 'demo-secret',
      },
    },
  })).rejects.toBe(error)
  expect(mockedRequest).toHaveBeenCalledTimes(1)
})
