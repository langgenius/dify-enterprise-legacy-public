import type { PropsWithChildren } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { AccessPolicyScope } from '../access-policy'
import {
  useAccessPolicyPermissionCatalog,
  useAccessPolicyTemplates,
  useCopyAccessPolicyTemplate,
  useCreateAccessPolicyTemplate,
  useDeleteAccessPolicyTemplate,
  useUpdateAccessPolicyTemplate,
} from '../access-policy'
import { request } from '../base'

jest.mock('../base', () => ({ request: jest.fn() }))
const mockRequest = jest.mocked(request)

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  function wrapper({ children }: PropsWithChildren) {
    return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  }
  return {
    queryClient,
    wrapper,
  }
}

const resources: [AccessPolicyScope, string, string][] = [
  ['agent', 'agent', 'GetAgentRolePermissionCatalog'],
  ['app', 'app', 'GetAppRolePermissionCatalog'],
  ['knowledge', 'dataset', 'GetDatasetRolePermissionCatalog'],
]

describe('access policy resource scopes', () => {
  beforeEach(() => mockRequest.mockReset())

  it('reports loading before the permission catalog responds', () => {
    mockRequest.mockImplementation(() => new Promise(() => {}))

    const { result } = renderHook(() => useAccessPolicyPermissionCatalog('agent'), setup())

    expect(result.current.isLoading).toBe(true)
    expect(result.current.data).toBeUndefined()
  })

  it.each(resources)('loads the %s permission catalog', async (scope, resourceType, method) => {
    const response = {
      groups: [{
        groupKey: resourceType,
        permissions: [{ key: `${resourceType}.acl.preview` }],
      }],
    }
    mockRequest.mockResolvedValue(response)
    const { result } = renderHook(() => useAccessPolicyPermissionCatalog(scope), setup())

    await waitFor(() => expect(result.current.data).toEqual(response))
    expect(mockRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        path: `v1/dashboard/api/rbac/role-permissions/catalog/${resourceType}`,
        method: 'GET',
      }),
      {
        service: 'EnterpriseRBAC',
        method,
      },
    )
  })

  it.each(resources)('lists %s permission sets with their resource type', async (scope, resourceType) => {
    mockRequest.mockResolvedValue({
      data: [{
        id: 'policy-1',
        resourceType,
      }],
    })
    const { result } = renderHook(() => useAccessPolicyTemplates(scope, 'en'), setup())

    await waitFor(() => expect(result.current.data.data).toHaveLength(1))
    expect(mockRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        path: 'v1/dashboard/api/rbac/access-policy-templates',
        params: expect.objectContaining({
          resource_type: resourceType,
          language: 'en',
        }),
      }),
      expect.any(Object),
    )
  })

  it.each(['create', 'update', 'copy', 'delete'] as const)('%s refreshes Agent policies without invalidating App or Knowledge policies', async (operation) => {
    const { queryClient, wrapper } = setup()
    for (const [scope] of resources)
      queryClient.setQueryData(['access-policy-templates', scope, 'en'], { data: [] })
    mockRequest.mockResolvedValue({
      id: 'policy-1',
      resourceType: 'agent',
    })
    const { result } = renderHook(() => ({
      create: useCreateAccessPolicyTemplate(),
      update: useUpdateAccessPolicyTemplate(),
      copy: useCopyAccessPolicyTemplate(),
      delete: useDeleteAccessPolicyTemplate(),
    }), { wrapper })
    const details = {
      name: 'Agent editor',
      description: 'Edit agents',
      permissionKeys: ['agent.acl.edit'],
    }
    await act(async () => {
      if (operation === 'create') {
        await result.current.create.mutateAsync({
          ...details,
          resourceType: 'agent',
        })
      }
      else if (operation === 'update') {
        await result.current.update.mutateAsync({
          ...details,
          id: 'policy-1',
        })
      }
      else if (operation === 'copy') {
        await result.current.copy.mutateAsync({
          id: 'policy-1',
          language: 'ja',
        })
      }
      else {
        await result.current.delete.mutateAsync({
          id: 'policy-1',
          scope: 'agent',
        })
      }
    })

    expect(queryClient.getQueryState(['access-policy-templates', 'agent', 'en'])?.isInvalidated).toBe(true)
    expect(queryClient.getQueryState(['access-policy-templates', 'app', 'en'])?.isInvalidated).toBe(false)
    expect(queryClient.getQueryState(['access-policy-templates', 'knowledge', 'en'])?.isInvalidated).toBe(false)
    const mutation = mockRequest.mock.calls[0]![0]
    if (operation === 'create' || operation === 'update') {
      expect(JSON.parse(mutation.body as string)).toEqual({
        ...(operation === 'create' && { resource_type: 'agent' }),
        name: details.name,
        description: details.description,
        permission_keys: details.permissionKeys,
      })
    }
    if (operation === 'copy')
      expect(mutation.path).toBe('v1/dashboard/api/rbac/access-policy-templates/items/policy-1/copy?language=ja')
    expect(mutation.method).toBe({
      create: 'POST',
      update: 'PUT',
      copy: 'POST',
      delete: 'DELETE',
    }[operation])
  })
})
