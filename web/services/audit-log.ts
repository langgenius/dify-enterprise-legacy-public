import { useMutation, useQuery } from '@tanstack/react-query'
import type { CursorDirection, ListEventsRequest, ListEventsResponse } from '../server/api/audit'
import type { DateRange } from 'react-day-picker'
import { request } from './base'
import { useDayjs } from '@/hooks/use-dayjs'

export type AuditLogCursorDirection = CursorDirection

export type AuditLogListParams = Omit<ListEventsRequest, 'cursorDirection'> & {
  cursorDirection?: AuditLogCursorDirection
}

export function useAuditLog(params: AuditLogListParams) {
  const dayjs = useDayjs()
  return useQuery({
    queryKey: ['audit-log', { ...params }],
    queryFn: () => {
      const data = { ...params }
      if(data.cursor === undefined)
        delete data.cursor
      if (data.startTime)
        data.startTime = dayjs(data.startTime).startOf('day').toISOString()
      if (data.endTime)
        data.endTime = dayjs(data.endTime).endOf('day').toISOString()

      return request({
        path: '/v1/audit/logs',
        params: data,
        method: 'GET',
        body: null,
      }, {
        service: 'audit-log',
        method: 'ListEvents',
      }) as Promise<ListEventsResponse>
    },
    enabled: Boolean(params.startTime && params.endTime),
    gcTime: 0,
    initialData: {
      events: [],
      pagination: {
        pageSize: 0,
        nextCursor: undefined,
        prevCursor: undefined,
        hasNextPage: false,
        hasPrevPage: false,
      },
    },
  })
}

type UseAuditLogDownloadOptions = {
  onProgress?: (progress: {
    receivedLength: number,
    totalLength: number | null | undefined
  }) => void
}
export function useAuditLogDownload({ onProgress }: UseAuditLogDownloadOptions) {
  const dayjs = useDayjs()
  return useMutation({
    mutationKey: ['audit-log-download'],
    mutationFn: (dateRange: DateRange) => {
      const params = new URLSearchParams()
      params.append('timezone', Intl.DateTimeFormat().resolvedOptions().timeZone)
      if (dateRange.from)
        params.append('start_time', dayjs(dateRange.from).startOf('day').toISOString())

      if (dateRange.to)
        params.append('end_time', dayjs(dateRange.to).endOf('day').toISOString())

      return request({
        path: `/v1/audit/logs/download?${params.toString()}`,
        method: 'GET',
        body: null,
      }, {
        service: 'audit-log',
        method: 'GET',
      }, {
        onProgress,
        forceDownload: true,
      })
    },
  })
}
