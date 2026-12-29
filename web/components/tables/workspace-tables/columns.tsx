'use client'
import type { CellContext, ColumnDef } from '@tanstack/react-table'
import { Dot } from 'lucide-react'
import CellAction from './cell/cell-action'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import dayjs from '@/hooks/use-dayjs'
import type { Account, Workspace } from '@/server/api/enterprise'
import { useGetDefaultWorkspace } from '@/services/workspaces'
import { useTranslation } from 'react-i18next'

const StatusCell = ({ row }: CellContext<Workspace, unknown>) => {
  const { t } = useTranslation()
  const { data: defaultWorkspaceData } = useGetDefaultWorkspace()
  const status = row.getValue('status') as Workspace['status']
  const workspaceId = row.original?.id
  const isDefault = defaultWorkspaceData?.workspace?.id === workspaceId

  return (
    <div className="flex items-center gap-1">
      <span className="text-slate-800">{status}</span>
      <Dot color={status === 'normal' ? 'green' : 'red'} />
      {isDefault && (
        <span className="-ml-2 inline-block rounded-md border border-gray-300 px-1 text-[0.65rem] text-gray-700">
          {t('defaultWorkspace.badge', { ns: 'workspace' })}
        </span>
      )}
    </div>
  )
}

export const getColumns = () => {
  const columns: ColumnDef<Workspace>[] = [
    {
      accessorKey: 'name',
      id: 'name',
      header: 'Name',
      cell: ({ row }) => {
        const name = row.getValue('name') as string
        const id = row.original?.id
        return (
          <div className="flex flex-col text-base text-slate-800">
            <span>{name}</span>
            <span className="system-sm text-gray-500">{id}</span>
          </div>
        )
      },
    },
    {
      accessorKey: 'owner',
      header: 'Owner',
      cell: ({ row }) => {
        const owner = row.getValue('owner') as Account
        if (owner) {
          return (
            <div className="flex items-center space-x-2">
              <Avatar className="h-8 w-8">
                <AvatarFallback className='bg-primary text-white'>{owner?.name![0].toUpperCase()}</AvatarFallback>
              </Avatar>
              <div className="flex flex-col text-slate-700">
                <span>{owner.name}</span>
                <span className="system-sm text-gray-500">{owner.email}</span>
              </div>
            </div>
          )
        }
        else {
          return '-'
        }
      },
    },
    {
      accessorKey: 'status',
      header: 'Status',
      cell: StatusCell,
    },
    {
      accessorKey: 'createdAt',
      header: 'Created At',
      cell: ({ row }) => {
        return dayjs(row.getValue('createdAt')).format('YYYY-MM-DD HH:mm:ss')
      },
    },
    {
      id: 'actions',
      cell: ({ row }) => (
        <CellAction data={row.original} />
      ),
    },
  ]

  return columns
}
