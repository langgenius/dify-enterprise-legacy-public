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

import { useUpdateMember } from '@/services/members'
import { useMemberStore } from '../store'
import type { MemberFormValue } from '../components/member-info-form'
import MemberInfoForm from '../components/member-info-form'

type EditMemberDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const EditMemberDialog: FC<EditMemberDialogProps> = ({
  open,
  setOpen,
}) => {
  const { member } = useMemberStore()
  const { t } = useTranslation()
  const { mutateAsync: updateMember } = useUpdateMember()

  const handleSubmit = useCallback(async (values: MemberFormValue) => {
    await updateMember({
      id: member?.account?.id,
      name: values.name,
      email: values.email,
      status: values.status,
    })
    toast.success(t('edit.successTip', { ns: 'member' }))
    setOpen(false)
  }, [updateMember, member, t, setOpen])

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
            <DialogTitle>{t('edit.title', { ns: 'member' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <MemberInfoForm defaultValues={{
            name: member?.account?.name || '',
            email: member?.account?.email || '',
            status: member?.status || 'active',
          }} onSubmitAction={handleSubmit} />
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(EditMemberDialog)
