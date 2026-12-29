import type { ApiContact, ApiIMChannelDetail, ApiIMSyncResult, ApiIMSyncRun, ApiPage } from '@/services/human-input-api'
import { buildFeishuCredentials, mapContactDetail, mapIdentity, mapPlatforms, mapSyncReport, readAllPages, toUiProvider } from '../im-api-adapter'

test('reads every page using the effective limit returned by the server', async () => {
  const load = jest.fn<Promise<ApiPage<number>>, [{
    page: number,
    limit: number
  }]>()
    .mockResolvedValueOnce({
      data: [1, 2],
      page: 1,
      limit: 2,
      total: 5,
    })
    .mockResolvedValueOnce({
      data: [3, 4],
      page: 2,
      limit: 2,
      total: 5,
    })
    .mockResolvedValueOnce({
      data: [5],
      page: 3,
      limit: 2,
      total: 5,
    })
  await expect(readAllPages(load)).resolves.toEqual([1, 2, 3, 4, 5])
  expect(load.mock.calls).toEqual([
    [{
      page: 1,
      limit: 100,
    }],
    [{
      page: 2,
      limit: 2,
    }],
    [{
      page: 3,
      limit: 2,
    }],
  ])
})

test('an empty collection completes after one request', async () => {
  const load = jest.fn().mockResolvedValue({
    data: [],
    page: 1,
    limit: 100,
    total: 0,
  })
  await expect(readAllPages(load)).resolves.toEqual([])
  expect(load).toHaveBeenCalledTimes(1)
})

test('does not publish a partial collection when a later page fails', async () => {
  const load = jest.fn()
    .mockResolvedValueOnce({
      data: [1],
      page: 1,
      limit: 1,
      total: 2,
    })
    .mockRejectedValueOnce(new Error('Network error'))
  await expect(readAllPages(load)).rejects.toThrow('Network error')
})

test.each([
  {
    data: [],
    page: 2,
    limit: 1,
    total: 2,
  },
  {
    data: [1],
    page: 1,
    limit: 1,
    total: 2,
  },
  {
    data: [2],
    page: 2,
    limit: 1,
    total: 3,
  },
])('rejects an incomplete or non-progressing page %#', async (secondPage) => {
  const load = jest.fn()
    .mockResolvedValueOnce({
      data: [1],
      page: 1,
      limit: 1,
      total: 2,
    })
    .mockResolvedValueOnce(secondPage)
  await expect(readAllPages(load)).rejects.toThrow()
  expect(load).toHaveBeenCalledTimes(2)
})

const contact: ApiContact = {
  id: 'contact-1',
  name: 'Alice',
  email: 'alice@example.test',
  imBindings: [{
    id: 'binding-1',
    provider: 'IM_PROVIDER_FEISHU',
  }],
}

test('summary bindings do not invent identity details or binding source', () => {
  const mapped = mapContactDetail({
    contact,
    imBindingDetails: [],
  })
  expect(mapped.bindings).toEqual([{
    id: 'binding-1',
    provider: 'feishu',
  }])
  expect(mapped.joinedAt).toBe('')
  expect(mapContactDetail({
    contact: {
      ...contact,
      imBindings: undefined,
    },
    imBindingDetails: [],
  }).bindings).toEqual([])
  const detailed = mapContactDetail({
    contact,
    imBindingDetails: [{
      id: 'binding-1',
      provider: 'IM_PROVIDER_FEISHU',
      identity: {
        id: 'identity-1',
        providerUserId: 'external-user-1',
      },
    }],
  })
  expect(detailed.bindings[0]).toEqual({
    id: 'binding-1',
    provider: 'feishu',
    identity: {
      id: 'identity-1',
      providerUserId: 'external-user-1',
      name: 'external-user-1',
      email: '',
      bound: true,
    },
  })
})

test('only explicitly unbound identities are enabled and the internal ID is retained', () => {
  const identity = {
    id: 'internal-id',
    provider: 'IM_PROVIDER_FEISHU',
    providerUserId: 'external-id',
    email: 'alice@example.test',
    bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNSPECIFIED',
  } as const
  expect(mapIdentity(identity)).toEqual({
    id: 'internal-id',
    providerUserId: 'external-id',
    name: 'alice@example.test',
    email: 'alice@example.test',
    bound: true,
  })
  expect(mapIdentity({
    ...identity,
    bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
  }).bound).toBe(false)
})

const channel: ApiIMChannelDetail = {
  summary: {
    id: 'channel-1',
    provider: 'IM_PROVIDER_LARK',
    displayIdentifier: 'fallback-id',
    status: 'IM_CHANNEL_STATUS_INVALID_CREDENTIALS',
    configVersion: 'opaque-version',
    webhookUrl: 'https://example.test/webhook',
  },
  credentials: {
    lark: {
      appId: 'lark-app',
      hasEncryptKey: true,
    },
  },
}

test('keeps the current Lark channel visible independently from Feishu', () => {
  const platforms = mapPlatforms(['IM_PROVIDER_FEISHU', 'IM_PROVIDER_SLACK'], channel)
  expect(platforms.map(platform => platform.provider)).toEqual(['slack', 'feishu', 'lark'])
  expect(platforms[0].appId).toBeNull()
  expect(platforms[1].appId).toBeNull()
  expect(platforms[2]).toMatchObject({
    channelId: 'channel-1',
    appId: 'lark-app',
    enabled: true,
    configVersion: 'opaque-version',
    webhookUrl: 'https://example.test/webhook',
    credentials: {
      region: 'lark',
      hasEncryptKey: true,
      hasVerificationToken: false,
    },
    lastSync: null,
  })
  expect(mapPlatforms([], channel)).toHaveLength(1)
})

test('an unsupported current channel is an error instead of an unconfigured deployment', () => {
  expect(() => mapPlatforms([], {
    summary: {
      ...channel.summary,
      provider: 'IM_PROVIDER_UNSPECIFIED',
    },
    credentials: {
      msTeams: {
        tenantId: 'tenant',
        clientId: 'client',
      },
    },
  })).toThrow('not supported')
  expect(mapPlatforms([], null)).toEqual([])
})

test('Teams and WeCom editing receives their tenant and application identifiers', () => {
  expect(mapPlatforms([], {
    summary: {
      ...channel.summary,
      provider: 'IM_PROVIDER_MS_TEAMS',
    },
    credentials: {
      msTeams: {
        tenantId: 'tenant',
        clientId: 'client',
      },
    },
  })[0]).toMatchObject({
    provider: 'ms_teams',
    tenantId: 'tenant',
    appId: 'client',
  })
  expect(mapPlatforms([], {
    summary: {
      ...channel.summary,
      provider: 'IM_PROVIDER_WE_COM',
    },
    credentials: {
      weCom: {
        corpId: 'corp',
        agentId: 'agent',
      },
    },
  })[0]).toMatchObject({
    provider: 'we_com',
    corpId: 'corp',
    appId: 'agent',
  })
})

test('explicitly clearing optional callback credentials selects only those fields', () => {
  expect(buildFeishuCredentials({
    appId: 'app',
    clearedFields: ['verificationToken', 'encryptKey'],
  }, 'lark', 'app')).toEqual({
    credentials: {
      lark: {
        verificationToken: '',
        encryptKey: '',
      },
    },
    updateMask: ['lark.verification_token', 'lark.encrypt_key'],
  })
})

test('channel editing receives safe Slack and DingTalk configuration metadata', () => {
  const [slack] = mapPlatforms(['IM_PROVIDER_SLACK'], {
    summary: {
      ...channel.summary,
      provider: 'IM_PROVIDER_SLACK',
    },
    credentials: {
      slack: {
        clientId: 'slack-client',
        hasAppToken: true,
      },
    },
  })
  expect(slack).toMatchObject({
    appId: 'slack-client',
    hasAppToken: true,
  })
  const [dingTalk] = mapPlatforms(['IM_PROVIDER_DING_TALK'], {
    summary: {
      ...channel.summary,
      provider: 'IM_PROVIDER_DING_TALK',
    },
    credentials: {
      dingTalk: {
        corpId: 'ding-corp',
        clientId: 'ding-client',
      },
    },
  })
  expect(dingTalk).toMatchObject({
    appId: 'ding-client',
    corpId: 'ding-corp',
  })
})

test('blank edit fields retain saved secrets and only nonempty changes enter the mask', () => {
  expect(buildFeishuCredentials({
    appId: ' app ',
    secret: '',
    verificationToken: '   ',
    encryptKey: 'new-key',
  }, 'lark', 'app')).toEqual({
    credentials: { lark: { encryptKey: 'new-key' } },
    updateMask: ['lark.encrypt_key'],
  })
  expect(buildFeishuCredentials({ appId: 'app' }, 'feishu', 'app')).toEqual({
    credentials: { feishu: {} },
    updateMask: [],
  })
  expect(buildFeishuCredentials({
    appId: 'new-app',
    secret: 'new-secret',
  }, 'feishu')).toEqual({
    credentials: {
      feishu: {
        appId: 'new-app',
        appSecret: 'new-secret',
      },
    },
    updateMask: ['feishu.app_id', 'feishu.app_secret'],
  })
})

const run: ApiIMSyncRun = {
  id: 'run-1',
  channelId: 'channel-1',
  channelConfigVersion: '7',
  status: 'IM_SYNC_RUN_STATUS_SUCCEEDED',
  provider: 'IM_PROVIDER_FEISHU',
  finishedAt: '2026-11-06T00:00:00Z',
  resultCounts: {
    notMatched: 1,
    failed: 1,
    skipped: 1,
  },
}

test.each([
  ['IM_PROVIDER_FEISHU', 'feishu'],
  ['IM_PROVIDER_LARK', 'lark'],
  ['IM_PROVIDER_SLACK', 'slack'],
  ['IM_PROVIDER_DING_TALK', 'dingtalk'],
  ['IM_PROVIDER_MS_TEAMS', 'ms_teams'],
  ['IM_PROVIDER_WE_COM', 'we_com'],
] as const)('preserves %s in channel lists, contact bindings and sync reports', (provider, uiProvider) => {
  expect(toUiProvider(provider)).toBe(uiProvider)
  expect(mapPlatforms([provider], null).map(platform => platform.provider)).toEqual([uiProvider])
  expect(mapContactDetail({
    contact: {
      ...contact,
      imBindings: [{
        id: 'binding',
        provider,
      }],
    },
    imBindingDetails: [],
  }).bindings).toEqual([{
    id: 'binding',
    provider: uiProvider,
  }])
  expect(mapSyncReport({
    ...run,
    provider,
  })?.provider).toBe(uiProvider)
})

test('maps optional report fields without fabricating contacts, operator, or skipped binding state', () => {
  const results: ApiIMSyncResult[] = [
    {
      id: 'unmatched',
      notMatched: {},
    },
    {
      id: 'failed',
      failed: { reason: 'Provider supplied this exact reason' },
    },
    {
      id: 'skipped',
      skipped: {
        contact: {
          id: 'contact-1',
          name: 'Alice',
        },
      },
    },
  ]
  const report = mapSyncReport(run, results)
  expect(report).toMatchObject({
    runId: 'run-1',
    syncedAt: run.finishedAt,
    syncedBy: '',
    failed: false,
    counts: {
      added: 0,
      unmatched: 1,
      failed: 1,
      removed: 0,
      skipped: 1,
    },
  })
  expect(report?.records[0]).toMatchObject({
    id: 'unmatched',
    status: 'unmatched',
    contact: {
      id: '',
      name: '—',
      email: '',
    },
    tags: [],
  })
  expect(report?.records[1]).toMatchObject({
    reasonText: 'Provider supplied this exact reason',
    contact: {
      id: '',
      name: '—',
      email: '',
    },
    tags: [{
      state: 'failed',
      identity: null,
    }],
  })
  expect(report?.records[2].tags).toEqual([])
})

test('report identity and contact email remain distinct, with the server-provided initiator', () => {
  const report = mapSyncReport({
    ...run,
    initiatorDisplayName: 'Sync administrator',
  }, [{
    id: 'added',
    added: {
      contact: {
        id: 'contact-1',
        name: 'Alice',
        email: 'contact@example.test',
      },
      entry: {
        providerUserId: 'external-user',
        displayName: 'Alice on IM',
        email: 'identity@example.test',
      },
    },
  }])
  expect(report?.syncedBy).toBe('Sync administrator')
  expect(report?.records[0].contact.email).toBe('contact@example.test')
  expect(report?.records[0].tags[0].identity?.email).toBe('identity@example.test')

  const missing = mapSyncReport(run, [{
    id: 'skipped',
    skipped: {
      contact: {
        id: 'contact-1',
        name: 'Alice',
      },
      entry: {
        providerUserId: 'external-user',
        email: 'identity@example.test',
      },
    },
  }])
  expect(missing?.syncedBy).toBe('')
  expect(missing?.records[0].contact.email).toBe('')
})

test('task failure follows the run status, independently of individual result failures', () => {
  const succeeded = mapSyncReport({
    ...run,
    errorMessage: 'Do not display an error for a successful run',
  })
  expect(succeeded?.counts.failed).toBe(1)
  expect(succeeded?.failed).toBe(false)
  expect(succeeded?.errorMessage).toBeUndefined()

  const failed = mapSyncReport({
    ...run,
    status: 'IM_SYNC_RUN_STATUS_FAILED',
    resultCounts: {},
    errorMessage: 'The provider directory could not be read',
  })
  expect(failed?.counts.failed).toBe(0)
  expect(failed?.failed).toBe(true)
  expect(failed?.errorMessage).toBe('The provider directory could not be read')
  expect(mapSyncReport({
    ...run,
    status: 'IM_SYNC_RUN_STATUS_FAILED',
  })?.errorMessage).toBeUndefined()
})

test('reports use finished time and historical snapshots only for display', () => {
  expect(mapSyncReport({
    ...run,
    finishedAt: undefined,
    status: 'IM_SYNC_RUN_STATUS_RUNNING',
  })).toBeNull()
  expect(mapSyncReport({
    ...run,
    provider: 'IM_PROVIDER_UNSPECIFIED',
  })).toBeNull()
  const report = mapSyncReport(run, [{
    id: 'removed',
    removed: {
      contact: {
        id: 'contact-1',
        name: 'Alice',
      },
      lastKnownIdentity: {
        identityId: 'old-internal-id',
        providerUserId: 'external-id',
      },
      reason: 'IM_SYNC_REMOVAL_REASON_NOT_PRESENT_IN_DIRECTORY',
    },
  }])
  expect(report?.records[0].tags[0]).toMatchObject({
    state: 'removed',
    identity: {
      id: 'external-id',
      providerUserId: 'external-id',
      name: '',
      email: '',
    },
  })
  expect(report?.records[0].contact.email).toBe('')
  expect(mapSyncReport({
    ...run,
    resultCounts: undefined,
  })?.counts).toEqual({
    added: 0,
    unmatched: 0,
    failed: 0,
    removed: 0,
    skipped: 0,
  })
})
