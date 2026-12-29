'use client'

import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useMFADownloadBackupCodes, useMFAGetBackupCodes } from '@/services/mfa'
import { useDayjs } from '@/hooks/use-dayjs'
import { DownloadIcon, PrinterIcon } from 'lucide-react'
import { useCallback, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useReactToPrint } from 'react-to-print'
import RegenerateDialog from './components/regenerate-dialog'
import DeleteBackupCodeDialog from './components/delete-backup-code-dialog'

export default function BackupCodesPage() {
  const { t } = useTranslation()
  const dayjs = useDayjs()
  const { isPending, data: backupCodes } = useMFAGetBackupCodes()
  const { isPending: isDownloading, mutateAsync: downloadBackupCodes } = useMFADownloadBackupCodes()

  const printContentRef = useRef<HTMLDivElement>(null)
  const reactToPrintFn = useReactToPrint({ contentRef: printContentRef })

  const handleDownload = useCallback(() => {
    downloadBackupCodes()
  }, [downloadBackupCodes])
  const fromNow = dayjs(backupCodes?.createdAt).fromNow()
  return <div className="flex-1 space-y-4 p-4 pt-6 md:p-8">
    <div className="flex items-start justify-between">
      <Heading
        title={t('backupCodePage.title', { ns: 'accountSecurity' })}
        description={t('backupCodePage.description', { ns: 'accountSecurity' })}
      />
    </div>
    <Separator />
    <div className='flex justify-between'>
      <div className='space-y-2'>
        <h2 className='font-semibold'>{t('backupCodePage.info.title', { ns: 'accountSecurity' })}</h2>
        <p className='system-sm text-muted-foreground'>{t('backupCodePage.info.remain', {
          ns: 'accountSecurity',
          count: backupCodes?.validCounts,
        })}</p>
        <p className='system-sm text-muted-foreground'><span>{t('backupCodePage.info.createAt', { ns: 'accountSecurity' })}</span><span>{fromNow}</span></p>
      </div>
      <div className='flex flex-col space-y-2'>
        <RegenerateDialog />
        <DeleteBackupCodeDialog />
      </div>
    </div>
    <Separator />
    <div ref={printContentRef} className='mx-auto grid max-w-52 grid-cols-2 gap-4 p-4'>
      {
        isPending ? <Loading />
          : backupCodes?.codes?.map((code, index) => (
            <span key={index}>{code}</span>
          ))
      }
    </div>
    <Separator />
    <div className='flex items-center justify-center space-x-8'>
      <Button disabled={isPending || !backupCodes?.codes?.length} onClick={() => { reactToPrintFn() }}>
        <PrinterIcon />
        <span>{t('print', { ns: 'common' })}</span>
      </Button>
      <Button disabled={isPending || isDownloading || !backupCodes?.codes?.length} onClick={handleDownload}>
        <DownloadIcon />
        <span>{t('download', { ns: 'common' })}</span>
      </Button>
    </div>
  </div>
}
