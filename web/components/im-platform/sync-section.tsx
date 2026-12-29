'use client'

import { RefreshCw } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useDayjs } from '@/hooks/use-dayjs'
import { useImManagement } from './im-management'
import type { ImPlatform } from './types'

export default function SyncSection({ platform, onDetails }: {
  platform: ImPlatform,
  onDetails: (runId: string) => void
}) {
  const { t, i18n } = useTranslation('contacts')
  const dayjs = useDayjs()
  const statusId = useId()
  const reasonId = useId()
  const { sync, syncing, syncStatus, syncLoading, syncLoadError, retrySync } = useImManagement()
  const [starting, setStarting] = useState(false)
  const [startFailed, setStartFailed] = useState(false)
  const busy = starting || syncing
  const report = platform.lastSync
  const provider = t(`channel.${platform.provider}`)
  const connected = platform.status === 'IM_CHANNEL_STATUS_CONNECTED'
  const action = t(busy ? 'platform.sync.running' : 'platform.syncNow')
  let summary = t('platform.sync.notStartedFor', { provider })
  if (syncLoadError) { summary = t('platform.sync.statusError') }
  else if (syncLoading) { summary = t('platform.sync.loading') }
  else if (syncStatus === 'IM_SYNC_RUN_STATUS_QUEUED') { summary = t('platform.sync.queued') }
  else if (busy) { summary = t('platform.sync.running') }
  else if (report) {
    const locale = i18n.language.startsWith('zh') ? 'zh-cn' : i18n.language.startsWith('ja') ? 'ja' : 'en'
    summary = t('platform.lastSyncedFor', {
      provider,
      time: dayjs(report.syncedAt).locale(locale).fromNow(),
    })
  }

  async function start() {
    setStarting(true)
    setStartFailed(false)
    try { setStartFailed(!await sync(platform.provider)) }
    catch { setStartFailed(true) }
    finally { setStarting(false) }
  }

  return <div className="space-y-1 rounded-lg bg-muted px-3 py-2">
    <div className="flex min-h-8 flex-wrap items-center gap-2">
      <RefreshCw className="size-4 text-muted-foreground" aria-hidden="true" />
      <span id={statusId} role={syncLoadError ? 'alert' : 'status'} className="text-xs text-muted-foreground">{summary}</span>
      {syncLoadError && <Button variant="link" size="sm" onClick={() => retrySync()}>{t('platform.retry')}</Button>}
      {report && !busy && !syncLoadError && <Button variant="link" size="sm" onClick={() => onDetails(report.runId)}>{t('platform.details')}</Button>}
      <Button variant="outline" size="sm" className="ml-auto" loading={busy} aria-label={action} aria-busy={busy}
        aria-describedby={connected ? statusId : reasonId} disabled={!connected || busy || syncLoading || syncLoadError} onClick={() => void start()}>{action}</Button>
    </div>
    {!connected && <p id={reasonId} className="text-xs text-muted-foreground">{t('platform.sync.notConnected')}</p>}
    {startFailed && !busy && <p role="alert" className="text-xs text-destructive">{t('platform.sync.startFailed')}</p>}
    {report?.failed && !busy && <p role="alert" className="text-xs break-words text-destructive">{report.errorMessage || t('platform.sync.failed')}</p>}
  </div>
}
