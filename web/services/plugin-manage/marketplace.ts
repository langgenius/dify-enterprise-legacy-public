import { useInfiniteQuery } from '@tanstack/react-query'
import { getMarketplaceApiPrefix } from '@/config'
import type { MarketplaceSearchData, MarketplaceVersionsData } from './client'
import { getMarketplacePluginVersions, searchMarketplacePlugins } from './client'
import { pluginManageQueryKeys } from './query-keys'

function getMarketplacePluginsNextPage(lastPage: MarketplaceSearchData, lastPageParam: number, pageSize: number) {
  if (lastPage.plugins && lastPageParam * pageSize < lastPage.total)
    return lastPageParam + 1
  return undefined
}

function getMarketplaceVersionsNextPage(lastPage: MarketplaceVersionsData, lastPageParam: number) {
  if (lastPage.versions && lastPage.versions.length === 50)
    return lastPageParam + 1
  return undefined
}

export function getPluginIconUrlFromMarketplace(pluginId: string) {
  return `${getMarketplaceApiPrefix()}/api/v1/plugins/${pluginId}/icon`
}

export function useGetPluginFromMarketplace({ key, pageSize }: {
  key?: string,
  pageSize: number
}, enabled = true) {
  return useInfiniteQuery({
    queryKey: pluginManageQueryKeys.getPluginsFromMarketplace(key, pageSize),
    queryFn: ({ pageParam, signal }) => searchMarketplacePlugins({
      key,
      page: pageParam,
      pageSize,
      signal,
    }),
    initialPageParam: 1,
    getNextPageParam: (lastPage, allPages, lastPageParam) => getMarketplacePluginsNextPage(lastPage, lastPageParam, pageSize),
    enabled,
    gcTime: 0,
    staleTime: 0,
  })
}

export function useGetPluginVersionsFromMarketplace(pluginId?: string, enabled = false) {
  return useInfiniteQuery({
    queryKey: pluginManageQueryKeys.getPluginVersionsFromMarketplace(pluginId),
    queryFn: ({ pageParam, signal }) => getMarketplacePluginVersions({
      pluginId: pluginId!,
      page: pageParam,
      signal,
    }),
    initialPageParam: 1,
    getNextPageParam: (lastPage, allPages, lastPageParam) => getMarketplaceVersionsNextPage(lastPage, lastPageParam),
    enabled: enabled && !!pluginId,
    gcTime: 0,
    staleTime: 0,
  })
}
