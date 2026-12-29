'use client'

import { useTranslation } from 'react-i18next'
import CopyToClipboard from '@/components/copy-to-clipboard'
import type { AppRunnerLog } from '@/server/api/appdeploy/v1'

export function hasAppRunnerLogDetail(interaction: AppRunnerLog) {
  return Boolean(interaction.error)
}

export function AppRunnerLogDetail({ interaction }: {
  interaction: AppRunnerLog
}) {
  const { t } = useTranslation('appRunnerLogs')

  return (
    <div className="flex flex-col gap-2 pl-8">
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm text-muted-foreground">
          {t('detail.error')}
          {interaction.traceId
            ? (
              <>
                {' · Trace '}
                <span className="font-mono text-xs text-foreground">{interaction.traceId}</span>
              </>
            )
            : null}
        </span>
        <CopyToClipboard value={interaction.error} size={14} />
      </div>
      <div className="rounded-md border bg-muted/50 p-3 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap select-text">
        {interaction.error}
      </div>
    </div>
  )
}
