'use client'

import { CircleAlert, Download, UserRound } from 'lucide-react'
import Image from 'next/image'
import { useEffect, useState } from 'react'
import { useInfiniteQuery, useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { useImManagement } from './im-management'
import { SyncReportChangedError, downloadSyncReport, loadSyncPage, loadSyncReport, syncRecordReason } from './sync-report'
import { type SyncIdentityTag, type SyncReport, type SyncStatus, type SyncTagState, syncStatuses } from './types'

const tagClasses: Record<SyncTagState, string> = {
  added: 'border-blue-500',
  unchanged: 'border-border',
  unbound: 'border-dashed border-border text-muted-foreground',
  removed: 'border-orange-500 text-orange-700',
  failed: 'border-red-500 text-red-600',
}

const countClasses: Record<SyncStatus, string> = {
  added: 'border-blue-600 text-blue-600',
  unmatched: 'border-border text-muted-foreground',
  failed: 'border-red-500 text-red-600',
  removed: 'border-orange-500 text-orange-600',
  skipped: 'border-border text-muted-foreground',
}

function IdentityTag({ tag, failureDescription }: {
  tag: SyncIdentityTag,
  failureDescription?: string
}) {
  const { t } = useTranslation('contacts')
  const [open, setOpen] = useState(false)
  const { identity, provider, state } = tag
  const name = identity?.name || identity?.email || identity?.providerUserId
    || t(state === 'failed' || state === 'removed' ? `platform.sync.status.${state}` : 'platform.sync.unbound')

  const className = cn('inline-flex h-6 max-w-full min-w-0 items-center gap-1 rounded-md border px-1.5 text-xs font-medium', tagClasses[state])
  const content = <>
    <Image src={`/contacts/${provider}.svg`} alt={t(`channel.${provider}`)} width={14} height={14} className="shrink-0" />
    <span className="truncate">{name}</span>
    {state === 'failed' && <CircleAlert aria-hidden="true" className="size-3 shrink-0" />}
  </>
  if (state !== 'failed')
    return <span title={identity ? `${identity.name} · ${identity.email}` : undefined} className={className}>{content}</span>

  return <Tooltip open={open} onOpenChange={setOpen}>
    <TooltipTrigger asChild>
      <button type="button" aria-label={`${name} · ${t('platform.sync.status.failed')}`} className={cn(className, 'cursor-help focus-visible:outline-2 focus-visible:outline-ring')} onClick={(event) => {
        event.preventDefault()
        setOpen(true)
      }}>{content}</button>
    </TooltipTrigger>
    <TooltipContent className="max-w-xs">{failureDescription ?? t('platform.sync.reasonUnavailable')}</TooltipContent>
  </Tooltip>
}

type ReportSelection = {
  status: SyncStatus
  onStatusChange: (status: SyncStatus) => void
}

const reportMessages = {
  loading: 'platform.sync.loading',
  error: 'platform.sync.loadError',
  empty: 'platform.neverSynced',
  queued: 'platform.sync.queued',
  running: 'platform.sync.running',
  changed: 'platform.sync.changed',
} as const

export type SyncDetailsState = SyncReport | keyof typeof reportMessages

export default function SyncDetailsDialog({ state, status, onStatusChange, onClose, onRetry }: ReportSelection & {
  state: SyncDetailsState
  onClose: () => void
  onRetry?: () => void
}) {
  const { t } = useTranslation('contacts')
  return <Dialog open onOpenChange={open => !open && onClose()}>
    <DialogContent className="flex h-[720px] max-h-[calc(100dvh-2rem)] flex-col gap-4 overflow-hidden rounded-2xl p-6 sm:max-w-[800px]">
      {typeof state === 'string' ? <>
        <DialogHeader><DialogTitle>{t('platform.sync.title')}</DialogTitle>
          <DialogDescription role={state === 'error' || state === 'changed' ? 'alert' : 'status'}>{t(reportMessages[state])}</DialogDescription>
        </DialogHeader>
        {state === 'error' && <Button variant="outline" onClick={onRetry}>{t('platform.retry')}</Button>}
      </> : <ReportContent key={state.runId} report={state} status={status} onStatusChange={onStatusChange} />}
    </DialogContent>
  </Dialog>
}

function ReportContent({ report, status, onStatusChange }: ReportSelection & { report: SyncReport }) {
  const { t, i18n } = useTranslation('contacts')
  const { queryScope, retrySync } = useImManagement()
  const query = useInfiniteQuery({
    queryKey: [...queryScope, 'report', report.channelId, report.runId, status],
    queryFn: ({ pageParam }) => loadSyncPage(report, status, pageParam),
    initialPageParam: 1,
    getNextPageParam: page => page.page * page.limit < page.total ? page.page + 1 : undefined,
    retry: false,
  })
  const download = useMutation({
    mutationFn: async () => downloadSyncReport(await loadSyncReport(report), t),
    retry: false,
  })
  const changed = query.error instanceof SyncReportChangedError || download.error instanceof SyncReportChangedError
  useEffect(() => {
    if (changed)
      retrySync()
  }, [changed, retrySync])
  const records = query.data?.pages.flatMap(page => page.data) ?? []
  const error = query.isError && !query.isFetchNextPageError
  const syncedAt = new Date(report.syncedAt)
  const locale = i18n.resolvedLanguage || i18n.language
  const time = new Intl.DateTimeFormat(locale, {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).format(syncedAt)
  const timestamp = syncedAt.toDateString() === new Date().toDateString()
    ? t('platform.sync.today', { time })
    : `${new Intl.DateTimeFormat(locale, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
    }).format(syncedAt)} ${time}`

  return <>
    <DialogHeader className="gap-1 pr-6 text-left">
      <DialogTitle>{t('platform.sync.title')}</DialogTitle>
      <DialogDescription>{t(report.syncedBy ? 'platform.sync.lastSynced' : 'platform.sync.lastSyncedWithoutUser', {
        provider: t(`channel.${report.provider}`),
        time: timestamp,
        name: report.syncedBy,
      })}</DialogDescription>
    </DialogHeader>
    {report.failed && <p role="alert" className="text-sm break-words text-destructive">{report.errorMessage || t('platform.sync.failed')}</p>}
    {changed ? <p role="alert" className="text-sm text-destructive">{t('platform.sync.changed')}</p> : <>
      {download.isError && <p role="alert" className="text-sm text-destructive">{t('platform.sync.downloadFailed')}</p>}
      <Tabs value={status} onValueChange={(value) => {
        const category = syncStatuses.find(item => item === value)
        if (category)
          onStatusChange(category)
      }} className="min-h-0 flex-1 gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabsList aria-label={t('platform.sync.title')} className="h-auto max-w-full flex-wrap justify-start p-0.5">
            {syncStatuses.map(category => (
              <TabsTrigger key={category} value={category} className="h-7 gap-1 px-2 text-sm leading-5 font-normal data-[state=active]:border-border/50 data-[state=active]:shadow-xs">
                {t(`platform.sync.status.${category}`)}
                <span className={cn('inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-sm border bg-background/50 px-0.5 text-xs leading-none tabular-nums', countClasses[category])}>{report.counts[category]}</span>
              </TabsTrigger>
            ))}
          </TabsList>
          <Button variant="outline" size="sm" disabled={download.isPending} loading={download.isPending} onClick={() => download.mutate()}>
            <Download aria-hidden="true" className="size-3.5" />
            {t(download.isPending ? 'platform.sync.downloading' : 'platform.sync.download')}
          </Button>
        </div>
        <TabsContent key={status} value={status} className="min-h-0 overflow-auto">
          <Table allowScroll={false} className="min-w-[28rem] table-fixed">
            <TableHeader className="sticky top-0 z-1 bg-muted">
              <TableRow className="border-0 hover:bg-muted">
                <TableHead scope="col" className="h-8 w-1/2 rounded-l-md px-3 text-xs text-muted-foreground uppercase">{t('platform.sync.columns.contacts')}</TableHead>
                <TableHead scope="col" className="h-8 rounded-r-md px-3 text-xs text-muted-foreground uppercase">{t('platform.sync.columns.platform')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {query.isPending && <TableRow><TableCell colSpan={2} className="h-36 text-center text-sm text-muted-foreground">{t('common:loading')}</TableCell></TableRow>}
              {error && <TableRow><TableCell colSpan={2} className="h-36 text-center text-sm text-destructive">
                <p role="alert">{t('platform.sync.loadError')}</p>
                <Button variant="outline" size="sm" className="mt-2" onClick={() => void query.refetch()}>{t('platform.retry')}</Button>
              </TableCell></TableRow>}
              {!error && records.map((record) => {
                const unmatched = record.status === 'unmatched'
                const missingContact = !record.contact.id
                const reason = syncRecordReason(record, t)
                const failureDescription = reason || t('platform.sync.reasonUnavailable')
                return (
                  <TableRow key={record.id} className="h-12">
                    <TableCell className="px-3 py-1">
                      <div className="flex min-w-0 items-center gap-2">
                        <Avatar aria-hidden="true" className="size-8 shrink-0">
                          {record.contact.avatarUrl && <AvatarImage src={record.contact.avatarUrl} alt="" />}
                          <AvatarFallback className={cn('text-xs', missingContact ? 'bg-muted text-muted-foreground' : 'bg-primary text-white')}
                            style={missingContact ? undefined : { backgroundColor: record.contact.avatarColor }}>
                            {missingContact ? <UserRound className="size-5" /> : record.contact.name.charAt(0).toUpperCase()}
                          </AvatarFallback>
                        </Avatar>
                        <div className="min-w-0">
                          <p className="truncate text-sm leading-5 font-medium" title={record.contact.name}>{record.contact.name}</p>
                          <p className="truncate text-xs leading-4 text-muted-foreground" title={unmatched ? undefined : record.contact.email}>
                            {unmatched ? t('platform.sync.noMatchingContact') : record.contact.email}
                          </p>
                        </div>
                      </div>
                    </TableCell>
                    <TableCell className="px-3 py-1">
                      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                        {record.tags.map(tag => <IdentityTag key={tag.provider} tag={tag} failureDescription={tag.provider === report.provider ? failureDescription : undefined} />)}
                        {(record.status === 'failed' || record.removalReason) && <span className="max-w-full min-w-0 text-xs break-words whitespace-normal text-destructive">{failureDescription}</span>}
                      </div>
                    </TableCell>
                  </TableRow>
                )
              })}
              {query.isSuccess && records.length === 0 && <TableRow><TableCell colSpan={2} className="h-36 text-center text-sm text-muted-foreground">{t('platform.sync.empty')}</TableCell></TableRow>}
            </TableBody>
          </Table>
          {query.isFetchNextPageError && <p role="alert" className="mt-2 text-sm text-destructive">{t('platform.sync.pageError')}</p>}
          {query.hasNextPage && <div className="mt-3 flex justify-center">
            <Button variant="outline" size="sm" disabled={query.isFetching} loading={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
              {t(query.isFetchNextPageError ? 'platform.retry' : 'platform.sync.loadMore')}
            </Button>
          </div>}
        </TabsContent>
      </Tabs>
    </>}
  </>
}
