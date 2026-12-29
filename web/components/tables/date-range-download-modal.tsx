'use client'

import { useCallback, useState } from 'react'
import type { DateRange, Matcher } from 'react-day-picker'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import DateRangePicker from '@/components/ui/date-range-picker'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'

type DateRangeDownloadModalProps = {
  open: boolean
  defaultDateRange: DateRange
  disabledDates: Matcher | Matcher[]
  title: string
  label: string
  downloadTips: string
  dataTooLargeTips: string
  downloadButton: string
  isPending: boolean
  onOpenChange: (open: boolean) => void
  onDownload: (dateRange: DateRange) => void
}

export default function DateRangeDownloadModal(props: DateRangeDownloadModalProps) {
  if (!props.open)
    return null
  return <DateRangeDownloadModalContent {...props} />
}

function DateRangeDownloadModalContent({
  open,
  defaultDateRange,
  disabledDates,
  title,
  label,
  downloadTips,
  dataTooLargeTips,
  downloadButton,
  isPending,
  onOpenChange,
  onDownload,
}: DateRangeDownloadModalProps) {
  const { t } = useTranslation('common')
  const [dateRange, setDateRange] = useState<DateRange | undefined>(defaultDateRange)

  const handleConfirmDownload = useCallback(() => {
    if (dateRange?.from && dateRange.to)
      onDownload(dateRange)
  }, [dateRange, onDownload])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[80vh] max-w-[720px] overflow-y-auto"
        onPointerDownOutside={(event) => {
          event.preventDefault()
          event.stopPropagation()
        }}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription />
        </DialogHeader>

        <Label>{label}</Label>
        <div className="flex items-center pl-4 text-sm text-muted-foreground">
          <DateRangePicker
            className="w-[220px]"
            placeholder={t('dateRangePicker')}
            value={dateRange}
            onChange={setDateRange}
            disabled={disabledDates}
          />
        </div>
        <div className="mt-4 system-sm text-muted-foreground">
          <p>{downloadTips}</p>
          <p className="mt-4">{dataTooLargeTips}</p>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">{t('close')}</Button>
          </DialogClose>
          <Button
            disabled={isPending || !dateRange?.from || !dateRange.to}
            loading={isPending}
            onClick={handleConfirmDownload}
          >
            {downloadButton}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
