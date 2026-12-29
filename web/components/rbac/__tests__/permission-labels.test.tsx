import type { ReactElement } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import enCommon from '@/i18n/en-US/common.json'
import enRbac from '@/i18n/en-US/rbac.json'
import jaRbac from '@/i18n/ja-JP/rbac.json'
import zhRbac from '@/i18n/zh-Hans/rbac.json'
import { request } from '@/services/base'
import type { Role } from '@/types/rbac'
import { CreateAccessPolicySetDialog } from '../access-policy/create-access-policy-set-dialog'
import { CreateRoleDialog } from '../roles/create-role-dialog'

jest.mock('@/services/base', () => ({ request: jest.fn() }))

const mockRequest = jest.mocked(request)
const resources = {
  'en-US': {
    common: enCommon,
    rbac: enRbac,
  },
  'ja-JP': { rbac: jaRbac },
  'zh-Hans': { rbac: zhRbac },
}
const catalog = {
  groups: [{
    groupKey: 'app',
    groupName: 'Application',
    permissions: [
      {
        key: 'app.acl.view_layout',
        name: 'Read-only layout',
      },
      {
        key: 'app.acl.preview',
        name: 'Preview apps',
      },
      {
        key: 'app.catalog_only',
        name: 'Catalog permission',
      },
    ],
  }],
}

function renderLocalizedDialog(dialog: ReactElement, locale: keyof typeof resources) {
  const i18n = createInstance()
  void i18n.init({
    lng: locale,
    fallbackLng: 'en-US',
    defaultNS: 'rbac',
    resources,
    keySeparator: false,
    initAsync: false,
  })
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>{dialog}</I18nextProvider>
    </QueryClientProvider>,
  )
}

const dialogs = [
  {
    name: 'role template dialog',
    render: () => <CreateRoleDialog open templateMode />,
    groupLabelKey: 'createRole.tree.application.title',
    nameLabelKey: 'createRole.name',
    saveMethod: 'CreateRoleTemplate',
  },
  {
    name: 'app permission set dialog',
    render: () => <CreateAccessPolicySetDialog open onOpenChange={jest.fn()} scope="app" />,
    groupLabelKey: 'accessPolicy.permissionSet.app.groupName',
    nameLabelKey: 'accessPolicy.permissionSet.fields.name',
    saveMethod: 'CreateAccessPolicyTemplate',
  },
] as const

const languages = [
  {
    locale: 'en-US',
    viewLayout: 'View app orchestration',
    preview: 'Preview app',
  },
  {
    locale: 'ja-JP',
    viewLayout: 'アプリのオーケストレーションを表示',
    preview: 'アプリをプレビュー',
  },
  {
    locale: 'zh-Hans',
    viewLayout: '查看应用编排',
    preview: '预览应用',
  },
] as const

describe.each(dialogs)('$name', ({ render: dialog, groupLabelKey, nameLabelKey, saveMethod }) => {
  beforeEach(() => {
    mockRequest.mockReset().mockImplementation(async ({ method }) => method === 'GET' ? catalog : { id: 'saved' })
  })

  it.each(languages)('displays and searches workspace labels in $locale and saves the original permission key', async ({ locale, viewLayout, preview }) => {
    const strings = resources[locale].rbac
    renderLocalizedDialog(dialog(), locale)
    const form = within(screen.getByRole('dialog'))

    expect(await form.findByRole('checkbox', { name: viewLayout })).toBeVisible()
    expect(form.getByRole('checkbox', { name: strings[groupLabelKey] })).toBeVisible()
    expect(form.getByRole('checkbox', { name: 'Catalog permission' })).toBeVisible()

    fireEvent.change(form.getByRole('textbox', { name: strings['accessPolicy.permissionSet.searchPlaceholder'] }), {
      target: { value: preview },
    })
    expect(form.queryByRole('checkbox', { name: viewLayout })).not.toBeInTheDocument()
    fireEvent.click(form.getByRole('checkbox', { name: preview }))
    expect(form.getAllByText(preview)).toHaveLength(2)

    fireEvent.change(form.getByRole('textbox', { name: name => name.startsWith(strings[nameLabelKey]) }), {
      target: { value: 'App reviewers' },
    })
    fireEvent.click(form.getByRole('button', { name: strings['createRole.submit'] }))

    await waitFor(() => {
      const submission = mockRequest.mock.calls.find(([, endpoint]) => endpoint.method === saveMethod)?.[0]
      expect(submission?.method).toBe('POST')
      expect(JSON.parse(String(submission?.body))).toMatchObject({
        name: 'App reviewers',
        permission_keys: ['app.acl.preview'],
      })
    })
  })
})

it.each([
  ['en-US', 'Manage notification channels', 'Manage contacts', 'View contacts'],
  ['ja-JP', '通知チャネルを管理', '連絡先を管理', '連絡先を表示'],
  ['zh-Hans', '管理通知渠道', '管理联系人', '查看联系人'],
] as const)('shows HITL permissions in %s and saves a contact-view-only role template', async (locale, manageChannels, manageContacts, viewContacts) => {
  const workspaceGroup = {
    groupKey: 'workspace',
    permissions: [{ key: 'channel.manage' }, { key: 'contact.manage' }, { key: 'contact.view' }],
  }
  mockRequest.mockReset().mockImplementation(async (_, { method }) =>
    method === 'GetRolePermissionCatalog' ? { groups: [workspaceGroup] } : { id: 'saved' })

  const strings = resources[locale].rbac
  renderLocalizedDialog(<CreateRoleDialog open templateMode />, locale)
  const form = within(screen.getByRole('dialog'))
  expect(await form.findByRole('checkbox', { name: manageChannels })).toBeVisible()
  expect(form.getByRole('checkbox', { name: manageContacts })).toBeVisible()
  fireEvent.change(form.getByRole('textbox', { name: strings['accessPolicy.permissionSet.searchPlaceholder'] }), {
    target: { value: viewContacts },
  })
  expect(form.queryByRole('checkbox', { name: manageContacts })).not.toBeInTheDocument()
  fireEvent.click(form.getByRole('checkbox', { name: viewContacts }))
  fireEvent.change(form.getByRole('textbox', { name: strings['createRole.name'] }), { target: { value: 'Contact readers' } })
  fireEvent.click(form.getByRole('button', { name: strings['createRole.submit'] }))

  await waitFor(() => {
    const submission = mockRequest.mock.calls.find(([, endpoint]) => endpoint.method === 'CreateRoleTemplate')?.[0]
    expect(JSON.parse(String(submission?.body))).toMatchObject({ permission_keys: ['contact.view'] })
  })
})

describe('IP policy permissions in workspace role templates', () => {
  const role: Role = {
    id: 'operators',
    name: 'Operators',
    description: '',
    roleTag: '',
    permissions: [],
    permissionKeys: ['ip_policy.view', 'workspace.member.manage'],
  }
  const workspaceCatalog = {
    groups: [{
      groupKey: 'workspace',
      permissions: [
        { key: 'workspace.member.manage' },
        {
          key: 'ip_policy.view',
          name: 'View IP Policies',
        },
        {
          key: 'ip_policy.manage',
          name: 'Create, Edit and Delete IP Policies',
        },
      ],
    }],
  }

  beforeEach(() => {
    mockRequest.mockReset().mockImplementation(async (_, { method }) => {
      if (method === 'GetRolePermissionCatalog')
        return workspaceCatalog
      if (method === 'GetRoleTemplate')
        return { role }
      return role
    })
  })

  it('excludes IP policies from the permission tree, search, and group selection', async () => {
    renderLocalizedDialog(<CreateRoleDialog open templateMode />, 'en-US')
    const form = within(screen.getByRole('dialog'))
    expect(await form.findByRole('checkbox', { name: 'Manage members' })).toBeVisible()
    expect(form.queryAllByRole('checkbox', { name: /IP Policies/i })).toHaveLength(0)

    const search = form.getByRole('textbox', { name: 'Search permissions…' })
    fireEvent.change(search, { target: { value: 'IP Policies' } })
    expect(form.getByText('No matching permissions')).toBeVisible()
    fireEvent.change(search, { target: { value: '' } })
    fireEvent.click(form.getByRole('checkbox', { name: 'Workspace' }))
    fireEvent.change(form.getByRole('textbox', { name: 'Role Name' }), { target: { value: 'Member managers' } })
    fireEvent.click(form.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => {
      const submission = mockRequest.mock.calls.find(([, endpoint]) => endpoint.method === 'CreateRoleTemplate')?.[0]
      expect(submission?.method).toBe('POST')
      expect(JSON.parse(String(submission?.body))).toMatchObject({ permission_keys: ['workspace.member.manage'] })
    })
  })

  it('hides previously granted IP policies and preserves them when deselecting a group', async () => {
    renderLocalizedDialog(<CreateRoleDialog open templateMode mode="detail" initialRole={role} />, 'en-US')
    const form = within(screen.getByRole('dialog'))
    const group = await form.findByRole('checkbox', { name: 'Workspace' })
    expect(group).toBeChecked()
    expect(form.queryAllByText(/IP Policies|ip_policy\./i)).toHaveLength(0)

    fireEvent.click(group)
    fireEvent.click(form.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const submission = mockRequest.mock.calls.find(([, endpoint]) => endpoint.method === 'UpdateRoleTemplate')?.[0]
      expect(submission?.method).toBe('PUT')
      expect(JSON.parse(String(submission?.body))).toMatchObject({ permission_keys: ['ip_policy.view'] })
    })
  })
})
