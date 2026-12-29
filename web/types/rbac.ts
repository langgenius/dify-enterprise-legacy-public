import type { AccessControlTemplateLanguage } from '@/i18n/languages'
import type { RBACRole as EnterpriseRBACRole } from '@/server/api/enterprise'

export const OWNER_ROLE_TAG = 'owner'

export type RBACRole = EnterpriseRBACRole & {
  roleKey?: string
  type?: string
  permissionKeys?: string[]
  isBuiltin?: boolean
  roleTag: 'owner' | ''
}

export type Role = RBACRole

export type ListRolesReq = {
  pageNumber?: number
  resultsPerPage?: number
  reverse?: boolean
  workspaceId?: string
  includeOwner?: boolean
  language?: AccessControlTemplateLanguage
}

export type ListRoleTemplatesReq = {
  pageNumber?: number
  resultsPerPage?: number
  reverse?: boolean
  language?: AccessControlTemplateLanguage
}

export type GetRoleReply = {
  role?: RBACRole
}

export type GetRoleTemplateReply = {
  role?: RBACRole
}

export type ListRoleTemplatesReply = {
  data?: RBACRole[]
  pagination?: {
    totalCount?: number
    totalPages?: number
    currentPage?: number
    perPage?: number
  }
}

export type ListRolesReply = {
  data?: RBACRole[]
  pagination?: {
    totalCount?: number
    totalPages?: number
    currentPage?: number
    perPage?: number
  }
}

export type CreateRoleReq = {
  type?: string
  roleKey?: string
  name?: string
  description?: string
  permissionKeys?: string[]
  workspaceId?: string
}

export type CreateRoleTemplateReq = {
  type?: string
  roleKey?: string
  name?: string
  description?: string
  permissionKeys?: string[]
}

export type UpdateRoleReq = {
  id?: string
  type?: string
  roleKey?: string
  name?: string
  description?: string
  permissionKeys?: string[]
}

export type UpdateRoleTemplateReq = {
  id?: string
  type?: string
  roleKey?: string
  name?: string
  description?: string
  permissionKeys?: string[]
}

export type DeleteRoleReq = {
  id?: string
}

export type DeleteRoleTemplateReq = {
  id?: string
}

export type DeleteRoleReply = {
  message?: string
}

export type AccessPolicyTemplate = {
  id?: string
  resourceType?: string
  policyKey?: string
  name?: string
  description?: string
  permissionKeys?: string[]
  isBuiltin?: boolean
  category?: string
  createdAt?: string
  updatedAt?: string
}

export type PermissionCatalogItem = {
  key?: string
  name?: string
  description?: string
}

export type PermissionCatalogGroup = {
  groupKey?: string
  groupName?: string
  permissions?: PermissionCatalogItem[]
  description?: string
}

export type GetRolePermissionCatalogReply = {
  groups?: PermissionCatalogGroup[]
}

export type CreateAccessPolicyTemplateReq = {
  resourceType?: string
  name?: string
  description?: string
  permissionKeys?: string[]
}

export type UpdateAccessPolicyTemplateReq = {
  id?: string
  name?: string
  description?: string
  permissionKeys?: string[]
}

export type DeleteAccessPolicyTemplateReq = {
  id?: string
}

export type DeleteAccessPolicyTemplateReply = {
  message?: string
}

export type ListAccessPolicyTemplatesReply = {
  data?: AccessPolicyTemplate[]
  pagination?: {
    totalCount?: number
    totalPages?: number
    currentPage?: number
    perPage?: number
  }
}

export type ListAccessPolicyTemplateRoleBindingsReply = {
  data?: {
    id?: string
    accessPolicyTemplateId?: string
    roleTemplateId?: string
    createdAt?: string
  }[]
}

export type AccessPolicyTemplateRoleBindingsGroup = {
  accessPolicyTemplateId?: string
  data?: {
    id?: string
    accessPolicyTemplateId?: string
    roleTemplateId?: string
    createdAt?: string
  }[]
}

export type BatchListAccessPolicyTemplateRoleBindingsReply = {
  items?: AccessPolicyTemplateRoleBindingsGroup[]
}
