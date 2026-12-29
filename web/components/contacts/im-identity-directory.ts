import { infiniteQueryOptions } from '@tanstack/react-query'
import { mapIdentity } from '@/components/im-platform/im-api-adapter'
import type { ImPlatform } from '@/components/im-platform/types'
import { humanInputApi } from '@/services/human-input-api'
import type { ApiPage } from '@/services/human-input-api'
import type { ImIdentity } from './types'

async function loadIdentityPage(page: number, keyword: string) {
  const result = await humanInputApi.listIdentities({
    page,
    limit: 20,
    keyword: keyword || undefined,
  })
  return {
    ...result,
    data: result.data.map(mapIdentity),
  }
}

function nextIdentityPage({ page, limit, total }: ApiPage<ImIdentity>) {
  return page * limit < total ? page + 1 : undefined
}

export function identityDirectoryOptions(scope: readonly string[], channel: Pick<ImPlatform, 'channelId' | 'configVersion'>, keyword: string) {
  return infiniteQueryOptions({
    queryKey: [...scope, 'identities', channel.channelId, channel.configVersion, keyword],
    queryFn: ({ pageParam }) => loadIdentityPage(pageParam, keyword),
    initialPageParam: 1,
    getNextPageParam: nextIdentityPage,
    retry: false,
  })
}

export async function findDirectoryIdentity(providerUserId: string, identityId: string) {
  let page: number | undefined = 1
  while (page !== undefined) {
    const result = await loadIdentityPage(page, providerUserId)
    const identity = result.data.find(item => item.id === identityId)
    if (identity)
      return identity
    page = nextIdentityPage(result)
  }
}
