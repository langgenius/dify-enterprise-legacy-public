'use client'
import { Edit, Key, LucideWorkflow, MessagesSquare, MoreHorizontal, Trash } from 'lucide-react'
import type { FC } from 'react'
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import PasswordDisplayModal from '@/components/base/password-display-modal'
import ResetPasswordModel from './reset-password-modal'
import EditMemberDialog from './edit-member-dialog'
import DeleteMemberModal from './delete-member-modal'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Button } from '@/components/ui/button'
import type { AccountDetail, ResetMemberPasswordReply } from '@/server/api/enterprise'
import { useMemberStore } from '../store'
import { useGlobalStore } from '@/context/global-context'

type CellActionProps = {
  data: AccountDetail
  contactAction?: {
    disabled: boolean
    onSelect: () => void
    triggerRef: (button: HTMLButtonElement | null) => void
  }
}

const CellAction: FC<CellActionProps> = ({ data, contactAction }) => {
  const { t } = useTranslation()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const updateMember = useMemberStore(s => s.updateMember)
  const setShowEditMemberGroupDialog = useMemberStore(state => state.setShowEditMemberGroupDialog)
  const [password, setPassword] = useState('')

  const [editMemberStatus, setEditMemberStatus] = useState(false)
  const [deleteModalStatus, setDeleteModalStatus] = useState(false)
  const [resetPasswordModalStatus, setResetPasswordModalStatus]
    = useState(false)
  const [newPasswordModalStatus, setNewPasswordModalStatus] = useState(false)

  const resetPasswordConfirm = (res: ResetMemberPasswordReply) => {
    setResetPasswordModalStatus(false)
    setNewPasswordModalStatus(true)
    setPassword(res.password!)
  }
  return (
    <>
      <EditMemberDialog
        open={editMemberStatus}
        setOpen={setEditMemberStatus}
      />
      <ResetPasswordModel
        isOpen={resetPasswordModalStatus}
        onClose={() => setResetPasswordModalStatus(false)}
        onConfirm={resetPasswordConfirm}
      />
      <PasswordDisplayModal
        title={t('password.title', { ns: 'member' })}
        description={t('password.description', { ns: 'member' })}
        doneLabel={t('done', { ns: 'common' })}
        password={password}
        isOpen={newPasswordModalStatus}
        onClose={() => setNewPasswordModalStatus(false)}
      />
      <DeleteMemberModal
        isOpen={deleteModalStatus}
        onClose={() => setDeleteModalStatus(false)}
      />
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button ref={contactAction?.triggerRef} variant="ghost" className="h-8 w-8 p-0">
            <span className="sr-only">{t('openMenu', { ns: 'common' })}</span>
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={scimSettings.enabled} onClick={() => {
            updateMember(data)
            setEditMemberStatus(true)
          }}>
            <Edit className="mr-2 h-4 w-4" /> {t('edit', { ns: 'common' })}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={scimSettings.enabled} onClick={() => {
            updateMember(data)
            setShowEditMemberGroupDialog(true)
          }}>
            <LucideWorkflow className="mr-2 h-4 w-4" /> {t('editGroup', { ns: 'member' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateMember(data)
            setResetPasswordModalStatus(true)
          }}>
            <Key className="mr-2 h-4 w-4" /> {t('resetPassword', { ns: 'common' })}
          </DropdownMenuItem>
          {contactAction && (
            <DropdownMenuItem disabled={contactAction.disabled} onSelect={contactAction.onSelect}>
              <MessagesSquare className="mr-2 h-4 w-4" /> {t('actions.changeIdentity', { ns: 'contacts' })}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem disabled={scimSettings.enabled} onClick={() => {
            updateMember(data)
            setDeleteModalStatus(true)
          }}>
            <Trash className="mr-2 h-4 w-4" /> {t('delete', { ns: 'common' })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

export default React.memo(CellAction)
