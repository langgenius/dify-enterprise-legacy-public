import { useQuery } from '@tanstack/react-query'
import { dashboardAppRunnerLogClient } from '.'
import type {
  AppRunnerLogFilter,
  PageDirection,
} from '@/server/api/appdeploy/v1'

function normalizeInt64(value: number | string | undefined): number | undefined {
  return value === undefined ? undefined : Number(value)
}

export type AppRunnerLogListParams = {
  filter: AppRunnerLogFilter
  pageToken: string
  direction: PageDirection
  pageSize: number
}

export function useAppRunnerLogs(params: AppRunnerLogListParams, enabled: boolean) {
  return useQuery({
    queryKey: ['app-runner-logs', params],
    queryFn: async () => {
      const response = await dashboardAppRunnerLogClient.ListAppRunnerLogs(params)
      return {
        ...response,
        data: response.data?.map(interaction => ({
          ...interaction,
          totalTokens: normalizeInt64(interaction.totalTokens),
        })),
      }
    },
    gcTime: 0,
    enabled,
  })
}

// Counting a window costs a scan of it, which is why the server keeps it out of
// the list call. Keying only on the filter is the other half of that bargain:
// paging reuses the count instead of paying for it again.
export function useAppRunnerLogSummary(filter: AppRunnerLogFilter, enabled: boolean) {
  return useQuery({
    queryKey: ['app-runner-log-summary', filter],
    queryFn: async () => {
      const response = await dashboardAppRunnerLogClient.GetAppRunnerLogSummary({ filter })
      return {
        ...response,
        totalCount: normalizeInt64(response.totalCount),
        failedCount: normalizeInt64(response.failedCount),
      }
    },
    enabled,
  })
}
