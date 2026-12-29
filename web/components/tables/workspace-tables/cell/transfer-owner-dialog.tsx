'use client'
import type { FC } from 'react'
import React, { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { PickedMember } from '@/components/base/member-picker'
import MemberPicker from '@/components/base/member-picker'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Field, FieldContent, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useTransferOwner } from '@/services/workspaces'
import { useWorkspaceStore } from '../store'

type TransferOwnerDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const TransferOwnerDialog: FC<TransferOwnerDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const [selected, setSelected] = useState<PickedMember | null>(null)
  const { mutate: transferOwner, isPending } = useTransferOwner()

  const selectedId = selected?.id
  const workspaceId = workspace?.id
  const currentOwnerId = workspace?.owner?.id
  const handleConfirm = useCallback(() => {
    if (!workspaceId || !currentOwnerId || !selectedId)
      return

    transferOwner({
      id: workspaceId,
      fromMemberId: currentOwnerId,
      newOwnerMemberId: selectedId,
    }, {
      onSuccess: () => {
        toast.success(t('transferOwner.successTip', { ns: 'workspace' }))
        setOpen(false)
      },
      onError: () => {
        toast.error(t('transferOwner.errorTip', { ns: 'workspace' }))
      },
    })
  }, [workspaceId, currentOwnerId, selectedId, transferOwner, setOpen, t])

  return (
    <Dialog
      open={open}
      onOpenChange={(isOpen) => {
        if (!isOpen)
          setSelected(null)

        setOpen(isOpen)
      }}
    >
      <DialogContent className="sm:max-w-[425px]">
        <DialogHeader>
          <DialogTitle>{t('transferOwner.title', { ns: 'workspace' })}</DialogTitle>
          <DialogDescription>
            {t('transferOwner.desc', {
              ns: 'workspace',
              name: workspace?.owner?.name,
              interpolation: {
                escapeValue: false,
              },
            })}
          </DialogDescription>
        </DialogHeader>
        <FieldGroup>
          <Field>
            <FieldContent>
              <FieldLabel>{t('transferOwner.newOwner', { ns: 'workspace' })}</FieldLabel>
              <MemberPicker
                workspaceId={workspaceId}
                excludeMemberId={currentOwnerId}
                value={selected}
                onChange={setSelected}
                placeholder={t('transferOwner.placeholder', { ns: 'workspace' })}
                searchPlaceholder={t('transferOwner.searchPlaceholder', { ns: 'workspace' })}
              />
            </FieldContent>
          </Field>
        </FieldGroup>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
          </DialogClose>
          <Button
            disabled={!selectedId || isPending}
            loading={isPending}
            onClick={handleConfirm}
          >
            {t('confirm', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default React.memo(TransferOwnerDialog)
