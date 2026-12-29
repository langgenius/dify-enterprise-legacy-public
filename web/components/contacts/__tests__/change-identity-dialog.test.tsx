import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import { humanInputApi } from '@/services/human-input-api'
import type { ApiIMIdentity } from '@/services/human-input-api'
import ChangeIdentityDialog from '../change-identity-dialog'

jest.mock('@/services/human-input-api', () => ({ humanInputApi: { listIdentities: jest.fn() } }))
jest.mock('@/components/im-platform/im-management', () => ({
  useImManagement: () => ({ queryScope: ['human-input', 'test-admin'] }),
}))

const listIdentities = jest.mocked(humanInputApi.listIdentities)
const saveBinding = jest.fn()
const identity: ApiIMIdentity = {
  id: 'identity-1',
  providerUserId: 'slack-user-1',
  provider: 'IM_PROVIDER_SLACK',
  displayName: 'Dianne Russell',
  email: 'dianne.russell@example.com',
  bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
}

beforeAll(() => { HTMLElement.prototype.scrollIntoView ??= jest.fn() })
beforeEach(() => {
  saveBinding.mockReset().mockResolvedValue(true)
  listIdentities.mockReset().mockResolvedValue({
    data: [identity],
    page: 1,
    limit: 20,
    total: 1,
  })
})

async function renderDialog(bound = false) {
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
  const client = new QueryClient()
  render(<QueryClientProvider client={client}>
    <I18nextProvider i18n={i18n}>
      <ChangeIdentityDialog
        contact={{
          id: 'contact-1',
          name: 'Nadia Chen',
          email: 'nadia.chen@example.com',
          joinedAt: '',
          bindings: bound ? [{
            provider: 'slack',
            identity: {
              id: 'identity-nadia',
              providerUserId: 'slack-user-nadia',
              name: 'Nadia Chen',
              email: 'nadia.chen@example.com',
            },
          }] : [],
        }}
        platform={{
          provider: 'slack',
          channelId: 'slack-1',
          configVersion: '1',
          appId: 'slack-app',
          enabled: true,
          lastSync: null,
        }}
        onClose={jest.fn()}
        onCloseAutoFocus={jest.fn()}
        onSave={saveBinding}
      />
    </I18nextProvider>
  </QueryClientProvider>)
  return within(await screen.findByRole('dialog', { name: 'Change IM identity' }))
}

test('the identity picker loads another page on demand and starts a provider user ID search on page one', async () => {
  const identities = Array.from({ length: 25 }, (_, index) => ({
    ...identity,
    id: `internal-${index}`,
    displayName: `Member ${index}`,
    providerUserId: `account-${index}`,
    email: `member${index}@example.com`,
  }))
  listIdentities.mockImplementation(async ({ page, limit, keyword }) => {
    const matches = keyword ? identities.filter(identity => identity.providerUserId === keyword) : identities
    return {
      page,
      limit,
      total: matches.length,
      data: matches.slice((page - 1) * limit, page * limit),
    }
  })
  const user = userEvent.setup()
  const editor = await renderDialog()
  await user.click(editor.getByRole('button', { name: 'IM Contact: Select an identity' }))
  await screen.findByRole('option', { name: /member19@example.com/ })
  expect(listIdentities.mock.calls).toEqual([[{
    page: 1,
    limit: 20,
    keyword: undefined,
  }]])
  expect(screen.queryByRole('option', { name: /member24@example.com/ })).not.toBeInTheDocument()
  listIdentities.mockRejectedValueOnce(new Error('Page unavailable'))
  await user.click(screen.getByRole('button', { name: 'Load more' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(contacts['identity.loadError'])
  expect(screen.getByRole('option', { name: /member19@example.com/ })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByRole('option', { name: /member24@example.com/ })).toBeVisible()
  expect(listIdentities).toHaveBeenLastCalledWith({
    page: 2,
    limit: 20,
    keyword: undefined,
  })
  expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await user.click(editor.getByRole('button', { name: 'IM Contact: Select an identity' }))
  await screen.findByRole('option', { name: /member19@example.com/ })
  expect(screen.getAllByRole('option')).toHaveLength(20)
  expect(listIdentities.mock.lastCall?.[0].page).toBe(1)
  const input = screen.getByRole('combobox', { name: 'Search synced Slack users' })
  await user.type(input, ' account-24 ')
  await waitFor(() => expect(screen.getAllByRole('option')).toHaveLength(1))
  expect(screen.getByRole('option', { name: /member24@example.com/ })).toBeVisible()
  expect(listIdentities).toHaveBeenLastCalledWith({
    page: 1,
    limit: 20,
    keyword: 'account-24',
  })
  await user.type(input, 'missing')
  expect(await screen.findByText(contacts['identity.noResults'])).toBeVisible()
})

test('an identity absent from the synchronized directory is displayed but is not reinserted as a selectable option', async () => {
  const user = userEvent.setup()
  listIdentities.mockResolvedValue({
    page: 1,
    limit: 20,
    total: 0,
    data: [],
  })
  const dialog = await renderDialog(true)
  await user.click(dialog.getByRole('button', { name: 'IM Contact: Nadia Chen' }))
  expect(await screen.findByText('No identities available')).toBeVisible()
  expect(screen.queryByRole('option')).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await user.click(dialog.getByRole('button', { name: 'Save' }))
  expect(saveBinding).not.toHaveBeenCalled()
})

test('a failed directory read is retryable and never falls back to mock identities', async () => {
  const user = userEvent.setup()
  listIdentities.mockRejectedValueOnce(new Error('Unavailable'))
  const dialog = await renderDialog()
  await user.click(dialog.getByRole('button', { name: 'IM Contact: Select an identity' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Unable to load IM identities.')
  expect(screen.queryByRole('option')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByRole('option', { name: /dianne\.russell@example\.com/i })).toBeVisible()
  expect(listIdentities).toHaveBeenCalledTimes(2)
})

test('the current identity remains selectable while identities bound to others are disabled', async () => {
  const user = userEvent.setup()
  listIdentities.mockResolvedValue({
    data: [{
      ...identity,
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_BOUND',
    }, {
      id: 'identity-nadia',
      provider: 'IM_PROVIDER_SLACK',
      providerUserId: 'slack-user-nadia',
      displayName: 'Nadia Chen',
      email: 'nadia.chen@example.com',
      bindingStatus: 'IM_IDENTITY_BINDING_STATUS_BOUND',
    }],
    page: 1,
    limit: 20,
    total: 2,
  })
  const dialog = await renderDialog(true)
  await user.click(dialog.getByRole('button', { name: 'IM Contact: Nadia Chen' }))
  expect(await screen.findByRole('option', { name: /nadia.chen@example.com/i })).toHaveAttribute('aria-disabled', 'false')
  expect(screen.getByRole('option', { name: /dianne.russell@example.com/i })).toHaveAttribute('aria-disabled', 'true')
})
