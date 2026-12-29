'use client'

import { useTranslation } from 'react-i18next'
import { Modal } from '@/components/ui/modal'
import { Button } from '@/components/ui/button'

export type ConfirmType = 'save' | 'changeEndpoint'

type ConfirmDialogProps = {
  isOpen: boolean
  type: ConfirmType
  onClose: () => void
  onConfirm: () => void
  isPending: boolean
}

export function ConfirmDialogs({
  isOpen,
  type,
  onClose,
  onConfirm,
  isPending,
}: ConfirmDialogProps) {
  const { t } = useTranslation()

  const txPrefix = type === 'save' ? 'saveConfig' : 'changeEndpoint'

  return (
    <Modal
      title={t(`${txPrefix}.title`, { ns: 'otel' })}
      description={t(`${txPrefix}.description`, { ns: 'otel' })}
      isOpen={isOpen}
      onClose={onClose}
    >
      <div className='flex w-full items-center justify-end gap-2 pt-6'>
        <Button
          variant='outline'
          disabled={isPending}
          loading={isPending}
          onClick={onClose}
        >
          {t(`${txPrefix}.cancel`, { ns: 'otel' })}
        </Button>
        <Button disabled={isPending} loading={isPending} onClick={onConfirm}>
          {t(`${txPrefix}.confirm`, { ns: 'otel' })}
        </Button>
      </div>
    </Modal>
  )
}
