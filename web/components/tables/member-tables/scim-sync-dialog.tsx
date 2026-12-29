'use client'

import EnableOrDisableSCIMDialog from '@/components/authentication/scim/enable-or-disable-scim-dialog'
import AddSCIMDialog from '@/components/authentication/scim/generate-scim-dialog'
import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { useGlobalStore } from '@/context/global-context'
import { useGetSCIM } from '@/services/scim'
import { Dialog, type DialogProps } from '@radix-ui/react-dialog'
import { useDayjs } from '@/hooks/use-dayjs'
import { LucideRefreshCw } from 'lucide-react'
import type { FC } from 'react'
import { memo, useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

type SCIMSyncDialogProps = DialogProps

const SCIMSyncDialog: FC<SCIMSyncDialogProps> = (props) => {
  const dayjs = useDayjs()
  const { t } = useTranslation()
  const { open, onOpenChange } = props
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const scimUrl = useMemo(() => `${window.location.origin}/scim/v2`, [])

  const [openAddScimDialog, setOpenAddScimDialog] = useState(false)
  const handleOpenAddScimDialog = useCallback(() => {
    setOpenAddScimDialog(true)
  }, [])
  const { isLoading, data: scimConfig } = useGetSCIM({ enabled: open })

  return <Dialog open={open} onOpenChange={onOpenChange} {...props}>
    <DialogContent>
      <DialogHeader>
        <div className='mb-2 flex items-center justify-between pr-8'>
          <DialogTitle>{t('scim.title', { ns: 'authentication' })}</DialogTitle>
          {!scimSettings ? <div className='shrink-0'><Loading /></div> : <EnableOrDisableSCIMDialog />}
        </div>
        <DialogDescription>
          <span>{t('scim.description', { ns: 'authentication' })}</span>
        </DialogDescription>
      </DialogHeader>
      {isLoading
        ? <div className="flex h-32 items-center justify-center">
          <Loading />
        </div>
        : <div className='flex flex-col gap-y-4'>
          <div className='flex h-8 items-center gap-x-1'>
            <Label>{t('scim.info.lastSyncTime', { ns: 'authentication' })}</Label>
            <span className='text-muted-foreground'>{scimSettings?.lastSyncTime ? dayjs(scimSettings.lastSyncTime).format('YYYY-MM-DD HH:mm') : '-'}</span>
          </div>
          <div className='flex h-8 items-center gap-x-1'>
            <Label>{t('scim.info.urlLabel', { ns: 'authentication' })}</Label>
            <span className='text-muted-foreground'>{scimUrl}</span>
          </div>
          <div className='flex h-8 items-center gap-x-1'>
            <Label>{t('scim.info.tokenLabel', { ns: 'authentication' })}</Label>
            {
              scimConfig?.maskedToken
                ? <div className='flex items-center'><span className='text-muted-foreground'>{scimConfig.maskedToken}</span><Button variant='link' onClick={handleOpenAddScimDialog}><LucideRefreshCw /><span>{t('scim.reGenerate.button', { ns: 'authentication' })}</span></Button></div>
                : <div className='flex items-center'><span className='text-muted-foreground'>{t('scim.notGenerate', { ns: 'authentication' })}</span><Button variant='link' onClick={handleOpenAddScimDialog}>{t('scim.generate.button', { ns: 'authentication' })}</Button></div>
            }
          </div>
        </div>
      }
    </DialogContent>
    <AddSCIMDialog hadGenerated={!!scimConfig?.maskedToken} open={openAddScimDialog} onOpenChange={v => setOpenAddScimDialog(v)} />
  </Dialog>
}

export default memo(SCIMSyncDialog)
