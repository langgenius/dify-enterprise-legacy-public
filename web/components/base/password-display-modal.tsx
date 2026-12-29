'use client'
import type { FC } from 'react'
import React from 'react'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/ui/modal'

type PasswordDisplayModalProps = {
  password: string
  title: string
  description: string
  doneLabel: string
  isOpen: boolean
  onClose: () => void
}

const PasswordDisplayModal: FC<PasswordDisplayModalProps> = ({
  password,
  title,
  description,
  doneLabel,
  isOpen,
  onClose,
}) => {
  return (
    <Modal
      title={title}
      description={description}
      isOpen={isOpen}
      onClose={onClose}
    >
      <div className="flex w-full items-center justify-center">
        <span className="text-lg font-semibold text-blue-600">{password}</span>
      </div>
      <div className="flex w-full items-center justify-end space-x-2 pt-6">
        <Button variant="outline" onClick={onClose}>
          {doneLabel}
        </Button>
      </div>
    </Modal>
  )
}

export default React.memo(PasswordDisplayModal)
