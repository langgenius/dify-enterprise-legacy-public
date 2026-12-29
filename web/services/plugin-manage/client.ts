import { getMarketplaceApiPrefix } from '@/config'
import type { PluginFromMarketplace, PluginVersionFromMarketplace } from '@/types/common'

export type MarketplaceSearchData = {
  plugins: PluginFromMarketplace[] | undefined;
  total: number;
}

export type MarketplaceVersionsData = {
  versions: PluginVersionFromMarketplace[] | undefined;
}

type MarketplaceResponse<T> = {
  data: T;
}

const marketplaceRequest = async <T>(path: string, options: RequestInit): Promise<T> => {
  const response = await fetch(`${getMarketplaceApiPrefix()}${path}`, {
    ...options,
    credentials: 'same-origin',
    headers: {
      'Accept': 'application/json',
      'Content-Type': 'application/json',
      'X-Dify-Version': '999.0.0',
      ...options.headers,
    },
  })

  if (!response.ok)
    throw new Error(`Marketplace request failed with status ${response.status}`)

  let payload: MarketplaceResponse<T>
  try {
    payload = await response.json() as MarketplaceResponse<T>
  }
  catch {
    throw new Error('Marketplace response is not valid JSON')
  }
  return payload.data
}

export function searchMarketplacePlugins({ key, page, pageSize, signal }: {
  key?: string;
  page: number;
  pageSize: number;
  signal?: AbortSignal;
}): Promise<MarketplaceSearchData> {
  return marketplaceRequest<MarketplaceSearchData>('/api/v1/plugins/search/advanced', {
    body: JSON.stringify({
      query: key,
      page,
      page_size: pageSize,
      sort_order: 'DESC',
    }),
    method: 'POST',
    signal,
  })
}

export function getMarketplacePluginVersions({ pluginId, page, signal }: {
  pluginId: string;
  page: number;
  signal?: AbortSignal;
}): Promise<MarketplaceVersionsData> {
  return marketplaceRequest<MarketplaceVersionsData>(`/api/v1/plugins/${pluginId}/versions?page=${page}&page_size=50`, {
    method: 'GET',
    signal,
  })
}
