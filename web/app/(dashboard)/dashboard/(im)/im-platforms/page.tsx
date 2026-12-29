'use client'

import { ChevronDown, ExternalLink, Plus, SlidersHorizontal, Trash2 } from 'lucide-react'
import { useSearchParams } from 'next/navigation'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import PageLoading from '@/components/loading/page-loading'
import { useImManagement } from '@/components/im-platform/im-management'
import PlatformDialog from '@/components/im-platform/platform-dialog'
import PlatformRow from '@/components/im-platform/platform-row'
import { getPlatformGuideUrl } from '@/components/im-platform/provider-setup'
import SyncDetailsDialog, { type SyncDetailsState } from '@/components/im-platform/sync-details-dialog'
import SyncSection from '@/components/im-platform/sync-section'
import { type ImPlatform, type SyncStatus, syncStatuses } from '@/components/im-platform/types'
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'

const statusLabels = {
  IM_CHANNEL_STATUS_CONNECTED: 'platform.connected',
  IM_CHANNEL_STATUS_INVALID_CREDENTIALS: 'platform.status.invalidCredentials',
  IM_CHANNEL_STATUS_CONNECTION_FAILURE: 'platform.status.connectionFailure',
  IM_CHANNEL_STATUS_UNSPECIFIED: 'platform.status.unknown',
} as const

type Target = {
  platform: ImPlatform,
  source?: ImPlatform
}

function setReportLocation(runId: string | null, status: SyncStatus = 'added') {
  const url = new URL(window.location.href)
  if (runId) url.searchParams.set('sync_run_id', runId)
  else url.searchParams.delete('sync_run_id')
  if (runId && status !== 'added') url.searchParams.set('sync_result', status === 'unmatched' ? 'not_matched' : status)
  else url.searchParams.delete('sync_result')
  window.history.replaceState(null, '', url)
}

export default function ImPlatformsPage() {
  const { t, i18n } = useTranslation('contacts')
  const { platforms, channelsLoading, channelsError, reload, savePlatform, testPlatform, removePlatform, syncRunId, syncStatus, syncLoading, syncLoadError, retrySync } = useImManagement()
  const [editing, setEditing] = useState<Target | null>(null)
  const [replacement, setReplacement] = useState<Target | null>(null)
  const [removing, setRemoving] = useState<ImPlatform | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const search = useSearchParams()
  const runId = search?.get('sync_run_id')
  const result = search?.get('sync_result')
  const status = result === 'not_matched' ? 'unmatched' : syncStatuses.find(item => item === result) ?? 'added'
  const active = platforms.find(platform => platform.enabled)
  const activeDescription = active && [
    active.displayIdentifier || active.appId,
    t(statusLabels[active.status ?? 'IM_CHANNEL_STATUS_UNSPECIFIED']),
    active.statusDescription,
  ].filter(Boolean).join(' · ')
  const available = platforms.filter(platform => !platform.enabled)
  const title = t('platform.title')
  const availableList = <ul className="space-y-2">
    {available.map(platform => <PlatformRow key={platform.provider} provider={platform.provider}>
      <Button variant="outline" size="sm" className={active ? undefined : 'text-primary'}
        aria-label={t(active ? 'platform.replaceProvider' : 'platform.connectProvider', { provider: t(`channel.${platform.provider}`) })}
        onClick={() => active ? setReplacement({
          platform,
          source: active,
        }) : setEditing({ platform })}>
        {!active && <Plus />}{t(active ? 'platform.dialog.replace' : 'platform.connect')}
      </Button>
    </PlatformRow>)}
  </ul>

  function getReportState(requestedId: string): SyncDetailsState {
    if (channelsError || syncLoadError) return 'error'
    if (channelsLoading || syncLoading) return 'loading'
    if (!syncRunId) return 'empty'
    if (requestedId !== 'latest' && requestedId !== syncRunId) return 'changed'
    if (syncStatus === 'IM_SYNC_RUN_STATUS_QUEUED') return 'queued'
    if (syncStatus === 'IM_SYNC_RUN_STATUS_RUNNING') return 'running'
    return active?.lastSync ?? 'error'
  }

  async function remove() {
    if (!removing || deleting) return
    setDeleting(true)
    setDeleteError('')
    try {
      await removePlatform(removing.provider, removing.configVersion, removing.channelId)
      setRemoving(null)
    }
    catch (cause) { setDeleteError(cause instanceof Error ? cause.message : t('platform.removeFailed')) }
    finally { setDeleting(false) }
  }

  return <section className="flex min-w-0 flex-1 flex-col gap-4 p-4 pt-6 md:p-8 md:pb-4" aria-label={title}>
    <BreadCrumb items={[{
      title,
      link: '/dashboard/im-platforms',
      translate: false,
    }]} />
    <div className="flex flex-wrap items-end gap-x-2 gap-y-1">
      <Heading title={title} description={t('platform.subtitle')} />
      <a href={getPlatformGuideUrl(i18n.language)} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-sm text-primary hover:underline">{t('platform.learnMore')}<ExternalLink className="size-3" aria-hidden="true" /></a>
    </div>
    <Separator />
    {channelsLoading ? <PageLoading /> : <div className="w-full max-w-[760px] space-y-6">
      {channelsError ? <div className="space-y-2 text-sm">
        <p role="alert">{t('platform.loadError')}</p><Button variant="outline" size="sm" onClick={() => void reload()}>{t('platform.retry')}</Button>
      </div> : <>
        {active && <div className="space-y-2">
          <h3 className="text-xs font-semibold text-muted-foreground uppercase">{t('platform.configured')}</h3>
          <ul><PlatformRow provider={active.provider} description={activeDescription}>
            <Button variant="ghost" size="icon-sm" aria-label={t('platform.configure', { provider: t(`channel.${active.provider}`) })} onClick={() => setEditing({ platform: active })}><SlidersHorizontal /></Button>
            <Button variant="ghost" size="icon-sm" aria-label={t('platform.remove', { provider: t(`channel.${active.provider}`) })} onClick={() => { setDeleteError(''); setRemoving(active) }}><Trash2 /></Button>
          </PlatformRow></ul>
          <SyncSection key={active.channelId} platform={active} onDetails={setReportLocation} />
        </div>}
        {available.length > 0 && (active ? <Collapsible defaultOpen>
          <CollapsibleTrigger className="group mb-2 inline-flex items-center gap-1 text-sm font-medium">
            <ChevronDown className="size-4 -rotate-90 transition-transform group-data-[state=open]:rotate-0" />{t('platform.connectMore')}
          </CollapsibleTrigger>
          <CollapsibleContent>{availableList}</CollapsibleContent>
        </Collapsible> : <div className="space-y-2"><h3 className="text-xs font-semibold text-muted-foreground uppercase">{t('platform.choose')}</h3>{availableList}</div>)}
      </>}
    </div>}
    {replacement?.source && <AlertDialog open onOpenChange={open => !open && setReplacement(null)}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('platform.dialog.replaceProviders', {
            current: t(`channel.${replacement.source.provider}`),
            next: t(`channel.${replacement.platform.provider}`),
          })}</AlertDialogTitle>
          <AlertDialogDescription>{t('platform.dialog.replaceDescription')}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter><AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
          <Button onClick={() => { setEditing(replacement); setReplacement(null) }}>{t('platform.dialog.replace')}</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>}
    {editing && <PlatformDialog provider={editing.platform.provider} replacing={Boolean(editing.source)}
      channelId={(editing.source ?? editing.platform).channelId} configVersion={(editing.source ?? editing.platform).configVersion}
      initialAppId={editing.platform.appId ?? undefined} initialCorpId={editing.platform.corpId} initialTenantId={editing.platform.tenantId}
      displayIdentifier={editing.platform.displayIdentifier} hasAppToken={editing.platform.hasAppToken} initialCredentials={editing.platform.credentials}
      webhookUrl={editing.platform.webhookUrl} onClose={() => setEditing(null)} onSave={savePlatform} onTest={testPlatform} />}
    {runId && <SyncDetailsDialog key={runId} state={getReportState(runId)} onRetry={channelsError ? reload : retrySync}
      status={status} onStatusChange={next => setReportLocation(runId, next)} onClose={() => setReportLocation(null)} />}
    {removing && <AlertDialog open onOpenChange={open => !open && !deleting && setRemoving(null)}>
      <AlertDialogContent>
        <AlertDialogHeader><AlertDialogTitle>{t('platform.removeTitle', { provider: t(`channel.${removing.provider}`) })}</AlertDialogTitle>
          <AlertDialogDescription>{t('platform.removeDescription')}</AlertDialogDescription></AlertDialogHeader>
        {deleteError && <p role="alert" className="text-sm text-destructive">{deleteError}</p>}
        <AlertDialogFooter><AlertDialogCancel disabled={deleting}>{t('common:cancel')}</AlertDialogCancel>
          <Button variant="destructive" disabled={deleting} loading={deleting} onClick={() => void remove()}>{t('common:remove')}</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>}
  </section>
}
