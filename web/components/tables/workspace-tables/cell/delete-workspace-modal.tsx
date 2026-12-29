'use client'
import type { FC } from 'react'
import React, { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { useDeleteWorkspace } from '@/services/workspaces'
import InputConfirmationModal from '@/components/base/input-confirmation-modal'
import { toast } from 'sonner'
import { useWorkspaceStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
}

const DeleteWorkspaceModal: FC<AlertModalProps> = ({
  isOpen,
  onClose,
}) => {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const { isPending: loading, mutateAsync: deleteWorkspace } = useDeleteWorkspace()
  const handleConfirm = useCallback(() => {
    deleteWorkspace({ id: workspace?.id }).then(() => {
      toast.success(t('delete.successTip', { ns: 'workspace' }))
      onClose()
    })
  }, [deleteWorkspace, onClose, t, workspace])

  return (
    <InputConfirmationModal
      title={t('delete.title', {
        ns: 'workspace',
        workspaceName: workspace?.name,
        interpolation: {
          escapeValue: false,
        },
      })}
      description={t('delete.description', { ns: 'workspace' })}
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

export default React.memo(DeleteWorkspaceModal)
