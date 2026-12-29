'use client'
import type { FC } from 'react'
import React, { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useGetDefaultWorkspace, useSetDefaultWorkspace, useUnsetDefaultWorkspace } from '@/services/workspaces'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useWorkspaceStore } from '../store'

type DefaultWorkspaceModalProps = {
  isOpen: boolean
  onClose: () => void
  isDefault: boolean
}

const DefaultWorkspaceModal: FC<DefaultWorkspaceModalProps> = ({
  isOpen,
  onClose,
  isDefault,
}) => {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const { data: defaultWorkspaceData } = useGetDefaultWorkspace()
  const { isPending: setLoading, mutateAsync: setDefaultWorkspace } = useSetDefaultWorkspace()
  const { isPending: unsetLoading, mutateAsync: unsetDefaultWorkspace } = useUnsetDefaultWorkspace()
  const loading = setLoading || unsetLoading

  const handleConfirm = useCallback(() => {
    if (isDefault) {
      unsetDefaultWorkspace({}).then(() => {
        toast.success(t('defaultWorkspace.unsetSuccessTip', { ns: 'workspace' }))
        onClose()
      }).catch(() => {})
    }
    else {
      setDefaultWorkspace({ id: workspace?.id }).then(() => {
        toast.success(t('defaultWorkspace.setSuccessTip', { ns: 'workspace' }))
        onClose()
      }).catch(() => {})
    }
  }, [isDefault, workspace, setDefaultWorkspace, unsetDefaultWorkspace, onClose, t])

  const onChange = (open: boolean) => {
    if (!open)
      onClose()
  }

  return (
    <Dialog open={isOpen} onOpenChange={onChange}>
      <DialogContent>
        <DialogHeader className="flex flex-col gap-4 text-left">
          <DialogTitle className="text-left">
            {t(isDefault ? 'defaultWorkspace.unsetTitle' : 'defaultWorkspace.setTitle', {
              ns: 'workspace',
              workspaceName: workspace?.name,
              interpolation: {
                escapeValue: false,
              },
            })}
          </DialogTitle>
          <DialogDescription className="text-left">
            {t(isDefault ? 'defaultWorkspace.unsetDescription'
              : (defaultWorkspaceData?.workspace
                ? 'defaultWorkspace.setDescription.hasDefault'
                : 'defaultWorkspace.setDescription.noDefault'), {
              ns: 'workspace',
              workspaceName: workspace?.name,
              currentDefaultName: defaultWorkspaceData?.workspace?.name,
              interpolation: {
                escapeValue: false,
              },
            })}
          </DialogDescription>
        </DialogHeader>
        <div className="flex w-full items-center justify-end space-x-2 pt-6">
          <Button disabled={loading} variant="outline" onClick={onClose}>
            {t('cancel', { ns: 'common' })}
          </Button>
          <Button disabled={loading} loading={loading} onClick={handleConfirm}>
            {t('confirm', { ns: 'common' })}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export default React.memo(DefaultWorkspaceModal)
