'use client'
import type { FC } from 'react'
import React from 'react'
import { useTranslation } from 'react-i18next'
import InputConfirmationModal from '@/components/base/input-confirmation-modal'
import { useDeleteSystemUser } from '@/services/system-users'
import { toast } from 'sonner'
import { useSystemUserStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
}

const DeleteUserModal: FC<AlertModalProps> = ({
  isOpen,
  onClose,
}) => {
  const { t } = useTranslation()
  const { systemUser } = useSystemUserStore()
  const { isPending: loading, mutateAsync: deleteSystemUser } = useDeleteSystemUser()

  const handleConfirm = () => {
    deleteSystemUser({ id: systemUser!.account!.id }).then(() => {
      toast.success(t('delete.successTip', { ns: 'settings' }))
    })
  }

  return (
    <InputConfirmationModal
      title={t('delete.title', {
        ns: 'settings',
        username: systemUser?.account?.name,
      })}
      description={t('delete.description', { ns: 'settings' })}
      inputLabel={t('modalDeleteConfirmTip', { ns: 'common' })}
      confirmationValue="DELETE"
      cancelLabel={t('cancel', { ns: 'common' })}
      confirmLabel={t('delete', { ns: 'common' })}
      isOpen={isOpen}
      onClose={onClose}
      onConfirm={handleConfirm}
      loading={loading}
    />
  )
}

export default React.memo(DeleteUserModal)
