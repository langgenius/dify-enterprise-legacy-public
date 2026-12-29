import type { DateRange } from 'react-day-picker'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import DateRangeDownloadModal from '@/components/tables/date-range-download-modal'
import { useAuditLogDownload } from '@/services/audit-log'

type AuditLogDownloadModalProps = {
  dateRange: DateRange,
  open: boolean
  onOpenChange: (open: boolean) => void
}

export default function AuditLogDownloadModal({ open, dateRange: defaultDateRange, onOpenChange }: AuditLogDownloadModalProps) {
  const { t } = useTranslation('auditLog')
  const { isPending, mutate: auditLogDownload } = useAuditLogDownload({})

  const handleDisabledDate = useCallback((date: Date) => {
    const today = new Date().valueOf()
    return date.valueOf() > today
  }, [])

  return (
    <DateRangeDownloadModal
      open={open}
      defaultDateRange={defaultDateRange}
      disabledDates={handleDisabledDate}
      title={t('download.title')}
      label={t('download.label')}
      downloadTips={t('download.downloadTips')}
      dataTooLargeTips={t('download.dataTooLargeTips')}
      downloadButton={t('download.downloadButton')}
      isPending={isPending}
      onOpenChange={onOpenChange}
      onDownload={dateRange => auditLogDownload(dateRange, {
        onSuccess: () => onOpenChange(false),
      })}
    />
  )
}
