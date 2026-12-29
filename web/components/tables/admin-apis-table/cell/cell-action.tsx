'use client'
import { MoreHorizontal, Trash } from 'lucide-react'
import type { FC } from 'react'
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import DeleteAdminApiModal from './delete-admin-api-modal'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Button } from '@/components/ui/button'
import type { SecretKey } from '@/server/api/enterprise'
import { useAdminAPIStore } from '../store'

type CellActionProps = {
  data: SecretKey
}

const CellAction: FC<CellActionProps> = ({ data }) => {
  const { t } = useTranslation()

  const [showDeleteModal, setShowDeleteModal] = useState(false)
  const { updateAdminAPI } = useAdminAPIStore()

  return (
    <>
      <DeleteAdminApiModal
        isOpen={showDeleteModal}
        onClose={() => setShowDeleteModal(false)}
      />
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" className="h-8 w-8 p-0">
            <span className="sr-only">{t('openMenu', { ns: 'common' })}</span>
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => {
            updateAdminAPI(data)
            setShowDeleteModal(true)
          }}>
            <Trash className="mr-2 h-4 w-4" /> {t('delete', { ns: 'common' })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

export default React.memo(CellAction)
