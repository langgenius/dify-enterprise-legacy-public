'use client'
import type { FC } from 'react'
import React, { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Modal } from '@/components/ui/modal'

type InputConfirmationModalProps = {
  isOpen: boolean
  onClose: () => void
  onConfirm: () => void | Promise<void>
  title: string
  description: string
  inputLabel: string
  confirmationValue: string
  cancelLabel: string
  confirmLabel: string
  loading?: boolean
  cancelDisabled?: boolean
}

const InputConfirmationModal: FC<InputConfirmationModalProps> = ({
  isOpen,
  onClose,
  onConfirm,
  title,
  description,
  inputLabel,
  confirmationValue,
  cancelLabel,
  confirmLabel,
  loading = false,
  cancelDisabled = loading,
}) => {
  const [value, setValue] = useState('')
  const handleClose = () => {
    setValue('')
    onClose()
  }
  const handleConfirm = () => {
    if (loading || value !== confirmationValue)
      return
    onConfirm()
  }

  return (
    <Modal
      title={title}
      description={description}
      isOpen={isOpen}
      onClose={handleClose}
    >
      <Label>{inputLabel}</Label>
      <Input className='mt-2' value={value} onChange={e => setValue(e.target.value)} />
      <div className="flex w-full items-center justify-end space-x-2 pt-6">
        <Button disabled={cancelDisabled} variant="outline" onClick={handleClose}>
          {cancelLabel}
        </Button>
        <Button disabled={loading || value !== confirmationValue} variant="destructive" onClick={handleConfirm}>
          {confirmLabel}
        </Button>
      </div>
    </Modal>
  )
}

export default React.memo(InputConfirmationModal)
