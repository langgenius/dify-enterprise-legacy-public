'use client'
import type { FC } from 'react'
import React, { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useUpdateSystemUser } from '@/services/system-users'
import { useSystemUserStore } from '../store'
import type { SystemUserFormValue } from '../components/system-user-info-form'
import SystemUserInfoForm from '../components/system-user-info-form'
import Loading from '@/components/loading'

type EditSystemUserDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const EditSystemUserDialog: FC<EditSystemUserDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { systemUser } = useSystemUserStore()

  const { mutateAsync: updateSystemUser } = useUpdateSystemUser()

  const handleSubmit = useCallback(async (values: SystemUserFormValue) => {
    await updateSystemUser({
      id: systemUser!.account!.id!,
      name: values.name,
      email: values.email,
      status: values.status,
    })

    toast.success(t('edit.successTip', { ns: 'settings' }))
    setOpen(false)
  }, [updateSystemUser, systemUser, t, setOpen])

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          setOpen(isOpen)
        }}
      >
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t('edit.title', { ns: 'settings' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          {systemUser && <SystemUserInfoForm defaultValues={{
            name: systemUser.account!.name!,
            email: systemUser.account!.email!,
            status: systemUser.status!,
          }} onSubmitAction={handleSubmit} />}
          {!systemUser && <div className='flex h-56 items-center justify-center'><Loading /></div>}
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(EditSystemUserDialog)
