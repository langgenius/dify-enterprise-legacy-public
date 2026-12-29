import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import rbac from '@/i18n/en-US/rbac.json'
import type { AccessPolicyTemplate, PermissionCatalogGroup } from '@/types/rbac'
import { ResourceDefaultAccessControl } from '../resource-default-access-control'

const mockCreateAccessPolicy = jest.fn()
const mockUpdateAccessPolicy = jest.fn()
const mockCopyAccessPolicy = jest.fn()
const mockDeleteAccessPolicy = jest.fn()
const mockReplaceRoleBindings = jest.fn()
let mockLocale = 'en-US'

const policies: Record<string, AccessPolicyTemplate[]> = {
  agent: [
    {
      id: 'agent-full-access',
      policyKey: 'agent.full_access',
      name: 'Full Control',
      description: 'Full Agent control',
      isBuiltin: true,
      resourceType: 'agent',
    },
    {
      id: 'agent-can-edit',
      policyKey: 'agent.can_edit',
      name: 'Edit Content',
      description: 'Edit Agents',
      isBuiltin: true,
      resourceType: 'agent',
    },
    {
      id: 'agent-can-preview',
      policyKey: 'agent.can_preview',
      name: 'View Agent Basic Info',
      description: 'View Agents',
      isBuiltin: true,
      resourceType: 'agent',
    },
    {
      id: 'agent-can-view-access-point',
      policyKey: 'agent.can_view_access_point',
      name: 'View Access Points',
      description: 'View Agent access points',
      isBuiltin: true,
      resourceType: 'agent',
    },
  ],
  app: [],
  knowledge: [],
}

const agentCatalog: PermissionCatalogGroup[] = [{
  groupKey: 'agent',
  groupName: 'Agent permissions',
  permissions: [
    {
      key: 'agent.acl.preview',
      name: 'View Agent basic info',
    },
    {
      key: 'agent.acl.edit',
      name: 'Edit Agent info and configuration',
    },
  ],
}]

jest.mock('@/context/i18n', () => ({
  useI18N: () => ({ locale: mockLocale }),
}))

jest.mock('@/services/access-policy', () => ({
  accessPolicyResourceTypeMap: {
    agent: 'agent',
    app: 'app',
    knowledge: 'dataset',
  },
  useAccessPolicyPermissionCatalog: (scope: string) => ({
    data: { groups: scope === 'agent' ? agentCatalog : [] },
    isError: false,
    isLoading: false,
  }),
  useAccessPolicyTemplateRoleBindings: () => ({ data: new Map() }),
  useAccessPolicyTemplates: (scope: string) => ({
    data: { data: policies[scope] ?? [] },
  }),
  useCopyAccessPolicyTemplate: () => ({ mutateAsync: mockCopyAccessPolicy }),
  useCreateAccessPolicyTemplate: () => ({
    isPending: false,
    mutateAsync: mockCreateAccessPolicy,
  }),
  useDeleteAccessPolicyTemplate: () => ({ mutateAsync: mockDeleteAccessPolicy }),
  useReplaceAccessPolicyTemplateRoleBindings: () => ({ mutateAsync: mockReplaceRoleBindings }),
  useUpdateAccessPolicyTemplate: () => ({
    isPending: false,
    mutateAsync: mockUpdateAccessPolicy,
  }),
}))

function renderAccessControl() {
  const i18n = createInstance()
  void i18n.init({
    lng: 'en-US',
    defaultNS: 'rbac',
    resources: { 'en-US': { rbac } },
    keySeparator: false,
    initAsync: false,
  })

  render(<I18nextProvider i18n={i18n}><ResourceDefaultAccessControl /></I18nextProvider>)
}

describe('ResourceDefaultAccessControl Agent permission sets', () => {
  beforeEach(() => {
    mockLocale = 'en-US'
    mockCopyAccessPolicy.mockReset().mockResolvedValue({})
    mockCreateAccessPolicy.mockReset().mockResolvedValue({
      id: 'custom-agent-policy',
      name: 'Support Agent editors',
      description: 'Can edit support Agents',
      permissionKeys: ['agent.acl.edit'],
      resourceType: 'agent',
    })
  })

  it('shows Agent presets alongside App and Knowledge permission sets', () => {
    renderAccessControl()

    expect(screen.getByRole('tab', { name: 'App permission sets' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Knowledge base permission sets' })).toBeInTheDocument()

    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Agent permission sets' }), {
      button: 0,
      ctrlKey: false,
    })

    const agentPanel = screen.getByRole('tabpanel', { name: 'Agent permission sets' })
    expect(within(agentPanel).getAllByRole('heading', { level: 3 }).map(heading => heading.textContent)).toEqual([
      'Full Control',
      'Edit Content',
      'View Agent Basic Info',
      'View Access Points',
    ])
    expect(screen.getByRole('button', { name: 'Create agent permission set' })).toBeInTheDocument()
  })

  it('creates an Agent permission set from the Agent tab', async () => {
    renderAccessControl()

    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Agent permission sets' }), {
      button: 0,
      ctrlKey: false,
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create agent permission set' }))

    expect(screen.getByRole('dialog')).toHaveAccessibleName('Create agent access permission set')
    fireEvent.change(screen.getByRole('textbox', { name: /Permission set name/ }), {
      target: { value: 'Support Agent editors' },
    })
    fireEvent.change(screen.getByRole('textbox', { name: 'Description' }), {
      target: { value: 'Can edit support Agents' },
    })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Edit agent information and configuration' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(mockCreateAccessPolicy).toHaveBeenCalledWith({
      description: 'Can edit support Agents',
      name: 'Support Agent editors',
      permissionKeys: ['agent.acl.edit'],
      resourceType: 'agent',
    }))
  })

  it.each([
    ['ja-JP', 'ja'],
    ['zh-Hans', 'zh'],
    ['fr-FR', 'en'],
  ])('sends the template language for %s when copying a permission set', async (locale, language) => {
    mockLocale = locale
    renderAccessControl()

    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Agent permission sets' }), {
      button: 0,
      ctrlKey: false,
    })
    fireEvent.keyDown(screen.getAllByRole('button', { name: 'More actions' })[1]!, { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: rbac['accessPolicy.action.copy'] }))

    await waitFor(() => expect(mockCopyAccessPolicy).toHaveBeenCalledWith({
      id: 'agent-can-edit',
      language,
    }))
  })

  it('requires at least one Agent permission before creating a permission set', async () => {
    renderAccessControl()

    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Agent permission sets' }), {
      button: 0,
      ctrlKey: false,
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create agent permission set' }))
    fireEvent.change(screen.getByRole('textbox', { name: /Permission set name/ }), {
      target: { value: 'Agent viewers' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Select at least one permission',
    )
    expect(mockCreateAccessPolicy).not.toHaveBeenCalled()
  })
})
