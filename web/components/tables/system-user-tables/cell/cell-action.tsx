'use client'
import { Edit, Key, MoreHorizontal, Trash } from 'lucide-react'
import type { FC } from 'react'
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import PasswordDisplayModal from '@/components/base/password-display-modal'
import DeleteUserModal from './delete-user-modal'
import ResetPasswordModel from './reset-password-modal'
import EditSystemUserDialog from './edit-user-dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Button } from '@/components/ui/button'
import type { AccountDetail } from '@/server/api/enterprise'
import { useSystemUserStore } from '../store'
import { useGlobalStore } from '@/context/global-context'

type CellActionProps = {
  data: AccountDetail
}

const CellAction: FC<CellActionProps> = ({ data }) => {
  const { t } = useTranslation()
  const { updateSystemUser } = useSystemUserStore()
  const userInfo = useGlobalStore(s => s.userInfo)

  const [editSystemUserStatus, setEditSystemUserStatus] = useState(false)
  const [deleteModalStatus, setDeleteModalStatus] = useState(false)
  const [resetPasswordModalStatus, setResetPasswordModalStatus]
    = useState(false)
  const [newPasswordModalStatus, setNewPasswordModalStatus] = useState(false)

  const [password, setPassword] = useState('')
  const resetPasswordConfirm = (newPassword: string) => {
    setResetPasswordModalStatus(false)
    setNewPasswordModalStatus(true)
    setPassword(newPassword)
  }

  return (
    <>
      <EditSystemUserDialog
        open={editSystemUserStatus}
        setOpen={setEditSystemUserStatus}
      />
      <ResetPasswordModel
        isOpen={resetPasswordModalStatus}
        onClose={() => setResetPasswordModalStatus(false)}
        onConfirm={resetPasswordConfirm}
      />
      <PasswordDisplayModal
        title={t('password.addTitle', { ns: 'settings' })}
        description={t('password.addDescription', { ns: 'settings' })}
        doneLabel={t('done', { ns: 'common' })}
        password={password}
        isOpen={newPasswordModalStatus}
        onClose={() => setNewPasswordModalStatus(false)}
      />
      <DeleteUserModal
        isOpen={deleteModalStatus}
        onClose={() => setDeleteModalStatus(false)}
      />
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" className="h-8 w-8 p-0">
            <span className="sr-only">{t('openMenu', { ns: 'common' })}</span>
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => {
            updateSystemUser(data)
            setEditSystemUserStatus(true)
          }}>
            <Edit className="mr-2 h-4 w-4" /> {t('edit', { ns: 'common' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateSystemUser(data)
            setResetPasswordModalStatus(true)
          }}>
            <Key className="mr-2 h-4 w-4" /> {t('resetPassword', { ns: 'common' })}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={userInfo?.email === data.account?.email} onClick={() => {
            updateSystemUser(data)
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
