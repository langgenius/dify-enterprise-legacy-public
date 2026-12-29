'use client'
import type { FC } from 'react'
import React, { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import InputConfirmationModal from '@/components/base/input-confirmation-modal'
import { useDeleteAuthSettings } from '@/services/authentication'
import { toast } from 'sonner'
import { useAuthenticationStore } from './store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
}

const DeleteIdentityProviderModal: FC<AlertModalProps> = ({
  isOpen,
  onClose,
}) => {
  const { t } = useTranslation()
  const { isPending: loading, mutateAsync: deleteAuthSettings } = useDeleteAuthSettings()
  const ssoType = useAuthenticationStore(s => s.ssoType)
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)

  const handleConfirm = useCallback(() => {
    deleteAuthSettings({
      ssoType,
      ssoSettings,
    }).then(() => {
      toast.success(t('deleteDialog.deleteSuccess', { ns: 'authentication' }))
      onClose?.()
    })
  }, [deleteAuthSettings, onClose, ssoSettings, ssoType, t])

  return (
    <InputConfirmationModal
      title={t('deleteDialog.title', { ns: 'authentication' })}
      description={t('deleteDialog.message', { ns: 'authentication' })}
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

export default DeleteIdentityProviderModal
