import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import type { PropsWithChildren } from 'react'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import type { ImProvider } from '@/components/contacts/types'
import PlatformDialog from '../platform-dialog'
import type { PlatformSaveOutcome, PlatformSaveValues } from '../platform-dialog'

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
      },
    },
  })
  return function Wrapper({ children }: PropsWithChildren) {
    return <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
  }
}

const saved = {
  channelId: 'new-channel',
  configVersion: 'new-version',
  webhookUrl: 'https://example.test/callback',
}

async function fillSlack(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText('Client Secret'), 'client-secret')
  await user.type(screen.getByLabelText('Signing Secret'), 'signing-secret')
  await user.type(screen.getByLabelText('Bot Token'), 'xoxb-bot-token')
}

test('Slack creation requires every required credential and valid token prefixes; failed saves retain all fields', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>().mockRejectedValue(new Error('Save rejected'))
  render(<PlatformDialog provider="slack" onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('Client ID'), 'slack-client')
  await user.type(screen.getByLabelText('Client Secret'), 'client-secret')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('Signing Secret')).toHaveFocus()
  expect(onSave).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText('Signing Secret'), 'signing-secret')
  await user.type(screen.getByLabelText('Bot Token'), 'wrong-prefix')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('Bot Token')).toHaveFocus()
  expect(onSave).not.toHaveBeenCalled()
  await user.clear(screen.getByLabelText('Bot Token'))
  await user.type(screen.getByLabelText('Bot Token'), 'xoxb-bot-token')
  await user.type(screen.getByLabelText('App Token (optional)'), 'wrong-prefix')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('App Token (optional)')).toHaveFocus()
  expect(onSave).not.toHaveBeenCalled()
  await user.clear(screen.getByLabelText('App Token (optional)'))
  await user.type(screen.getByLabelText('App Token (optional)'), 'xapp-app-token')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({
    provider: 'slack',
    appId: 'slack-client',
    signingSecret: 'signing-secret',
    botToken: 'xoxb-bot-token',
    appToken: 'xapp-app-token',
  }))
  expect(screen.getByLabelText('Signing Secret')).toHaveValue('signing-secret')
  expect(screen.getByLabelText('Bot Token')).toHaveValue('xoxb-bot-token')
})

test('existing Slack retains blank secrets when the application changes', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>().mockRejectedValue(new Error('Save rejected'))
  render(<PlatformDialog provider="slack" initialAppId="old-client" channelId="old-channel" configVersion="opened-version" hasAppToken onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    appId: 'old-client',
    secret: undefined,
    signingSecret: undefined,
    botToken: undefined,
    appToken: undefined,
  }))
  await user.clear(screen.getByLabelText('Client ID'))
  await user.type(screen.getByLabelText('Client ID'), 'new-client')
  expect(screen.getByLabelText('Signing Secret')).not.toBeRequired()
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    appId: 'new-client',
    secret: undefined,
    signingSecret: undefined,
    botToken: undefined,
  }))
})

test('DingTalk requires its corporation ID and replacement cancellation preserves the draft without a replace request', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>().mockResolvedValue('replacement-required')
  const props = {
    provider: 'dingtalk' as const,
    channelId: 'old-channel',
    configVersion: 'opened-version',
    onSave,
    onTest: jest.fn(),
    onClose: jest.fn(),
  }
  const view = render(<PlatformDialog {...props} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('Client ID'), 'ding-client')
  await user.type(screen.getByLabelText('Client Secret'), 'ding-secret')
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  expect(screen.getByLabelText('Corp ID')).toHaveFocus()
  await user.type(screen.getByLabelText('Corp ID'), 'corp-new')
  view.rerender(<PlatformDialog {...props} configVersion="background-version" />)
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  const confirmation = within(await screen.findByRole('alertdialog', { name: 'Replace the tenant for DingTalk?' }))
  await user.click(confirmation.getByRole('button', { name: 'Cancel' }))
  expect(onSave).toHaveBeenCalledTimes(1)
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    corpId: 'corp-new',
    configVersion: 'opened-version',
  }))
  expect(screen.getByLabelText('Client Secret')).toHaveValue('ding-secret')
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
})

test('changing a DingTalk corporation asks the backend before requiring full replacement credentials', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn().mockResolvedValue('replacement-required')
  render(<PlatformDialog provider="dingtalk" initialAppId="ding-client" initialCorpId="corp-old" onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  await user.clear(screen.getByLabelText('Corp ID'))
  await user.type(screen.getByLabelText('Corp ID'), 'corp-new')
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({
    corpId: 'corp-new',
    secret: undefined,
  }))
  await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(screen.getByLabelText('Client Secret')).toBeRequired()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(screen.getByLabelText('Client Secret')).toHaveFocus()
  expect(onSave).toHaveBeenCalledTimes(1)
})

test('a failed confirmed replacement preserves the draft and never closes the configuration', async () => {
  const user = userEvent.setup()
  const onClose = jest.fn()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>().mockResolvedValueOnce('replacement-required').mockRejectedValueOnce(new Error('Save rejected'))
  render(<PlatformDialog provider="slack" channelId="old-channel" configVersion="old-version" onSave={onSave} onTest={jest.fn()} onClose={onClose} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('Client ID'), 'slack-client')
  await fillSlack(user)
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    replace: true,
    channelId: 'old-channel',
    configVersion: 'old-version',
  }))
  expect(screen.getByRole('alert')).toHaveTextContent('Save rejected')
  expect(onClose).not.toHaveBeenCalled()
  expect(screen.getByLabelText('Signing Secret')).toHaveValue('signing-secret')
  expect(screen.getByRole('button', { name: 'Save and continue' })).toBeEnabled()
})

test('a tenant change confirms once, requires fresh credentials and resumes editing the saved replacement', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>()
    .mockResolvedValueOnce('replacement-required').mockResolvedValueOnce(saved)
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  render(<PlatformDialog provider="feishu" initialAppId="cli-existing" channelId="old-channel" configVersion="old-version" onSave={onSave} onTest={onTest} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await user.click(within(await screen.findByRole('alertdialog', { name: /cli-existing/ })).getByRole('button', { name: 'Replace' }))
  expect(screen.getByLabelText('App Secret')).toBeRequired()
  expect(onSave).toHaveBeenCalledTimes(1)
  await user.type(screen.getByLabelText('App Secret'), 'fresh-secret')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    replace: true,
    secret: 'fresh-secret',
  }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  expect(onSave).toHaveBeenCalledTimes(2)
  await user.click(screen.getByRole('button', { name: 'Back' }))
  expect(screen.getByLabelText('App Secret')).not.toBeRequired()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    channelId: saved.channelId,
    configVersion: saved.configVersion,
    secret: undefined,
  }))
})

test.each(['feishu', 'lark', 'slack', 'ms_teams'] as const)('%s reopens the saved callback and continues without writing unchanged credentials', async (provider) => {
  const user = userEvent.setup()
  const onSave = jest.fn()
  render(<PlatformDialog provider={provider} initialAppId="application" initialTenantId="tenant" webhookUrl={saved.webhookUrl} onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  expect(screen.getByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  await user.click(screen.getByRole('button', { name: 'Back' }))
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  expect(onSave).not.toHaveBeenCalled()
})

test.each<{
  provider: ImProvider,
  identifier: string,
  organization: string,
  secretLabel: string,
  expected: Partial<PlatformSaveValues>
}>([
  {
    provider: 'ms_teams',
    identifier: 'Client ID',
    organization: 'Tenant ID',
    secretLabel: 'Client Secret',
    expected: { tenantId: 'organization' },
  },
  {
    provider: 'we_com',
    identifier: 'Agent ID',
    organization: 'Corp ID',
    secretLabel: 'Secret',
    expected: { corpId: 'organization' },
  },
])('$provider requires its own identifiers and tests without saving', async ({ provider, identifier, organization, secretLabel, expected }) => {
  const user = userEvent.setup()
  const onSave = jest.fn()
  const onTest = jest.fn().mockResolvedValue({
    connected: false,
    description: 'Provider rejected these credentials',
  })
  render(<PlatformDialog provider={provider} onSave={onSave} onTest={onTest} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText(identifier), 'application')
  await user.type(screen.getByLabelText(secretLabel), 'private-secret')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(screen.getByLabelText(organization)).toHaveFocus()
  expect(onTest).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText(organization), 'organization')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenCalledWith(expect.objectContaining({
    provider,
    appId: 'application',
    secret: 'private-secret',
    ...expected,
  }))
  expect(screen.getByRole('alert')).toHaveTextContent('Provider rejected these credentials')
  expect(onSave).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText(secretLabel), '-corrected')
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

test.each([
  {
    provider: 'ms_teams' as const,
    props: { initialTenantId: 'old-tenant' },
    organization: 'Tenant ID',
    secretLabel: 'Client Secret',
  },
  {
    provider: 'we_com' as const,
    props: { initialCorpId: 'old-corp' },
    organization: 'Corp ID',
    secretLabel: 'Secret',
  },
])('changing the $provider organization waits for the backend before requesting fresh credentials', async ({ provider, props, organization, secretLabel }) => {
  const user = userEvent.setup()
  const onSave = jest.fn().mockResolvedValue('replacement-required')
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  render(<PlatformDialog provider={provider} initialAppId="application" {...props} onSave={onSave} onTest={onTest} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  await user.clear(screen.getByLabelText(organization))
  await user.type(screen.getByLabelText(organization), 'new-organization')
  expect(screen.getByLabelText(secretLabel)).not.toBeRequired()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenCalledWith(expect.objectContaining({
    provider,
    secret: undefined,
  }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenCalledTimes(1)
  await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(screen.getByLabelText(secretLabel)).toBeRequired()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(screen.getByLabelText(secretLabel)).toHaveFocus()
})

test.each([
  {
    provider: 'slack' as const,
    consoleName: 'Slack Developer Console',
    consoleUrl: 'https://api.slack.com/apps',
    props: {},
    path: 'Interactivity & Shortcuts → Request URL',
  },
  {
    provider: 'ms_teams' as const,
    consoleName: 'Microsoft Teams Developer Console',
    consoleUrl: 'https://portal.azure.com/#browse/Microsoft.BotService%2FbotServices',
    props: { initialTenantId: 'tenant' },
    path: 'Azure Bot → Configuration → Messaging endpoint',
  },
])('$provider shows its returned callback and keeps the new revision after going back', async ({ provider, consoleName, consoleUrl, props, path }) => {
  const user = userEvent.setup()
  const onSave = jest.fn().mockResolvedValue(saved)
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  render(<PlatformDialog provider={provider} initialAppId="application" channelId="old-channel" configVersion="old-version" {...props} onSave={onSave} onTest={onTest} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('Client Secret'), 'new-secret')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  expect(screen.getByRole('link', { name: consoleName })).toHaveAttribute('href', consoleUrl)
  expect(screen.getByText(path)).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Back' }))
  expect(screen.getByLabelText('Client Secret')).toHaveValue('')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    channelId: saved.channelId,
    configVersion: saved.configVersion,
    secret: undefined,
  }))
})

test('a saved Slack App Token is retained unless explicitly cleared', async () => {
  const user = userEvent.setup()
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  const onSave = jest.fn().mockRejectedValue(new Error('Save rejected'))
  render(<PlatformDialog provider="slack" initialAppId="application" hasAppToken onSave={onSave} onTest={onTest} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    appToken: undefined,
    clearedFields: undefined,
  }))
  await user.click(screen.getByRole('checkbox', { name: 'Clear saved App Token' }))
  expect(screen.getByLabelText('App Token (optional)')).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ clearedFields: ['appToken'] }))
  expect(screen.getByRole('checkbox', { name: 'Clear saved App Token' })).toBeChecked()
})

test('clearing an optional saved token does not disable that field for the new tenant', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn().mockResolvedValue('replacement-required')
  render(<PlatformDialog provider="slack" initialAppId="application" hasAppToken onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.click(screen.getByRole('checkbox', { name: 'Clear saved App Token' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(screen.getByLabelText('Client Secret')).toBeRequired()
  expect(screen.getByLabelText('App Token (optional)')).toBeEnabled()
  expect(onSave).toHaveBeenCalledTimes(1)
})

test('Lark has its own provider and callback destination', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn().mockResolvedValue(saved)
  render(<PlatformDialog provider="lark" onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  expect(screen.getByRole('dialog', { name: 'Configure Lark' })).toBeVisible()
  await user.type(screen.getByLabelText('App ID'), 'lark-app')
  await user.type(screen.getByLabelText('App Secret'), 'lark-secret')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ provider: 'lark' }))
  expect(await screen.findByRole('link', { name: 'Lark Developer Console' })).toHaveAttribute('href', 'https://open.larksuite.com/app')
})

test.each([
  {
    operation: 'update',
    replacement: false,
    appToken: undefined,
    retained: true,
  },
  {
    operation: 'replacement without an App Token',
    replacement: true,
    appToken: undefined,
    retained: false,
  },
  {
    operation: 'replacement with a new App Token',
    replacement: true,
    appToken: 'xapp-new-token',
    retained: true,
  },
])('Slack $operation reflects the credentials actually saved', async ({ replacement, appToken, retained }) => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>()
  if (replacement)
    onSave.mockResolvedValueOnce('replacement-required')
  onSave.mockResolvedValueOnce({
    ...saved,
    channelId: replacement ? saved.channelId : 'old-channel',
  })
  render(<PlatformDialog provider="slack" initialAppId="same-app" channelId="old-channel" configVersion="old-version" hasAppToken
    onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await fillSlack(user)
  if (appToken)
    await user.type(screen.getByLabelText('App Token (optional)'), appToken)
  await user.click(screen.getByRole('button', { name: 'Save' }))
  if (replacement)
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    appToken,
    ...(replacement ? { replace: true } : {}),
  }))
  expect(await screen.findByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  await user.click(screen.getByRole('button', { name: 'Back' }))
  const clearToken = screen.queryByRole('checkbox', { name: 'Clear saved App Token' })
  if (retained)
    expect(clearToken).toBeInTheDocument()
  else
    expect(clearToken).not.toBeInTheDocument()
})

test.each(['feishu', 'lark'] as const)('%s replacement drops omitted optional callback credentials', async (provider) => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveOutcome>, [PlatformSaveValues]>()
    .mockResolvedValueOnce('replacement-required').mockResolvedValueOnce(saved)
  render(<PlatformDialog provider={provider} initialAppId="same-app" channelId="old-channel" configVersion="old-version"
    initialCredentials={{
      region: provider,
      hasVerificationToken: true,
      hasEncryptKey: true,
    }}
    onSave={onSave} onTest={jest.fn()} onClose={jest.fn()} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('App Secret'), 'new-secret')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Replace' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    replace: true,
    verificationToken: undefined,
    encryptKey: undefined,
  }))
  await user.click(await screen.findByRole('button', { name: 'Back' }))
  expect(screen.queryByRole('checkbox', { name: 'Clear saved Verification Token' })).not.toBeInTheDocument()
  expect(screen.queryByRole('checkbox', { name: 'Clear saved Encrypt Key' })).not.toBeInTheDocument()
})
