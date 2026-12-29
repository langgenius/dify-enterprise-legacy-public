import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { memberWorkspacesQueryKey } from './members'
import type {
  CreateRoleReq,
  CreateRoleTemplateReq,
  DeleteRoleReply,
  DeleteRoleReq,
  DeleteRoleTemplateReq,
  GetRolePermissionCatalogReply,
  GetRoleReply,
  GetRoleTemplateReply,
  ListRoleTemplatesReply,
  ListRoleTemplatesReq,
  ListRolesReply,
  ListRolesReq,
  RBACRole,
  UpdateRoleReq,
  UpdateRoleTemplateReq,
} from '@/types/rbac'
import { request } from './base'
import type { AccessControlTemplateLanguage } from '@/i18n/languages'

export function useRolePermissionCatalog(enabled = true) {
  return useQuery({
    queryKey: ['rolePermissionCatalog'],
    queryFn: () => request<GetRolePermissionCatalogReply>({
      path: 'v1/dashboard/api/rbac/role-permissions/catalog',
      method: 'GET',
      body: null,
      params: {
        billing_enabled: false,
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'GetRolePermissionCatalog',
    }),
    enabled,
    initialData: {
      groups: [],
    },
  })
}

export function useRoles(params: ListRolesReq, enabled = true) {
  return useQuery({
    queryKey: ['roles', { ...params }],
    queryFn: () => request<ListRolesReply>({
      path: 'v1/dashboard/api/rbac/roles',
      method: 'GET',
      body: null,
      params: {
        ...(params.pageNumber !== undefined ? { page_number: params.pageNumber } : {}),
        ...(params.resultsPerPage !== undefined ? { results_per_page: params.resultsPerPage } : {}),
        ...(params.reverse !== undefined ? { reverse: params.reverse } : {}),
        ...(params.workspaceId !== undefined ? { workspace_id: params.workspaceId } : {}),
        ...(params.includeOwner !== undefined ? { include_owner: params.includeOwner } : {}),
        ...(params.language !== undefined ? { language: params.language } : {}),
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'ListRoles',
    }),
    enabled: enabled && !!params.workspaceId,
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    },
  })
}

export function useRoleTemplates(params: ListRoleTemplatesReq) {
  return useQuery({
    queryKey: ['role-templates', { ...params }],
    queryFn: () => request<ListRoleTemplatesReply>({
      path: 'v1/dashboard/api/rbac/role-templates',
      method: 'GET',
      body: null,
      params: {
        ...(params.pageNumber !== undefined ? { page_number: params.pageNumber } : {}),
        ...(params.resultsPerPage !== undefined ? { results_per_page: params.resultsPerPage } : {}),
        ...(params.reverse !== undefined ? { reverse: params.reverse } : {}),
        ...(params.language !== undefined ? { language: params.language } : {}),
        billing_enabled: false,
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'ListRoleTemplates',
    }),
    initialData: {
      data: [],
      pagination: {
        totalCount: 0,
        totalPages: 0,
        currentPage: 0,
        perPage: 0,
      },
    },
  })
}

export function useGetRole(id?: string, language?: AccessControlTemplateLanguage) {
  return useQuery({
    queryKey: ['role', id, language],
    queryFn: () => request<GetRoleReply>({
      path: `v1/dashboard/api/rbac/roles/${id}`,
      method: 'GET',
      body: null,
      params: {
        ...(language !== undefined ? { language } : {}),
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'GetRole',
    }),
    enabled: !!id,
  })
}

export function useCreateRole() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['createRole'],
    mutationFn: (params: CreateRoleReq) => {
      return request<RBACRole>({
        path: 'v1/dashboard/api/rbac/roles',
        method: 'POST',
        body: JSON.stringify(params),
      }, {
        service: 'EnterpriseRBAC',
        method: 'CreateRole',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['roles'] })
    },
  })
}

export function useGetRoleTemplate(id?: string, language?: AccessControlTemplateLanguage) {
  return useQuery({
    queryKey: ['role-template', id, language],
    queryFn: () => request<GetRoleTemplateReply>({
      path: `v1/dashboard/api/rbac/role-templates/items/${id}`,
      method: 'GET',
      body: null,
      params: {
        ...(language !== undefined ? { language } : {}),
        billing_enabled: false,
      },
    }, {
      service: 'EnterpriseRBAC',
      method: 'GetRoleTemplate',
    }),
    enabled: !!id,
  })
}

export function useCreateRoleTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['create-role-template'],
    mutationFn: (params: CreateRoleTemplateReq) => {
      return request<RBACRole>({
        path: 'v1/dashboard/api/rbac/role-templates',
        method: 'POST',
        body: JSON.stringify({
          type: params.type,
          name: params.name,
          description: params.description,
          permission_keys: params.permissionKeys,
        }),
      }, {
        service: 'EnterpriseRBAC',
        method: 'CreateRoleTemplate',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['role-templates'] })
    },
  })
}

export function useUpdateRole() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['updateRole'],
    mutationFn: (params: UpdateRoleReq) => {
      return request<RBACRole>({
        path: `v1/dashboard/api/rbac/roles/${params.id}`,
        method: 'PUT',
        body: JSON.stringify(params),
      }, {
        service: 'EnterpriseRBAC',
        method: 'UpdateRole',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['roles'] })
      queryClient.invalidateQueries({ queryKey: ['role'] })
      queryClient.invalidateQueries({ queryKey: memberWorkspacesQueryKey })
    },
  })
}

export function useUpdateRoleTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['update-role-template'],
    mutationFn: (params: UpdateRoleTemplateReq) => {
      return request<RBACRole>({
        path: `v1/dashboard/api/rbac/role-templates/items/${params.id}`,
        method: 'PUT',
        body: JSON.stringify({
          type: params.type,
          name: params.name,
          description: params.description,
          permission_keys: params.permissionKeys,
        }),
      }, {
        service: 'EnterpriseRBAC',
        method: 'UpdateRoleTemplate',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['role-templates'] })
      queryClient.invalidateQueries({ queryKey: ['role-template'] })
    },
  })
}

export function useDeleteRole() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['deleteRole'],
    mutationFn: (params: DeleteRoleReq) => {
      return request<DeleteRoleReply>({
        path: `v1/dashboard/api/rbac/roles/${params.id}`,
        method: 'DELETE',
        body: null,
      }, {
        service: 'EnterpriseRBAC',
        method: 'DeleteRole',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['roles'] })
      queryClient.invalidateQueries({ queryKey: memberWorkspacesQueryKey })
    },
  })
}

export function useDeleteRoleTemplate() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationKey: ['delete-role-template'],
    mutationFn: (params: DeleteRoleTemplateReq) => {
      return request<DeleteRoleReply>({
        path: `v1/dashboard/api/rbac/role-templates/items/${params.id}`,
        method: 'DELETE',
        body: null,
      }, {
        service: 'EnterpriseRBAC',
        method: 'DeleteRoleTemplate',
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['role-templates'] })
    },
  })
}
