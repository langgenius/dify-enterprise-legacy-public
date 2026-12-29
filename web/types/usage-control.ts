export type ResourceGroup = {
  id: string
  name: string
  description: string
  appCount: number
  tokenUsageUsed: number
  tokenUsageLimit: number
  rpmStatus: 'normal' | 'error' | 'throttled' | null
  concurrencyStatus: 'normal' | 'error' | null
  policyEnabled?: boolean
  createdAt?: string
  updatedAt?: string
}

export type ListResourceGroupsReq = {
  pageNumber?: number
  resultsPerPage?: number
  search?: string
}

export type ListResourceGroupsReply = {
  data: ResourceGroup[]
  pagination: {
    totalCount: number
    totalPages: number
    currentPage: number
    perPage: number
  }
}

export type AppStatus = 'unpublished' | 'published' | 'deleted'

export type AppInGroup = {
  id: string
  name: string
  workspace: string
  status: AppStatus
  tokenUsage: number
  rpm: number
  concurrency: number
}

export type ListAppsInGroupReq = {
  resourceGroupId: string
  pageNumber?: number
  resultsPerPage?: number
  search?: string
  workspaceName?: string
}

export type ListAppsInGroupReply = {
  data: AppInGroup[]
  pagination: {
    totalCount: number
    totalPages: number
    currentPage: number
    perPage: number
  }
}

export type ResourceGroupSettings = {
  name: string
  description: string
  policyEnabled: boolean
  tokenQuota: number
  rpmLimit: number
  concurrencyLimit: number
  rpmAction: 'block' | 'track' | 'none'
  concurrencyAction: 'block' | 'track' | 'none'
  tokenAction: 'block' | 'track' | 'none'
}

export type SortField = 'tokenUsage' | 'rpm' | 'concurrency'
type SortOrder = 'asc' | 'desc' | null
export type AppsSortState = {
  field: SortField
  order: SortOrder
}
