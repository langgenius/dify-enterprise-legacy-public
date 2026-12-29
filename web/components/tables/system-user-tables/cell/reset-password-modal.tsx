'use client'
import type { FC } from 'react'
import React from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/ui/modal'
import { useResetUserPassword } from '@/services/system-users'
import { useSystemUserStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
  onConfirm: (v: string) => void
}

const ResetPasswordModel: FC<AlertModalProps> = ({
  isOpen,
  onClose,
  onConfirm,
}) => {
  const { t } = useTranslation()
  const { systemUser } = useSystemUserStore()
  const { isPending: loading, mutateAsync: resetUserPassword } = useResetUserPassword()

  const handleConfirm = () => {
    resetUserPassword({ id: systemUser?.account?.id }).then((res) => {
      onConfirm?.(res.password!)
    })
  }

  return (
    <Modal
      title={t('password.resetTitle', {
        ns: 'settings',
        username: systemUser?.account?.name,
      })}
      description={t('password.resetDescription', { ns: 'settings' })}
      isOpen={isOpen}
      onClose={onClose}
    >
      <div className="flex w-full items-center justify-end space-x-2 pt-6">
        <Button disabled={loading} variant="outline" onClick={onClose}>
          {t('cancel', { ns: 'common' })}
        </Button>
        <Button disabled={loading} variant="destructive" onClick={handleConfirm}>
          {t('reset', { ns: 'common' })}
        </Button>
      </div>
    </Modal>
  )
}

export default React.memo(ResetPasswordModel)
