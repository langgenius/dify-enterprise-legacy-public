'use client'
import type { FC } from 'react'
import React from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/ui/modal'
import InputConfirmationModal from '@/components/base/input-confirmation-modal'
import { useDeleteMember } from '@/services/members'
import { useMemberStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
}

const DeleteMemberModal: FC<AlertModalProps> = ({
  isOpen,
  onClose,
}) => {
  const { t } = useTranslation()
  const member = useMemberStore(s => s.member)
  const { isPending: loading, mutateAsync: deleteMember } = useDeleteMember()
  const handleConfirm = () => {
    deleteMember({ id: member?.account?.id })
      .then(() => {
        onClose()
      })
  }
  const ownsAnyWorkspace = Boolean(member?.ownsAnyWorkspace)
  if (ownsAnyWorkspace) {
    return <Modal
      title={t('cannotDelete.title', {
        ns: 'member',
        username: member?.account?.name,
      })}
      description={t('cannotDelete.description', { ns: 'member' })}
      isOpen={isOpen}
      onClose={onClose}
    >
      <p>{t('cannotDelete.deleteOwnerTip', { ns: 'member' })}</p>
      <div className="flex w-full items-center justify-end space-x-2 pt-6">
        <Button variant="outline" onClick={onClose}>
          {t('confirm', { ns: 'common' })}
        </Button>
      </div>
    </Modal>
  }
  return (
    <InputConfirmationModal
      title={t('delete.title', {
        ns: 'member',
        username: member?.account?.name,
      })}
      description={t('delete.description', { ns: 'member' })}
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

export default React.memo(DeleteMemberModal)
