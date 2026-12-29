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

import { useUpdateWorkspace } from '@/services/workspaces'
import { useWorkspaceStore } from '../store'
import type { WorkspaceFormValue } from '../components/workspace-info-form'
import WorkspaceInfoForm from '../components/workspace-info-form'
import Loading from '@/components/loading'

type EditWorkspaceDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const EditWorkspaceDialog: FC<EditWorkspaceDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const { mutateAsync: updateWorkspace } = useUpdateWorkspace()

  const handleSubmit = useCallback(async (value: WorkspaceFormValue) => {
    await updateWorkspace({
      id: workspace?.id,
      name: value.name,
      status: value.status,
    })
    toast.success(t('edit.successTip', { ns: 'workspace' }))
    setOpen(false)
  }, [updateWorkspace, workspace, t, setOpen])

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
            <DialogTitle>{t('edit.title', { ns: 'workspace' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          {!workspace && <div className='flex h-56 items-center justify-center'><Loading /></div>}
          {workspace && <WorkspaceInfoForm edit defaultValues={{
            name: workspace.name || '',
            email: workspace.owner?.email || '',
            status: workspace.status || 'normal',
          }} onSubmitAction={handleSubmit} />}

        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(EditWorkspaceDialog)
