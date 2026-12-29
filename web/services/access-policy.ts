import type {
  AccessPolicyTemplate,
  AccessPolicyTemplateRoleBindingsGroup,
  BatchListAccessPolicyTemplateRoleBindingsReply,
  CreateAccessPolicyTemplateReq,
  DeleteAccessPolicyTemplateReply,
  DeleteAccessPolicyTemplateReq,
  GetRolePermissionCatalogReply,
  ListAccessPolicyTemplateRoleBindingsReply,
  ListAccessPolicyTemplatesReply,
  UpdateAccessPolicyTemplateReq,
} from '@/types/rbac'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { request } from './base'
import type { AccessControlTemplateLanguage } from '@/i18n'

export type AccessPolicyScope = 'app' | 'knowledge' | 'agent'

type AccessPolicyTemplateRoleBinding = {
  id?: string
  accessPolicyTemplateId?: string
  roleTemplateId?: string
  roleTemplateName?: string
  createdAt?: number
}

const accessPolicyCatalogPathMap: Record<AccessPolicyScope, string> = {
  agent: 'v1/dashboard/api/rbac/role-permissions/catalog/agent',
  app: 'v1/dashboard/api/rbac/role-permissions/catalog/app',
  knowledge: 'v1/dashboard/api/rbac/role-permissions/catalog/dataset',
}

export const accessPolicyResourceTypeMap: Record<AccessPolicyScope, string> = {
  agent: 'agent',
  app: 'app',
  knowledge: 'dataset',
}

const accessPolicyTemplateRoleBindingsPath = (id: string) => `v1/dashboard/api/rbac/access-policy-templates/items/${id}/role-bindings`
const accessPolicyTemplateRoleBindingsBatchPath = 'v1/dashboard/api/rbac/access-policy-templates/role-bindings/batch'

export function useAccessPolicyPermissionCatalog(scope: AccessPolicyScope, enabled = true) {
  return useQuery({
    queryKey: ['access-policy-permission-catalog', scope],
    queryFn: () => request({
      path: accessPolicyCatalogPathMap[scope],
      method: 'GET',
      body: null,
    }, {
      service: 'EnterpriseRBAC',
      method: {
        app: 'GetAppRolePermissionCatalog',
        knowledge: 'GetDatasetRolePermissionCatalog',
        agent: 'GetAgentRolePermissionCatalog',
      }[scope],
    }) as Promise<GetRolePermissionCatalogReply>,
    enabled,
  })
}

export function useAccessPolicyTemplates(scope: AccessPolicyScope, language: AccessControlTemplateLanguage) {
  return useQuery({
    queryKey: ['access-policy-templates', scope, language],
    queryFn: () => request<ListAccessPolicyTemplatesReply>({
      path: 'v1/dashboard/api/rbac/access-policy-templates',
      method: 'GET',
      body: null,
      params: {
        resource_type: accessPolicyResourceTypeMap[scope],
        page_number: 1,
        results_per_page: 100,
        reverse: false,
        language,
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'ListAccessPolicyTemplates',
    }),
    initialData: {
      data: [],
      pagination: undefined,
    },
  })
}

export function useAccessPolicyTemplateRoleBindings(policies: AccessPolicyTemplate[]) {
  return useQuery({
    queryKey: ['access-policy-template-role-bindings', policies.map(policy => policy.id).filter(Boolean)],
    queryFn: async () => {
      const ids = policies.map(policy => policy.id).filter(Boolean) as string[]
      if (ids.length === 0)
        return new Map<string, AccessPolicyTemplateRoleBinding[]>()

      const data = await request<BatchListAccessPolicyTemplateRoleBindingsReply>({
        path: accessPolicyTemplateRoleBindingsBatchPath,
        method: 'POST',
        body: JSON.stringify({
          ids,
        }),
      }, {
        service: 'EnterpriseRBAC',
        method: 'BatchListAccessPolicyTemplateRoleBindings',
      })

      return new Map<string, AccessPolicyTemplateRoleBinding[]>(
        (data.items ?? [])
          .filter((item: AccessPolicyTemplateRoleBindingsGroup) => !!item.accessPolicyTemplateId)
          .map((item: AccessPolicyTemplateRoleBindingsGroup) => [item.accessPolicyTemplateId!, (item.data ?? []) as AccessPolicyTemplateRoleBinding[]] as const),
      )
    },
    enabled: policies.length > 0,
    initialData: new Map<string, AccessPolicyTemplateRoleBinding[]>(),
  })
}

export function useCreateAccessPolicyTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['create-access-policy-template'],
    mutationFn: (params: CreateAccessPolicyTemplateReq) => request<AccessPolicyTemplate>({
      path: 'v1/dashboard/api/rbac/access-policy-templates',
      method: 'POST',
      body: JSON.stringify({
        resource_type: params.resourceType,
        name: params.name,
        description: params.description,
        permission_keys: params.permissionKeys,
      }),
    }, {
      service: 'EnterpriseRBAC',
      method: 'CreateAccessPolicyTemplate',
    }),
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({
        queryKey: ['access-policy-templates', variables.resourceType === 'dataset' ? 'knowledge' : variables.resourceType],
      })
    },
  })
}

export function useUpdateAccessPolicyTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-access-policy-template'],
    mutationFn: (params: UpdateAccessPolicyTemplateReq) => request<AccessPolicyTemplate>({
      path: `v1/dashboard/api/rbac/access-policy-templates/items/${params.id}`,
      method: 'PUT',
      body: JSON.stringify({
        name: params.name,
        description: params.description,
        permission_keys: params.permissionKeys,
      }),
    }, {
      service: 'EnterpriseRBAC',
      method: 'UpdateAccessPolicyTemplate',
    }),
    onSuccess: (data) => {
      queryClient.invalidateQueries({
        queryKey: ['access-policy-templates', data.resourceType === 'dataset' ? 'knowledge' : data.resourceType],
      })
    },
  })
}

export function useCopyAccessPolicyTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['copy-access-policy-template'],
    mutationFn: ({ id, language }: {
      id: string
      language: AccessControlTemplateLanguage
    }) => request<AccessPolicyTemplate>({
      path: `v1/dashboard/api/rbac/access-policy-templates/items/${id}/copy?${new URLSearchParams({ language })}`,
      method: 'POST',
      body: JSON.stringify({ id }),
    }, {
      service: 'EnterpriseRBAC',
      method: 'CopyAccessPolicyTemplate',
    }),
    onSuccess: (data) => {
      queryClient.invalidateQueries({
        queryKey: ['access-policy-templates', data.resourceType === 'dataset' ? 'knowledge' : data.resourceType],
      })
    },
  })
}

export function useDeleteAccessPolicyTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['delete-access-policy-template'],
    mutationFn: ({ id, scope }: DeleteAccessPolicyTemplateReq & { scope: AccessPolicyScope }) => request<DeleteAccessPolicyTemplateReply>({
      path: `v1/dashboard/api/rbac/access-policy-templates/items/${id}`,
      method: 'DELETE',
      body: null,
    }, {
      service: 'EnterpriseRBAC',
      method: 'DeleteAccessPolicyTemplate',
    }).then(() => scope),
    onSuccess: (scope) => {
      queryClient.invalidateQueries({
        queryKey: ['access-policy-templates', scope],
      })
    },
  })
}

export function useReplaceAccessPolicyTemplateRoleBindings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['replace-access-policy-template-role-bindings'],
    mutationFn: ({ id, roleTemplateIds }: {
      id: string
      roleTemplateIds: string[]
    }) => request<ListAccessPolicyTemplateRoleBindingsReply>({
      path: accessPolicyTemplateRoleBindingsPath(id),
      method: 'PUT',
      body: JSON.stringify({
        role_template_ids: roleTemplateIds,
      }),
    }, {
      service: 'EnterpriseRBAC',
      method: 'ReplaceAccessPolicyTemplateRoleBindings',
    }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['access-policy-template-role-bindings'],
      })
    },
  })
}
