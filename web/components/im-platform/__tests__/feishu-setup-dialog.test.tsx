import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import type { PropsWithChildren } from 'react'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import PlatformDialog from '../platform-dialog'
import type { PlatformSaveResult, PlatformSaveValues } from '../platform-dialog'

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

const saved: PlatformSaveResult = {
  channelId: 'channel-1',
  configVersion: 'opaque-version-1',
  webhookUrl: 'https://enterprise.example.test/feishu/callback',
}

test('failed tests and saves preserve the credentials; only a successful save opens the returned callback', async () => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveResult>, [PlatformSaveValues]>()
    .mockRejectedValueOnce(new Error('Save rejected')).mockResolvedValueOnce(saved)
  const onTest = jest.fn().mockResolvedValue({
    connected: false,
    description: 'Invalid credentials',
  })
  const onFinish = jest.fn().mockResolvedValue(undefined)
  render(<PlatformDialog provider="feishu" onClose={onFinish} onSave={onSave} onTest={onTest} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('App ID'), 'cli_app')
  await user.type(screen.getByLabelText('App Secret'), 'draft-secret')
  await user.type(screen.getByLabelText('Verification Token (optional)'), 'draft-token')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Invalid credentials')
  expect(onSave).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('App Secret')).toHaveValue('draft-secret')
  expect(screen.queryByLabelText('Callback URL')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(await screen.findByLabelText('Callback URL')).toHaveValue(saved.webhookUrl)
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({
    provider: 'feishu',
    appId: 'cli_app',
    secret: 'draft-secret',
    verificationToken: 'draft-token',
    encryptKey: undefined,
  }))
  await user.click(screen.getByRole('button', { name: 'Copy callback URL' }))
  expect(await navigator.clipboard.readText()).toBe(saved.webhookUrl)
  await user.click(screen.getByRole('button', { name: 'Finish' }))
  expect(onFinish).toHaveBeenCalledTimes(1)
  expect(onSave).toHaveBeenCalledTimes(2)
})

test.each(['feishu', 'lark'] as const)('%s editing retains the opened revision and saved secrets across application changes', async (provider) => {
  const user = userEvent.setup()
  const onSave = jest.fn<Promise<PlatformSaveResult>, [PlatformSaveValues]>().mockResolvedValue({
    ...saved,
    configVersion: 'after-save',
  })
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  const props = {
    provider,
    channelId: 'channel-1',
    configVersion: 'opened-version',
    initialAppId: 'cli_saved',
    initialCredentials: {
      region: provider,
      hasVerificationToken: true,
      hasEncryptKey: true,
    },
    onSave,
    onTest,
    onClose: jest.fn(),
  }
  const page = render(<PlatformDialog {...props} />, { wrapper: await createWrapper() })
  page.rerender(<PlatformDialog {...props} configVersion="background-refetch-version" />)
  expect(screen.getByLabelText('App Secret')).not.toBeRequired()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    configVersion: 'opened-version',
    secret: undefined,
    verificationToken: undefined,
    encryptKey: undefined,
  }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({ configVersion: 'opened-version' }))
  await user.click(await screen.findByRole('button', { name: 'Back' }))
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({ configVersion: 'after-save' }))
  await user.type(screen.getByLabelText('Verification Token (optional)'), '   ')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByLabelText('Verification Token (optional)')).toHaveFocus()
  await user.clear(screen.getByLabelText('Verification Token (optional)'))
  await user.clear(screen.getByLabelText('App ID'))
  await user.type(screen.getByLabelText('App ID'), 'cli_changed')
  expect(screen.getByLabelText('App Secret')).not.toBeRequired()
  expect(screen.getByRole('button', { name: 'Save and continue' })).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenLastCalledWith(expect.objectContaining({
    provider,
    appId: 'cli_changed',
    secret: undefined,
    configVersion: 'after-save',
  }))
})

test('pending saves prevent duplicate actions and an absent callback is not fabricated', async () => {
  const user = userEvent.setup()
  let resolveSave!: (result: PlatformSaveResult) => void
  const onSave = jest.fn(() => new Promise<PlatformSaveResult>((resolve) => { resolveSave = resolve }))
  const onFinish = jest.fn().mockResolvedValue(undefined)
  render(<PlatformDialog provider="feishu" onClose={onFinish} onSave={onSave} onTest={jest.fn()} />, { wrapper: await createWrapper() })
  await user.type(screen.getByLabelText('App ID'), 'cli_app')
  await user.type(screen.getByLabelText('App Secret'), 'draft-secret')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  expect(screen.getByRole('button', { name: /Saving/ })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Test connection' })).toBeDisabled()
  expect(screen.getByLabelText('App ID')).toBeDisabled()
  await act(async () => resolveSave({
    channelId: saved.channelId,
    configVersion: saved.configVersion,
  }))
  expect(screen.queryByLabelText('Callback URL')).not.toBeInTheDocument()
  expect(onFinish).toHaveBeenCalledTimes(1)
  expect(onSave).toHaveBeenCalledTimes(1)
})

test('optional callback secrets can be explicitly cleared without exposing saved values', async () => {
  const user = userEvent.setup()
  const onTest = jest.fn().mockResolvedValue({ connected: true })
  const onSave = jest.fn().mockRejectedValue(new Error('Save rejected'))
  render(<PlatformDialog provider="lark" initialAppId="lark-app" initialCredentials={{
    region: 'lark',
    hasVerificationToken: true,
    hasEncryptKey: true,
  }}
  onClose={jest.fn()} onSave={onSave} onTest={onTest} />, { wrapper: await createWrapper() })
  expect(screen.getByLabelText('Verification Token (optional)')).toHaveValue('')
  expect(screen.getByLabelText('Encrypt Key (optional)')).toHaveValue('')
  await user.click(screen.getByRole('checkbox', { name: 'Clear saved Verification Token' }))
  await user.click(screen.getByRole('checkbox', { name: 'Clear saved Encrypt Key' }))
  expect(screen.getByLabelText('Verification Token (optional)')).toBeDisabled()
  expect(screen.getByLabelText('Encrypt Key (optional)')).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(onTest).toHaveBeenCalledWith(expect.objectContaining({
    provider: 'lark',
    clearedFields: ['verificationToken', 'encryptKey'],
  }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ clearedFields: ['verificationToken', 'encryptKey'] }))
  expect(screen.getByRole('checkbox', { name: 'Clear saved Encrypt Key' })).toBeChecked()
})
