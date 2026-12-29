'use client'
import type { FC } from 'react'
import React, { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import PasswordDisplayModal from '@/components/base/password-display-modal'
import { useCreateMember } from '@/services/members'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import type { MemberFormValue } from './components/member-info-form'
import MemberInfoForm from './components/member-info-form'

const AddMemberDialog: FC = () => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const { mutateAsync: addMember } = useCreateMember()

  const [newPasswordModalStatus, setNewPasswordModalStatus] = useState(false)
  const handleSubmit = useCallback(async (values: MemberFormValue) => {
    const res = await addMember({
      name: values.name,
      email: values.email,
      status: values.status,
    })
    setOpen(false)
    // open new password modal
    setPassword(res.password!)
    setNewPasswordModalStatus(true)
  }, [addMember])
  return (
    <>
      <PasswordDisplayModal
        title={t('password.title', { ns: 'member' })}
        description={t('password.description', { ns: 'member' })}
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
            <DialogTitle>{t('add.title', { ns: 'member' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <MemberInfoForm defaultValues={{
            name: '',
            email: '',
            status: 'active',
          }} onSubmitAction={handleSubmit} />
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(AddMemberDialog)
