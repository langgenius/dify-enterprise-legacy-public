'use client'
import type { FC } from 'react'
import React, { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useCreateWorkspace } from '@/services/workspaces'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { toast } from 'sonner'
import WorkspaceInfoForm from '../components/workspace-info-form'

const AddWorkspaceDialog: FC = () => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { mutateAsync: addWorkspace } = useCreateWorkspace()
  const handleSubmit = useCallback(async (value: {
    name: string,
    status: string,
    email: string
  }) => {
    await addWorkspace({
      name: value.name,
      status: value.status,
      email: value.email,
    })
    toast.success(t('add.successTip', { ns: 'workspace' }))
    setOpen(false)
  }, [addWorkspace, t, setOpen])
  return (
    <>
      <Dialog
        open={open}
        onOpenChange={setOpen}
      >
        <DialogTrigger asChild>
          <Button>
            {t('add', { ns: 'common' })}
          </Button>
        </DialogTrigger>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t('add.title', { ns: 'workspace' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          {open && <WorkspaceInfoForm defaultValues={{
            name: '',
            email: '',
            status: 'normal',
          }} onSubmitAction={handleSubmit} />}
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(AddWorkspaceDialog)
