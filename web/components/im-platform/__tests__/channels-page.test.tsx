import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import type { PropsWithChildren } from 'react'
import { I18nextProvider } from 'react-i18next'
import ImPlatformsPage from '@/app/(dashboard)/dashboard/(im)/im-platforms/page'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import dashboard from '@/i18n/en-US/dashboard.json'
import type { IMSyncRunStatus } from '@/services/human-input-api'
import { mapPlatforms } from '../im-api-adapter'
import { getPlatformGuideUrl } from '../provider-setup'

jest.mock('next/navigation', () => ({ useSearchParams: () => new URLSearchParams(window.location.search) }))

const mockUseImManagement = jest.fn()
jest.mock('../im-management', () => ({ useImManagement: () => mockUseImManagement() }))

function state() {
  return {
    platforms: mapPlatforms(['IM_PROVIDER_SLACK', 'IM_PROVIDER_FEISHU', 'IM_PROVIDER_DING_TALK'], null),
    channelsLoading: false,
    channelsError: false,
    reload: jest.fn().mockResolvedValue(undefined),
    syncing: false,
    savePlatform: jest.fn().mockRejectedValue(new Error('Save rejected')),
    testPlatform: jest.fn().mockResolvedValue({ connected: false }),
    removePlatform: jest.fn().mockRejectedValue(new Error('The confirmed revision has changed')),
    syncStatus: undefined as IMSyncRunStatus | undefined,
    syncRunId: undefined as string | undefined,
    syncLoadError: false,
    syncLoading: false,
    retrySync: jest.fn(),
    sync: jest.fn().mockResolvedValue(true),
  }
}

async function createWrapper() {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en-US',
    keySeparator: false,
    interpolation: { escapeValue: false },
    resources: {
      'en-US': {
        common,
        contacts,
        dashboard,
      },
    },
  })
  return function Wrapper({ children }: PropsWithChildren) {
    return <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
  }
}

test('shows all six providers advertised by the API as independent channels', async () => {
  const management = state()
  management.platforms = mapPlatforms([
    'IM_PROVIDER_SLACK', 'IM_PROVIDER_FEISHU', 'IM_PROVIDER_LARK', 'IM_PROVIDER_DING_TALK', 'IM_PROVIDER_MS_TEAMS', 'IM_PROVIDER_WE_COM',
  ], null)
  mockUseImManagement.mockReturnValue(management)
  render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  for (const provider of ['Slack', 'Feishu', 'Lark', 'DingTalk', 'Microsoft Teams', 'WeCom'])
    expect(screen.getByRole('button', { name: `Connect ${provider}` })).toBeEnabled()
})

test('a failed Slack save keeps the complete draft open instead of claiming a connection', async () => {
  const user = userEvent.setup()
  const management = state()
  mockUseImManagement.mockReturnValue(management)
  render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Connect Slack' }))
  const dialog = within(await screen.findByRole('dialog', { name: 'Configure Slack' }))
  await user.type(dialog.getByLabelText('Client ID'), 'slack-app')
  await user.type(dialog.getByLabelText('Client Secret'), 'draft-secret')
  await user.type(dialog.getByLabelText('Signing Secret'), 'draft-signing-secret')
  await user.type(dialog.getByLabelText('Bot Token'), 'xoxb-draft-bot-token')
  await user.click(dialog.getByRole('button', { name: 'Save and continue' }))
  expect(management.savePlatform).toHaveBeenCalledWith(expect.objectContaining({
    provider: 'slack',
    appId: 'slack-app',
    secret: 'draft-secret',
    signingSecret: 'draft-signing-secret',
    botToken: 'xoxb-draft-bot-token',
  }))
  expect(dialog.getByLabelText('Client Secret')).toHaveValue('draft-secret')
  expect(dialog.getByRole('alert')).toHaveTextContent('Save rejected')
  expect(screen.queryByRole('button', { name: 'Configure Slack' })).not.toBeInTheDocument()
})

function connectedState() {
  const management = state()
  management.platforms = mapPlatforms(['IM_PROVIDER_FEISHU', 'IM_PROVIDER_SLACK'], {
    summary: {
      id: 'original-channel',
      configVersion: 'confirmed-version',
      provider: 'IM_PROVIDER_FEISHU',
      displayIdentifier: 'Finance team',
      status: 'IM_CHANNEL_STATUS_CONNECTED',
    },
    credentials: { feishu: { appId: 'cli_saved' } },
  })
  return management
}

test('confirming a cross-provider replacement opens a fixed form and only saving writes the confirmed channel', async () => {
  const user = userEvent.setup()
  const management = connectedState()
  management.savePlatform.mockResolvedValue({
    channelId: 'new',
    configVersion: 'v2',
    webhookUrl: 'https://example.test/new',
  })
  mockUseImManagement.mockReturnValue(management)
  const page = render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  expect(screen.getByText('Finance team · Connected')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', getPlatformGuideUrl('en-US'))
  await user.click(screen.getByRole('button', { name: 'Replace with Slack' }))
  const confirm = () => within(screen.getByRole('alertdialog', { name: 'Replace Feishu with Slack?' }))
  expect(confirm().getByText(contacts['platform.dialog.replaceDescription'])).toBeVisible()
  await user.click(confirm().getByRole('button', { name: 'Cancel' }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Replace with Slack' }))
  management.platforms = management.platforms.map(platform => ({
    ...platform,
    configVersion: 'refreshed-version',
  }))
  page.rerender(<ImPlatformsPage />)
  await user.click(confirm().getByRole('button', { name: 'Replace' }))
  const dialog = within(await screen.findByRole('dialog', { name: 'Configure Slack' }))
  expect(dialog.queryByRole('combobox')).not.toBeInTheDocument()
  expect(dialog.getByRole('link', { name: 'Open setup guide' })).toHaveAttribute('href', getPlatformGuideUrl('en-US', 'slack'))
  await user.type(dialog.getByLabelText('Client ID'), 'test-app')
  await user.type(dialog.getByLabelText('Client Secret'), 'test-secret')
  await user.type(dialog.getByLabelText('Signing Secret'), 'test-signing')
  await user.type(dialog.getByLabelText('Bot Token'), 'xoxb-test')
  await user.click(dialog.getByRole('button', { name: 'Test connection' }))
  expect(management.testPlatform).toHaveBeenCalledTimes(1)
  expect(management.savePlatform).not.toHaveBeenCalled()
  await user.click(dialog.getByRole('button', { name: 'Save and continue' }))
  expect(management.savePlatform).toHaveBeenCalledTimes(1)
  expect(management.savePlatform).toHaveBeenCalledWith(expect.objectContaining({
    provider: 'slack',
    channelId: 'original-channel',
    configVersion: 'confirmed-version',
    replace: true,
  }))
  expect(await dialog.findByLabelText('Callback URL')).toHaveValue('https://example.test/new')
})

test('invalid credentials explain why sync is disabled, and a failed status read has its own retry', async () => {
  const management = connectedState()
  management.platforms = management.platforms.map(platform => ({
    ...platform,
    status: 'IM_CHANNEL_STATUS_INVALID_CREDENTIALS',
    statusDescription: 'The secret expired',
  }))
  mockUseImManagement.mockReturnValue(management)
  const page = render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  expect(screen.getByText('Finance team · Invalid credentials · The secret expired')).toBeVisible()
  const action = screen.getByRole('button', { name: 'Sync now' })
  expect(action).toBeDisabled()
  expect(action).toHaveAccessibleDescription(contacts['platform.sync.notConnected'])
  management.platforms = connectedState().platforms
  management.syncLoading = true
  page.rerender(<ImPlatformsPage />)
  expect(action).toBeDisabled()
  expect(screen.getByRole('status')).toHaveTextContent(contacts['platform.sync.loading'])
  management.syncLoading = false
  management.syncLoadError = true
  page.rerender(<ImPlatformsPage />)
  expect(screen.getByRole('alert')).toHaveTextContent(contacts['platform.sync.statusError'])
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(management.retrySync).toHaveBeenCalledTimes(1)
  expect(management.sync).not.toHaveBeenCalled()
})

test('closing an expired report link removes only report parameters', async () => {
  window.history.replaceState(null, '', '/dashboard/im-platforms?scope=enterprise&sync_run_id=old&sync_result=failed')
  const management = connectedState()
  management.syncRunId = 'current'
  mockUseImManagement.mockReturnValue(management)
  render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  const dialog = within(screen.getByRole('dialog', { name: 'Sync details' }))
  expect(dialog.getByRole('alert')).toHaveTextContent(contacts['platform.sync.changed'])
  await userEvent.click(dialog.getByRole('button', { name: 'Close' }))
  expect(window.location.search).toBe('?scope=enterprise')
  window.history.replaceState(null, '', '/')
})

test('a report link distinguishes an empty directory sync history, the active run, and an older run', async () => {
  window.history.replaceState(null, '', '/dashboard/im-platforms?sync_run_id=latest')
  const management = connectedState()
  mockUseImManagement.mockReturnValue(management)
  const page = render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  const dialog = within(screen.getByRole('dialog', { name: 'Sync details' }))
  expect(dialog.getByRole('status')).toHaveTextContent(contacts['platform.neverSynced'])
  management.syncRunId = 'current'
  management.syncStatus = 'IM_SYNC_RUN_STATUS_QUEUED'
  page.rerender(<ImPlatformsPage />)
  expect(dialog.getByRole('status')).toHaveTextContent(contacts['platform.sync.queued'])
  management.syncStatus = 'IM_SYNC_RUN_STATUS_RUNNING'
  page.rerender(<ImPlatformsPage />)
  expect(dialog.getByRole('status')).toHaveTextContent(contacts['platform.sync.running'])
  window.history.replaceState(null, '', '?sync_run_id=current')
  page.rerender(<ImPlatformsPage />)
  expect(within(screen.getByRole('dialog')).getByRole('status')).toHaveTextContent(contacts['platform.sync.running'])
  window.history.replaceState(null, '', '?sync_run_id=older')
  page.rerender(<ImPlatformsPage />)
  expect(within(screen.getByRole('dialog')).getByRole('alert')).toHaveTextContent(contacts['platform.sync.changed'])
  window.history.replaceState(null, '', '/')
})

test.each([['en-US', 'en'], ['zh-Hans', 'zh'], ['ja-JP', 'ja']])('%s links to the enterprise overview and provider guides', (locale, language) => {
  const base = `https://enterprise-docs.dify.ai/${language}/use/workspace/channels/`
  expect(getPlatformGuideUrl(locale)).toBe(`${base}overview`)
  const paths = {
    feishu: 'feishu-lark',
    lark: 'feishu-lark',
    slack: 'slack',
    ms_teams: 'ms-teams',
    dingtalk: 'dingtalk',
    we_com: 'wecom',
  } as const
  for (const provider of Object.keys(paths) as (keyof typeof paths)[])
    expect(getPlatformGuideUrl(locale, provider)).toBe(base + paths[provider])
})

test('deletion preserves the confirmed channel and revision even when the query refreshes', async () => {
  const user = userEvent.setup()
  const management = state()
  management.platforms = management.platforms.map(platform => platform.provider === 'feishu'
    ? {
      ...platform,
      appId: 'cli_saved',
      enabled: true,
      status: 'IM_CHANNEL_STATUS_CONNECTED',
      channelId: 'old-channel',
      configVersion: 'old-revision',
    }
    : platform)
  mockUseImManagement.mockReturnValue(management)
  const page = render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Remove Feishu' }))
  management.platforms = management.platforms.map(platform => platform.provider === 'feishu'
    ? {
      ...platform,
      channelId: 'new-channel',
      configVersion: 'new-revision',
    }
    : platform)
  page.rerender(<ImPlatformsPage />)
  const confirmation = within(screen.getByRole('alertdialog', { name: 'Remove Feishu?' }))
  await user.click(confirmation.getByRole('button', { name: 'Remove' }))
  expect(management.removePlatform).toHaveBeenCalledWith('feishu', 'old-revision', 'old-channel')
  expect(confirmation.getByRole('alert')).toHaveTextContent('The confirmed revision has changed')
})

test('sync waits for the start request and remains disabled while the backend run is active', async () => {
  const user = userEvent.setup()
  const management = state()
  management.platforms = management.platforms.map(platform => platform.provider === 'feishu' ? {
    ...platform,
    appId: 'cli_saved',
    enabled: true,
    status: 'IM_CHANNEL_STATUS_CONNECTED',
  } : platform)
  let resolveSync!: (started: boolean) => void
  management.sync.mockImplementation(() => new Promise<boolean>((resolve) => { resolveSync = resolve }))
  mockUseImManagement.mockReturnValue(management)
  const page = render(<ImPlatformsPage />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Sync now' }))
  expect(screen.getByRole('button', { name: 'Syncing…' })).toBeDisabled()
  management.syncing = true
  management.syncStatus = 'IM_SYNC_RUN_STATUS_QUEUED'
  await act(async () => resolveSync(true))
  page.rerender(<ImPlatformsPage />)
  expect(screen.getByRole('button', { name: 'Syncing…' })).toBeDisabled()
  expect(screen.getByText('Sync queued')).toBeVisible()
  management.syncStatus = 'IM_SYNC_RUN_STATUS_RUNNING'
  page.rerender(<ImPlatformsPage />)
  expect(screen.getByRole('button', { name: 'Syncing…' })).toHaveAccessibleDescription('Syncing…')
  expect(management.sync).toHaveBeenCalledTimes(1)
  expect(screen.queryByRole('button', { name: 'View details' })).not.toBeInTheDocument()
})

test('a previously failed sync is visible after opening the channels page', async () => {
  const management = state()
  management.platforms = management.platforms.map(platform => platform.provider === 'feishu' ? {
    ...platform,
    appId: 'cli_saved',
    enabled: true,
    status: 'IM_CHANNEL_STATUS_CONNECTED',
    lastSync: {
      runId: 'failed-run',
      channelId: 'channel-1',
      provider: 'feishu',
      syncedAt: '2026-11-09T09:00:00Z',
      syncedBy: 'Evan',
      failed: true,
      errorMessage: 'Directory access was revoked',
      records: [],
      counts: {
        added: 0,
        unmatched: 0,
        failed: 0,
        removed: 0,
        skipped: 0,
      },
    },
  } : platform)
  mockUseImManagement.mockReturnValue(management)
  render(<ImPlatformsPage />, { wrapper: await createWrapper() })

  expect(screen.getByRole('alert')).toHaveTextContent('Directory access was revoked')
  expect(screen.getByRole('button', { name: 'View details' })).toBeEnabled()
  expect(screen.getByRole('button', { name: 'Sync now' })).toBeEnabled()
})
