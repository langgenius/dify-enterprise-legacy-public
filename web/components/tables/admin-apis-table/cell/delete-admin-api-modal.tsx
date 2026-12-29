'use client'
import type { FC } from 'react'
import React from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import InputConfirmationModal from '@/components/base/input-confirmation-modal'
import { useDeleteAdminApi } from '@/services/admin-apis'
import { useAdminAPIStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
}

const DeleteAdminApiModal: FC<AlertModalProps> = ({
  isOpen,
  onClose,
}) => {
  const { t } = useTranslation()
  const { adminAPI } = useAdminAPIStore()
  const { mutateAsync, isPending } = useDeleteAdminApi()

  const handleConfirm = async () => {
    try {
      await mutateAsync({ id: adminAPI!.id })
      toast.success(t('delete.successTip', { ns: 'adminApis' }))
      onClose()
    }
    catch (error) { console.error(error) }
  }

  return (
    <InputConfirmationModal
      title={t('delete.title', {
        ns: 'adminApis',
        adminApiName: adminAPI?.name,
        interpolation: {
          escapeValue: false,
        },
      })}
      description={t('delete.description', { ns: 'adminApis' })}
      inputLabel={t('modalDeleteConfirmTip', { ns: 'common' })}
      confirmationValue="DELETE"
      cancelLabel={t('cancel', { ns: 'common' })}
      confirmLabel={t('delete', { ns: 'common' })}
      isOpen={isOpen}
      onClose={onClose}
      onConfirm={handleConfirm}
      loading={isPending}
      cancelDisabled={false}
    />
  )
}

export default React.memo(DeleteAdminApiModal)
