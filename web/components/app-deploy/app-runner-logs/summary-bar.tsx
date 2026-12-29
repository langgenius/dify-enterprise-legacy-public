import { useTranslation } from 'react-i18next'

export function AppRunnerLogSummaryBar({
  totalCount,
  failedCount,
  loading,
}: {
  totalCount: number
  failedCount: number
  loading: boolean
}) {
  const { t } = useTranslation('appRunnerLogs')

  return (
    <span className="text-sm text-muted-foreground">
      {loading
        ? t('summary.loading')
        : t('summary.counts', {
          total: totalCount.toLocaleString(),
          failed: failedCount.toLocaleString(),
        })}
    </span>
  )
}
