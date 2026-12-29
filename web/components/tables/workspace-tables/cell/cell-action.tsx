'use client'
import { Edit, MoreHorizontal, Repeat, Star, Trash, User, UserPlus, Workflow } from 'lucide-react'
import type { FC } from 'react'
import React, { useState } from 'react'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import JoinMemberDialog from '../join-member-dialog'
import EditWorkspaceDialog from './edit-workspace-dialog'
import DeleteWorkspaceModal from './delete-workspace-modal'
import DefaultWorkspaceModal from './default-workspace-modal'
import TransferOwnerDialog from './transfer-owner-dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Button } from '@/components/ui/button'
import type { Workspace } from '@/server/api/enterprise'
import { useWorkspaceStore } from '../store'
import { useGetDefaultWorkspace } from '@/services/workspaces'
import WorkspacePermissionSettingDialog from './workspace-permission-setting'

type CellActionProps = {
  data: Workspace
}

const CellAction: FC<CellActionProps> = ({ data }) => {
  const { t } = useTranslation()
  const router = useRouter()
  const { updateWorkspace } = useWorkspaceStore()

  const [editWorkspaceStatus, setEditWorkspaceStatus] = useState(false)
  const [deleteModalStatus, setDeleteModalStatus] = useState(false)
  const [openAddMemberDialog, setOpenAddMemberDialog] = useState(false)
  const [openTransferOwnerDialog, setOpenTransferOwnerDialog] = useState(false)
  const [openPermissionSettingDialog, setOpenPermissionSettingDialog] = useState(false)
  const [openDefaultWorkspaceModal, setOpenDefaultWorkspaceModal] = useState(false)
  const { data: defaultWorkspaceData } = useGetDefaultWorkspace()
  const isDefault = defaultWorkspaceData?.workspace?.id === data.id

  const showMembers = (workspaceId: string) => {
    router.push(`/dashboard/members/?workspaceId=${workspaceId}`)
  }

  return (
    <>
      <JoinMemberDialog
        open={openAddMemberDialog}
        setOpen={setOpenAddMemberDialog}
      />
      <TransferOwnerDialog
        open={openTransferOwnerDialog}
        setOpen={setOpenTransferOwnerDialog}
      />
      <EditWorkspaceDialog
        open={editWorkspaceStatus}
        setOpen={setEditWorkspaceStatus}
      />
      <DeleteWorkspaceModal
        isOpen={deleteModalStatus}
        onClose={() => setDeleteModalStatus(false)}
      />
      <WorkspacePermissionSettingDialog
        open={openPermissionSettingDialog}
        onOpenChange={setOpenPermissionSettingDialog}
      />
      <DefaultWorkspaceModal
        isOpen={openDefaultWorkspaceModal}
        onClose={() => setOpenDefaultWorkspaceModal(false)}
        isDefault={isDefault}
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
            updateWorkspace(data)
            setOpenDefaultWorkspaceModal(true)
          }}>
            <Star className="mr-2 h-4 w-4" />
            {isDefault
              ? t('defaultWorkspace.unset', { ns: 'workspace' })
              : t('defaultWorkspace.set', { ns: 'workspace' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            showMembers(data.id!)
          }}>
            <User className="mr-2 h-4 w-4" />
            {t('showMember', { ns: 'workspace' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            setOpenAddMemberDialog(true)
          }}>
            <UserPlus className="mr-2 h-4 w-4" />
            {t('joinMember', { ns: 'workspace' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            setOpenTransferOwnerDialog(true)
          }}>
            <Repeat className="mr-2 h-4 w-4" />
            {t('transferOwner.label', { ns: 'workspace' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            setOpenPermissionSettingDialog(true)
          }}>
            <Workflow className="mr-2 h-4 w-4" />
            {t('permissions.button', { ns: 'workspace' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            setEditWorkspaceStatus(true)
          }}>
            <Edit className="mr-2 h-4 w-4" /> {t('edit', { ns: 'common' })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => {
            updateWorkspace(data)
            setDeleteModalStatus(true)
          }}>
            <Trash className="mr-2 h-4 w-4" /> {t('delete', { ns: 'common' })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

export default React.memo(CellAction)
