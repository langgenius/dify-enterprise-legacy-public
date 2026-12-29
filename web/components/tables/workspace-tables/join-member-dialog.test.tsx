import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { JoinWorkspaceReq } from '@/server/api/enterprise'
import { request } from '@/services/base'
import { DatasetAttr } from '@/types/common'
import JoinMemberDialog from './join-member-dialog'
import { useWorkspaceStore } from './store'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
jest.mock('@/services/base', () => {
  // The generated clients bind fetch at initialization in JSDOM.
  globalThis.fetch ??= jest.fn()
  return { request: jest.fn() }
})

const mockRequest = jest.mocked(request)
const originalScrollIntoView = Element.prototype.scrollIntoView
const workspace = {
  id: 'workspace-id',
  name: 'Workspace',
  status: 'normal',
  createdAt: undefined,
  owner: undefined,
}

function renderDialog() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <JoinMemberDialog open setOpen={jest.fn()} />
    </QueryClientProvider>,
  )
  return queryClient
}

function submitDialog() {
  fireEvent.change(screen.getByPlaceholderText('join.emailPlaceholder'), {
    target: { value: 'member@example.com' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'save' }))
}

function expectJoin(assignment: Partial<Pick<JoinWorkspaceReq, 'role' | 'rbacRole'>>) {
  return waitFor(() => expect(mockRequest).toHaveBeenLastCalledWith({
    path: 'v1/dashboard/api/workspaces/workspace-id/member',
    method: 'POST',
    body: JSON.stringify({
      email: 'member@example.com',
      id: workspace.id,
      ...assignment,
    }),
  }, {
    service: 'EnterpriseWorkspace',
    method: 'JoinWorkspace',
  }))
}

beforeEach(() => {
  mockRequest.mockReset()
  Element.prototype.scrollIntoView = jest.fn()
  useWorkspaceStore.setState({ workspace })
})

afterEach(() => {
  document.body.removeAttribute(DatasetAttr.RBAC_ENABLED)
  Element.prototype.scrollIntoView = originalScrollIntoView
  useWorkspaceStore.setState({ workspace: null })
})

it.each(['normal', 'editor', 'admin'])('submits the selected built-in %s tag and UUID', async (roleTag) => {
  mockRequest.mockResolvedValueOnce({
    data: [
      {
        id: 'owner-id',
        name: 'Owner',
        roleTag: 'owner',
        isBuiltin: true,
      },
      {
        id: 'custom-id',
        name: 'Custom role',
      },
      {
        id: 'builtin-id',
        name: 'Built-in role',
        roleKey: roleTag,
        roleTag,
        isBuiltin: true,
      },
    ],
  })
  mockRequest.mockResolvedValueOnce({})
  renderDialog()

  const roleSelect = screen.getByRole('combobox')
  await waitFor(() => expect(roleSelect).toHaveTextContent('Custom role'))
  fireEvent.keyDown(roleSelect, { key: 'ArrowDown' })
  expect(screen.queryByRole('option', { name: 'Owner' })).toBeNull()
  fireEvent.keyDown(screen.getByRole('option', { name: `presetRoles.${roleTag}.name` }), { key: 'Enter' })
  submitDialog()

  await expectJoin({
    role: roleTag,
    rbacRole: 'builtin-id',
  })
})

it.each([
  ['custom role', undefined, false],
  ['custom role with admin tag', 'admin', false],
  ['record without built-in marker', 'admin', undefined],
  ['dataset operator', 'dataset_operator', true],
  ['no access', 'no_access', true],
  ['unrecognized case', 'Admin', true],
])('submits %s using its UUID only', async (name, roleTag, isBuiltin) => {
  mockRequest.mockResolvedValueOnce({
    data: [{
      id: 'rbac-role-id',
      name,
      roleTag,
      isBuiltin,
    }],
  })
  mockRequest.mockResolvedValueOnce({})
  renderDialog()

  await waitFor(() => expect(screen.getByRole('combobox')).toHaveTextContent(name))
  submitDialog()

  await expectJoin({ rbacRole: 'rbac-role-id' })
})

it.each(['false', 'off', 'no', 'n'])('adds a legacy role without querying RBAC for %s', async (value) => {
  document.body.setAttribute(DatasetAttr.RBAC_ENABLED, value)
  mockRequest.mockResolvedValueOnce({})
  renderDialog()

  const roleSelect = screen.getByRole('combobox')
  expect(roleSelect).toHaveTextContent('join.roleNormal')
  fireEvent.keyDown(roleSelect, { key: 'ArrowDown' })
  fireEvent.keyDown(screen.getByRole('option', { name: 'join.roleEditor' }), { key: 'Enter' })
  submitDialog()

  await expectJoin({ role: 'editor' })
  expect(mockRequest).toHaveBeenCalledTimes(1)
})

it('requires another selection when the selected custom role is removed', async () => {
  document.body.setAttribute(DatasetAttr.RBAC_ENABLED, 'true')
  const admin = {
    id: 'admin-id',
    name: 'Admin',
    roleTag: 'admin',
    isBuiltin: true,
  }
  mockRequest.mockResolvedValueOnce({
    data: [
      admin,
      {
        id: 'custom-id',
        name: 'Custom',
      },
    ],
  })
  const client = renderDialog()

  const roleSelect = screen.getByRole('combobox')
  await waitFor(() => expect(roleSelect).toHaveTextContent('Admin'))
  fireEvent.keyDown(roleSelect, { key: 'ArrowDown' })
  fireEvent.keyDown(screen.getByRole('option', { name: 'Custom' }), { key: 'Enter' })
  fireEvent.change(screen.getByPlaceholderText('join.emailPlaceholder'), {
    target: { value: 'member@example.com' },
  })

  mockRequest.mockResolvedValueOnce({ data: [admin] })
  await act(async () => {
    await client.refetchQueries({ queryKey: ['roles'] })
  })
  expect(await screen.findByText('join.roleUnavailable')).toBeVisible()
  expect(screen.getByRole('combobox')).toHaveAttribute('aria-invalid', 'true')
  const save = screen.getByRole('button', { name: 'save' })
  expect(save).toBeDisabled()
  fireEvent.click(save)
  expect(mockRequest).toHaveBeenCalledTimes(2)

  mockRequest.mockResolvedValueOnce({})
  fireEvent.keyDown(screen.getByRole('combobox'), { key: 'ArrowDown' })
  fireEvent.keyDown(screen.getByRole('option', { name: 'Admin' }), { key: 'Enter' })
  expect(screen.queryByText('join.roleUnavailable')).not.toBeInTheDocument()
  fireEvent.click(save)
  await expectJoin({
    role: 'admin',
    rbacRole: 'admin-id',
  })
})

it('does not fetch roles while closed even when a workspace is selected, and fetches once opened', async () => {
  document.body.setAttribute(DatasetAttr.RBAC_ENABLED, 'true')
  mockRequest.mockResolvedValueOnce({
    data: [{
      id: 'editor-id',
      name: 'Editor',
      roleKey: 'editor',
      roleTag: 'editor',
      isBuiltin: true,
    }],
  })
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const setOpen = jest.fn()
  const { rerender } = render(
    <QueryClientProvider client={queryClient}>
      <JoinMemberDialog open={false} setOpen={setOpen} />
    </QueryClientProvider>,
  )

  expect(mockRequest).not.toHaveBeenCalled()

  // Simulates another row action (e.g. Transfer Owner) updating shared workspace state while JoinMemberDialog stays closed.
  act(() => {
    useWorkspaceStore.setState({
      workspace: {
        ...workspace,
        id: 'other-workspace-id',
        name: 'Other Workspace',
      },
    })
  })
  expect(mockRequest).not.toHaveBeenCalled()

  rerender(
    <QueryClientProvider client={queryClient}>
      <JoinMemberDialog open setOpen={setOpen} />
    </QueryClientProvider>,
  )

  await waitFor(() => expect(mockRequest).toHaveBeenCalledTimes(1))
  expect(mockRequest).toHaveBeenCalledWith(
    expect.objectContaining({
      path: 'v1/dashboard/api/rbac/roles',
      method: 'GET',
      params: expect.objectContaining({
        workspace_id: 'other-workspace-id',
      }),
    }),
    {
      service: 'EnterpriseRBAC',
      method: 'ListRoles',
    },
  )
})
