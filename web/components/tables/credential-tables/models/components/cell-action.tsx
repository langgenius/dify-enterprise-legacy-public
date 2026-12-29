'use client'
import { useTranslation } from 'react-i18next'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EllipsisIcon } from 'lucide-react'
import { useCredentialStore } from '../../credential-store'
import { Button } from '@/components/ui/button'
import type { ListCredentialItem } from '@/server/api/plugin_manager'

type ToolsCellActionProps = {
  data: ListCredentialItem
}

export default function ToolsCellAction(props: ToolsCellActionProps) {
  const { t } = useTranslation()
  const updateCredential = useCredentialStore(s => s.setCredential)
  const setShowDistributeCredentialDialog = useCredentialStore(s => s.setShowDistributeCredentialDialog)
  const setShowDeleteCredentialDialog = useCredentialStore(s => s.setShowDeleteCredentialDialog)
  const setShowEditCredentialDialog = useCredentialStore(s => s.setShowEditCredentialDialog)
  const setIsDistributeAllWorkspace = useCredentialStore(s => s.setIsDistributeAllWorkspace)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant='ghost' size='icon' className='h-6 w-6'>
          <EllipsisIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem onClick={() => {
          updateCredential(props.data)
          setShowEditCredentialDialog(true)
        }}>{t('detail', { ns: 'common' })}</DropdownMenuItem>
        <DropdownMenuItem onClick={() => {
          updateCredential(props.data)
          setIsDistributeAllWorkspace(props.data.isAllTenant ?? false)
          setShowDistributeCredentialDialog(true)
        }}>{t('distribute.title', { ns: 'credentials' })}</DropdownMenuItem>
        <DropdownMenuItem onClick={() => {
          updateCredential(props.data)
          setShowDeleteCredentialDialog(true)
        }}>
          <span className='text-destructive'>{t('delete.title', { ns: 'credentials' })}</span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
