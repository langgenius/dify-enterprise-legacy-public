'use client'
import type { FC } from 'react'
import React, { useCallback, useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import PasswordDisplayModal from '@/components/base/password-display-modal'
import { useCreateSystemUser } from '@/services/system-users'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import type { SystemUserFormValue } from '../components/system-user-info-form'
import SystemUserInfoForm from '../components/system-user-info-form'

const AddSystemUserDialog: FC = () => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')

  const [newPasswordModalStatus, setNewPasswordModalStatus] = useState(false)

  const { mutateAsync: addSystemUser } = useCreateSystemUser()

  const handleSubmit = useCallback(async (values: SystemUserFormValue) => {
    const res = await addSystemUser({
      name: values.name,
      email: values.email,
      status: values.status,
    })

    toast.success(t('add.successTip', { ns: 'settings' }))
    setOpen(false)
    // open new password modal
    setPassword(res.password!)
    setNewPasswordModalStatus(true)
  }, [addSystemUser, t, setOpen, setPassword, setNewPasswordModalStatus])
  return (
    <>
      <PasswordDisplayModal
        title={t('password.addTitle', { ns: 'settings' })}
        description={t('password.addDescription', { ns: 'settings' })}
        doneLabel={t('done', { ns: 'common' })}
        password={password}
        isOpen={newPasswordModalStatus}
        onClose={() => setNewPasswordModalStatus(false)}
      />
      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          setOpen(isOpen)
        }}
      >
        <DialogTrigger asChild>
          <Button>
            {t('add', { ns: 'common' })}
          </Button>
        </DialogTrigger>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t('add.title', { ns: 'settings' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <SystemUserInfoForm defaultValues={{
            name: '',
            email: '',
            status: 'active',
          }} onSubmitAction={handleSubmit} />
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(AddSystemUserDialog)
