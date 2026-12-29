'use client'
import type { FC } from 'react'
import React from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/ui/modal'
import { useResetMemberPassword } from '@/services/members'
import type { ResetMemberPasswordReply } from '@/server/api/enterprise'
import { useMemberStore } from '../store'

type AlertModalProps = {
  isOpen: boolean
  onClose: () => void
  onConfirm: (v: ResetMemberPasswordReply) => void
}

const ResetPasswordModel: FC<AlertModalProps> = ({
  isOpen,
  onClose,
  onConfirm,
}) => {
  const { t } = useTranslation()
  const { member } = useMemberStore()
  const { isPending: loading, mutateAsync: resetPassword } = useResetMemberPassword()

  const handleConfirm = () => {
    resetPassword({ id: member?.account?.id }).then((res) => {
      onConfirm(res)
    })
  }

  return (
    <Modal
      title={t('reset.title', {
        ns: 'member',
        username: member?.account?.name,
      })}
      description={t('reset.description', { ns: 'member' })}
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
