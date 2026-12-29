'use client'

import type { FC } from 'react'
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { Role } from '@/types/rbac'
import { useDeleteRole, useDeleteRoleTemplate } from '@/services/rbac'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

type DeleteRoleDialogProps = {
  isOpen: boolean
  role: Role | null
  templateMode?: boolean
  onClose: () => void
}

type DeleteRoleDialogContentProps = {
  role: Role | null
  templateMode?: boolean
  onClose: () => void
}

const DeleteRoleDialogContent: FC<DeleteRoleDialogContentProps> = ({
  role,
  templateMode = false,
  onClose,
}) => {
  const { t } = useTranslation()
  const [value, setValue] = useState('')
  const { isPending: loading, mutateAsync: deleteRole } = useDeleteRole()
  const { isPending: templateLoading, mutateAsync: deleteRoleTemplate } = useDeleteRoleTemplate()

  const handleConfirm = async () => {
    try {
      if (templateMode)
        await deleteRoleTemplate({ id: role?.id })
      else
        await deleteRole({ id: role?.id })
      toast.success(t('deleteRole.success', { ns: 'rbac' }))
      onClose()
    }
    catch (error) {
      if ((error as { code?: string })?.code === 'unauthorized')
        toast.error(t('deleteRole.noPermission', { ns: 'rbac' }))
      console.error('Failed to delete role:', error)
    }
  }

  return (
    <>
      <Label>{t('modalDeleteConfirmTip', { ns: 'common' })}</Label>
      <Input className='mt-2' value={value} onChange={e => setValue(e.target.value)} />
      <div className="flex w-full items-center justify-end space-x-2 pt-6">
        <Button disabled={loading} variant="outline" onClick={onClose}>
          {t('cancel', { ns: 'common' })}
        </Button>
        <Button disabled={loading || templateLoading || value !== 'DELETE'} variant="destructive" onClick={handleConfirm}>
          {t('remove', { ns: 'common' })}
        </Button>
      </div>
    </>
  )
}

const DeleteRoleDialog: FC<DeleteRoleDialogProps> = ({
  isOpen,
  role,
  templateMode = false,
  onClose,
}) => {
  const { t } = useTranslation()
  const contentKey = [role?.id ?? 'empty', isOpen ? 'open' : 'closed'].join(':')
  const onChange = (open: boolean) => {
    if (!open)
      onClose()
  }

  return (
    <Dialog open={isOpen} onOpenChange={onChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="pr-6 leading-6 break-all">
            {t('deleteRole.title', {
              ns: 'rbac',
              roleName: role?.name,
              interpolation: {
                escapeValue: false,
              },
            })}
          </DialogTitle>
          <DialogDescription>{t('deleteRole.description', { ns: 'rbac' })}</DialogDescription>
        </DialogHeader>
        <div>
          {isOpen && (
            <DeleteRoleDialogContent
              key={contentKey}
              role={role}
              templateMode={templateMode}
              onClose={onClose}
            />
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

export default React.memo(DeleteRoleDialog)
