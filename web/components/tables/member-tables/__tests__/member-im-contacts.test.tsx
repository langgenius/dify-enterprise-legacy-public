import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import MemberPage from '@/app/(dashboard)/dashboard/members/page'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import dashboard from '@/i18n/en-US/dashboard.json'
import member from '@/i18n/en-US/member.json'
import type { AccountDetail, ContactIMBinding } from '@/server/api/enterprise'
import { enterpriseMemberClient } from '@/services'
import { humanInputApi } from '@/services/human-input-api'
import { useLicenseStatus } from '@/services/license'
import { LicenseStatusEnum } from '@/types/license'

jest.mock('next/navigation', () => ({ useSearchParams: () => new URLSearchParams() }))
jest.mock('@/services/auth', () => ({ useCurrentUser: () => ({ data: { id: 'admin-account' } }) }))
jest.mock('@/services/license', () => ({ useLicenseStatus: jest.fn() }))
jest.mock('@/services', () => ({ enterpriseMemberClient: { ListMembers: jest.fn() } }))
jest.mock('@/services/human-input-api', () => {
  const actual = jest.requireActual('@/services/human-input-api')
  return {
    ...actual,
    humanInputApi: Object.fromEntries(Object.keys(actual.humanInputApi).map(key => [key, jest.fn()])),
  }
})
jest.mock('../add-member-group-dialog', () => () => null)
jest.mock('../cell/edit-member-groups', () => () => null)
jest.mock('../scim-sync-dialog', () => () => null)

const api = jest.mocked(humanInputApi)
const listMembers = jest.mocked(enterpriseMemberClient.ListMembers)
const mockLicense = jest.mocked(useLicenseStatus)
const boundAccountId = 'account-22'
const boundContactId = 'contact-81'
const unboundAccountId = 'account-65'
const unboundContactId = 'contact-12'
const slackBinding: ContactIMBinding = {
  id: 'binding-14',
  provider: 'IM_PROVIDER_SLACK',
}
const identity = {
  id: 'identity-43',
  providerUserId: 'slack-user-56',
  provider: 'IM_PROVIDER_SLACK',
  displayName: 'Morgan Slack',
  email: 'morgan@slack.example',
  bindingStatus: 'IM_IDENTITY_BINDING_STATUS_UNBOUND',
} as const

function row(id: string, email: string): AccountDetail {
  return {
    account: {
      id,
      name: 'Morgan',
      email,
    },
    status: 'active',
    groups: [],
    workspaces: [],
    ownsAnyWorkspace: false,
    createdAt: '2026-11-06T00:00:00Z',
    lastActiveAt: undefined,
  }
}

function memberPage(unboundBindings: ContactIMBinding[] = []) {
  return {
    data: [
      row(boundAccountId, 'bound@example.com'),
      row(unboundAccountId, 'unbound@example.com'),
    ],
    pagination: {
      perPage: 10,
      currentPage: 1,
      totalPages: 2,
      totalCount: 13,
    },
    imContactsByAccountId: {
      [unboundAccountId]: {
        contactId: unboundContactId,
        imBindings: unboundBindings,
      },
      [boundAccountId]: {
        contactId: boundContactId,
        imBindings: [slackBinding],
      },
    },
  }
}

beforeAll(() => {
  HTMLElement.prototype.scrollIntoView ??= jest.fn()
  HTMLElement.prototype.hasPointerCapture ??= jest.fn(() => false)
  HTMLElement.prototype.setPointerCapture ??= jest.fn()
  HTMLElement.prototype.releasePointerCapture ??= jest.fn()
})

beforeEach(() => {
  for (const method of Object.values(api))
    method.mockReset()
  listMembers.mockReset().mockResolvedValue(memberPage())
  mockLicense.mockReturnValue({
    data: { status: LicenseStatusEnum.ACTIVE },
  } as ReturnType<typeof useLicenseStatus>)
  api.listProviders.mockResolvedValue({ providers: ['IM_PROVIDER_SLACK'] })
  const channel = {
    id: 'channel-14',
    provider: 'IM_PROVIDER_SLACK',
    displayIdentifier: 'slack-app',
    configVersion: '1',
    status: 'IM_CHANNEL_STATUS_CONNECTED',
  } as const
  api.listChannels.mockResolvedValue({ channels: [channel] })
  api.getChannel.mockResolvedValue({
    summary: channel,
    credentials: { slack: { clientId: 'slack-app' } },
  })
  api.getLatestSyncRun.mockRejectedValue({ reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND' })
  api.listIdentities.mockResolvedValue({
    data: [identity],
    page: 1,
    limit: 20,
    total: 1,
  })
})

async function renderMembers() {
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
        member,
      },
    },
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const result = render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}><MemberPage /></I18nextProvider>
    </QueryClientProvider>,
  )
  return {
    ...result,
    client,
  }
}

function memberRow(email: string) {
  return within(screen.getByText(email).closest('tr')!)
}

async function openIdentityDialog(user: ReturnType<typeof userEvent.setup>, email: string) {
  await user.click(memberRow(email).getByRole('button', { name: 'Open menu' }))
  const changeIdentity = await screen.findByRole('menuitem', { name: 'Change IM identity' })
  expect(changeIdentity).not.toHaveAttribute('aria-disabled', 'true')
  await user.click(changeIdentity)
  return within(await screen.findByRole('dialog', { name: 'Change IM identity' }))
}

test('scopes the member name and email tooltip to the Name cell', async () => {
  const user = userEvent.setup()
  mockLicense.mockReturnValue({
    data: { status: LicenseStatusEnum.OVER_LIMIT },
  } as ReturnType<typeof useLicenseStatus>)
  await renderMembers()
  const email = await screen.findByText('bound@example.com')
  const status = memberRow('bound@example.com').getByRole('cell', { name: 'active' })

  await user.hover(email)
  const tooltip = await screen.findByRole('tooltip')
  expect(tooltip).toHaveTextContent('Morgan')
  expect(tooltip).toHaveTextContent('bound@example.com')

  await user.hover(status)
  await waitFor(() => expect(screen.queryByRole('tooltip')).not.toBeInTheDocument())
})

test('opens joined groups with keyboard focus on the Edit action', async () => {
  const user = userEvent.setup()
  mockLicense.mockReturnValue({
    data: { status: LicenseStatusEnum.OVER_LIMIT },
  } as ReturnType<typeof useLicenseStatus>)
  listMembers.mockResolvedValue({
    ...memberPage(),
    data: [{
      ...row(boundAccountId, 'bound@example.com'),
      groups: [
        {
          id: 'g-1',
          name: 'Engineering',
        },
        {
          id: 'g-2',
          name: 'Operations',
        },
        {
          id: 'g-3',
          name: 'Security',
        },
      ],
    }],
  })
  await renderMembers()
  await screen.findByText('bound@example.com')

  const trigger = memberRow('bound@example.com').getByRole('button', { name: /Engineering/ })
  trigger.focus()
  await user.keyboard('{Enter}')

  const dialog = within(await screen.findByRole('dialog', { name: 'Joined Groups' }))
  expect(dialog.getByText('Security')).toBeInTheDocument()
  await waitFor(() => expect(dialog.getByRole('button', { name: 'Edit' })).toHaveFocus())
})

test('uses each Account ID to show its default channel and opens an unbound member by Contact ID', async () => {
  const user = userEvent.setup()
  const contact = {
    id: unboundContactId,
    name: 'Morgan',
    email: 'unbound@example.com',
  }
  api.getContact.mockResolvedValue({
    contact,
    imBindingDetails: [],
  })
  api.setBinding.mockImplementation(async () => {
    listMembers.mockResolvedValue(memberPage([slackBinding]))
    return { contact }
  })

  await renderMembers()
  await screen.findByText('unbound@example.com')
  expect(memberRow('bound@example.com').getByRole('img', { name: 'Slack' })).toBeVisible()
  expect(memberRow('unbound@example.com').getByRole('img', { name: 'Email' })).toBeVisible()
  expect(memberRow('unbound@example.com').queryByRole('img', { name: 'Slack' })).not.toBeInTheDocument()
  expect(api.getContact).not.toHaveBeenCalled()
  expect(api.listIdentities).not.toHaveBeenCalled()

  const editor = await openIdentityDialog(user, 'unbound@example.com')
  expect(api.getContact).toHaveBeenCalledWith(unboundContactId)
  expect(editor.queryByRole('button', { name: 'Unbind IM identity' })).not.toBeInTheDocument()
  await user.click(editor.getByRole('button', { name: 'IM Contact: Select an identity' }))
  await user.type(await screen.findByRole('combobox', { name: 'Search synced Slack users' }), 'morgan')
  await waitFor(() => expect(api.listIdentities).toHaveBeenCalledWith({
    page: 1,
    limit: 20,
    keyword: 'morgan',
  }))
  await user.click(await screen.findByRole('option', { name: /morgan@slack.example/i }))
  expect(api.setBinding).not.toHaveBeenCalled()
  await user.click(editor.getByRole('button', { name: 'Save' }))

  await waitFor(() => expect(memberRow('unbound@example.com').getByRole('img', { name: 'Slack' })).toBeVisible())
  expect(api.setBinding).toHaveBeenCalledWith(unboundContactId, identity.id)
  expect(memberRow('bound@example.com').getByRole('img', { name: 'Slack' })).toBeVisible()
  await waitFor(() => expect(memberRow('unbound@example.com').getByRole('button', { name: 'Open menu' })).toHaveFocus())
})

test('retries failed binding changes and clears the member summary when unbound', async () => {
  const user = userEvent.setup()
  const contact = {
    id: unboundContactId,
    name: 'Morgan',
    email: 'unbound@example.com',
  }
  const oldIdentity = {
    id: 'previous-identity',
    providerUserId: 'slack-user-34',
    displayName: 'Morgan Previous',
  }
  const newBinding: ContactIMBinding = {
    ...slackBinding,
    id: 'replacement-binding',
  }

  function mockBoundContact(binding: ContactIMBinding, currentIdentity: typeof oldIdentity) {
    listMembers.mockResolvedValue(memberPage([binding]))
    api.getContact.mockResolvedValue({
      contact: {
        ...contact,
        imBindings: [{
          id: binding.id!,
          provider: 'IM_PROVIDER_SLACK',
        }],
      },
      imBindingDetails: [{
        id: binding.id!,
        provider: 'IM_PROVIDER_SLACK',
        identity: currentIdentity,
      }],
    })
  }

  mockBoundContact(slackBinding, oldIdentity)
  api.setBinding.mockRejectedValueOnce(new Error('Temporarily unavailable')).mockImplementation(async () => {
    mockBoundContact(newBinding, identity)
    return { contact }
  })
  api.deleteBinding.mockRejectedValueOnce(new Error('Temporarily unavailable')).mockImplementation(async () => {
    api.getContact.mockResolvedValue({
      contact,
      imBindingDetails: [],
    })
    listMembers.mockResolvedValue(memberPage())
    return {}
  })

  await renderMembers()
  await screen.findByText('unbound@example.com')
  const editor = await openIdentityDialog(user, 'unbound@example.com')
  await user.click(editor.getByRole('button', { name: 'IM Contact: Morgan Previous' }))
  await user.click(await screen.findByRole('option', { name: /morgan@slack.example/i }))
  await user.click(editor.getByRole('button', { name: 'Save' }))
  expect(await editor.findByRole('alert')).toHaveTextContent(contacts['changeIdentity.saveError'])
  expect(editor.getByRole('button', { name: 'IM Contact: Morgan Slack' })).toBeVisible()
  await user.click(editor.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(api.setBinding).toHaveBeenCalledTimes(2)
  expect(api.setBinding).toHaveBeenLastCalledWith(unboundContactId, identity.id)

  const reopened = await openIdentityDialog(user, 'unbound@example.com')
  expect(reopened.getByRole('button', { name: 'IM Contact: Morgan Slack' })).toBeVisible()
  const unbind = reopened.getByRole('button', { name: 'Unbind IM identity' })
  await user.click(unbind)
  expect(await reopened.findByRole('alert')).toHaveTextContent(contacts['changeIdentity.unbindError'])
  await user.click(unbind)
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(api.deleteBinding).toHaveBeenCalledWith(unboundContactId)
  expect(memberRow('unbound@example.com').queryByRole('img', { name: 'Slack' })).not.toBeInTheDocument()
  expect(memberRow('bound@example.com').getByRole('img', { name: 'Slack' })).toBeVisible()
})

test('keeps Members email search, filters, reverse order and server pagination', async () => {
  const user = userEvent.setup()
  await renderMembers()
  await screen.findByText('unbound@example.com')
  expect(listMembers).toHaveBeenLastCalledWith({
    email: '',
    groupName: '',
    workspaceId: '',
    status: 'active',
    reverse: true,
    pageNumber: 1,
    resultsPerPage: 10,
  })

  await user.type(screen.getByPlaceholderText('Member email'), 'morgan@example.com')
  await user.type(screen.getByPlaceholderText('Group name'), 'support')
  await user.type(screen.getByPlaceholderText('Workspace ID'), 'workspace-7')
  await act(() => user.click(screen.getByRole('combobox', { name: '' })))
  const allStatuses = await screen.findByRole('option', { name: 'All' })
  await act(() => user.click(allStatuses))
  await waitFor(() => expect(listMembers).toHaveBeenLastCalledWith({
    email: 'morgan@example.com',
    groupName: 'support',
    workspaceId: 'workspace-7',
    reverse: true,
    pageNumber: 1,
    resultsPerPage: 10,
  }))

  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() => expect(listMembers).toHaveBeenLastCalledWith({
    email: 'morgan@example.com',
    groupName: 'support',
    workspaceId: 'workspace-7',
    reverse: true,
    pageNumber: 2,
    resultsPerPage: 10,
  }))
})

test('keeps member management available in over-limit mode without loading IM APIs', async () => {
  const user = userEvent.setup()
  mockLicense.mockReturnValue({
    data: { status: LicenseStatusEnum.OVER_LIMIT },
  } as ReturnType<typeof useLicenseStatus>)

  await renderMembers()
  await screen.findByText('bound@example.com')
  expect(screen.queryByRole('columnheader', { name: 'Notification Channels' })).not.toBeInTheDocument()
  await user.click(memberRow('bound@example.com').getByRole('button', { name: 'Open menu' }))
  expect(screen.getByRole('menuitem', { name: 'Edit' })).toBeEnabled()
  expect(screen.queryByRole('menuitem', { name: 'Change IM identity' })).not.toBeInTheDocument()
  expect(api.listProviders).not.toHaveBeenCalled()
  expect(api.listChannels).not.toHaveBeenCalled()
})

test('omits the IM action if the response does not include a Contact ID for the member', async () => {
  const user = userEvent.setup()
  listMembers.mockResolvedValue({
    ...memberPage(),
    imContactsByAccountId: undefined,
  })

  await renderMembers()
  await screen.findByText('bound@example.com')
  expect(memberRow('bound@example.com').getByRole('img', { name: 'Email' })).toBeVisible()
  await user.click(memberRow('bound@example.com').getByRole('button', { name: 'Open menu' }))
  expect(screen.queryByRole('menuitem', { name: 'Change IM identity' })).not.toBeInTheDocument()
  expect(api.getContact).not.toHaveBeenCalled()
})

test('a failed Contact detail stays on the Members page and can be retried', async () => {
  const user = userEvent.setup()
  api.getContact.mockRejectedValueOnce(new Error('Unavailable')).mockResolvedValue({
    contact: {
      id: boundContactId,
      name: 'Morgan',
      email: 'bound@example.com',
    },
    imBindingDetails: [],
  })

  await renderMembers()
  await screen.findByText('bound@example.com')
  await user.click(memberRow('bound@example.com').getByRole('button', { name: 'Open menu' }))
  await user.click(await screen.findByRole('menuitem', { name: 'Change IM identity' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(contacts.loadError)
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await openIdentityDialog(user, 'bound@example.com')
  expect(api.getContact.mock.calls).toEqual([[boundContactId], [boundContactId]])
})
