import { useCallback, useState } from 'react'
import { Button } from '@/components/ui/button'
import { useAbortEnvConfigChanges, useAbortResourceConfigChanges, useRestartPluginInstance } from '@/services/plugin-manage'
import { useTranslation } from 'react-i18next'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '../ui/dialog'

export type ConfigConfirmModalProps = {
  instanceId: string
  source: 'env' | 'resource'
  buttonProps?: React.ComponentProps<typeof Button>
  buttonText?: string
  label: string
  onCompleted?: () => void
}

export const ConfigConfirmModal = ({
  instanceId,
  source,
  buttonProps,
  buttonText,
  label,
  onCompleted,
}: ConfigConfirmModalProps) => {
  const { t } = useTranslation()
  const [isOpen, setIsOpen] = useState(false)
  const { mutateAsync: abortEnvConfigChanges } = useAbortEnvConfigChanges(instanceId)
  const { mutateAsync: abortResourceConfigChanges } = useAbortResourceConfigChanges(instanceId)
  const { mutateAsync: restartAndApplyChanges } = useRestartPluginInstance()
  const onCancel = source === 'env' ? abortEnvConfigChanges : abortResourceConfigChanges
  const [isCancelLoading, setIsCancelLoading] = useState(false)
  const [isConfirmLoading, setIsConfirmLoading] = useState(false)

  const handleCancel = async () => {
    setIsCancelLoading(true)
    try {
      await onCancel()
      setIsOpen(false)
      onCompleted?.()
    }
    finally {
      setIsCancelLoading(false)
    }
  }

  const handleConfirm = useCallback(async () => {
    setIsConfirmLoading(true)
    try {
      await restartAndApplyChanges({ id: instanceId })
      setIsOpen(false)
      onCompleted?.()
    }
    finally {
      setIsConfirmLoading(false)
    }
  }, [instanceId, restartAndApplyChanges, onCompleted])

  return (
    <>
      <Button {...buttonProps} onClick={() => setIsOpen(true)}>
        {buttonText || t('confirm', { ns: 'common' })}
      </Button>
      <Dialog
        open={isOpen}
        onOpenChange={v => setIsOpen(v)}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('config.confirm.title', { ns: 'pluginManage' })}</DialogTitle>
          </DialogHeader>
          <DialogDescription className='space-y-2'>
            <p>{t('config.confirm.description', {
              ns: 'pluginManage',
              label,
            })}</p>
            <p>{t('config.confirm.description2', { ns: 'pluginManage' })}</p>
          </DialogDescription>
          <div>
            <p className="text-destructive">{t('config.confirm.warning', { ns: 'pluginManage' })}</p>
          </div>
          <DialogFooter className="flex w-full items-center justify-end space-x-2 pt-6">
            <Button variant="outline" onClick={handleCancel} loading={isCancelLoading} disabled={isCancelLoading || isConfirmLoading}>
              {t('cancel', { ns: 'common' })}
            </Button>
            <Button onClick={handleConfirm} loading={isConfirmLoading} disabled={isConfirmLoading || isCancelLoading}>
              {t('confirm', { ns: 'common' })}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
