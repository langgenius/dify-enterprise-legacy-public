'use client'

import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

import { useCallback, useState } from 'react'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '../ui/dialog'

type ToggleServiceDialogProps = {
  title: string
  description: string
  onConfirmAction: () => Promise<void>
  children: React.ReactNode
}

export default function ToggleServiceDialog({ title, description, onConfirmAction, children }: ToggleServiceDialogProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [isPending, setIsPending] = useState(false)
  const handleConfirm = useCallback(async () => {
    try {
      setIsPending(true)
      await onConfirmAction()
      setOpen(false)
    }
    finally {
      setIsPending(false)
    }
  }, [onConfirmAction])
  return (<Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>{children}</DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='outline'>
            {t('stopService.cancel', { ns: 'otel' })}
          </Button>
        </DialogClose>
        <Button disabled={isPending} loading={isPending} onClick={handleConfirm}>
          {t('stopService.confirm', { ns: 'otel' })}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
  )
}
