'use client'
import type { ColumnDef } from '@tanstack/react-table'
import { Dot } from 'lucide-react'
import CellAction from './cell/cell-action'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import type { AccountDetail } from '@/server/api/enterprise'
import dayjs from '@/hooks/use-dayjs'

export const getColumns = () => {
  const columns: ColumnDef<AccountDetail>[] = [
    {
      id: 'email',
      accessorKey: 'account.email',
      header: 'Name',
      cell: ({ row }) => {
        const { name, email } = row.original.account || {}

        return (
          <div className="flex items-center space-x-2">
            <Avatar className="h-8 w-8">
              <AvatarFallback className='bg-primary text-white'>{name?.[0]?.toUpperCase()}</AvatarFallback>
            </Avatar>
            <div className="flex flex-col">
              <span>{name}</span>
              <span className="system-sm text-gray-500">{email}</span>
            </div>
          </div>
        )
      },
    },
    {
      accessorKey: 'status',
      header: 'Status',
      cell: ({ row }) => {
        const status = row.getValue('status') as string
        return (
          <div className="flex items-center">
            <span>{status}</span>
            <Dot color={status === 'active' ? 'green' : 'red'} />
          </div>
        )
      },
    },
    {
      accessorKey: 'createdAt',
      header: 'Created At',
      cell: ({ row }) => {
        return dayjs(row.getValue('createdAt')).format('YYYY-MM-DD HH:mm:ss')
      },
    },
    {
      accessorKey: 'lastActiveAt',
      header: 'Last Active',
      cell: ({ row }) => {
        const timestamp = row.getValue('lastActiveAt') as Date
        if (timestamp)
          return dayjs(timestamp).format('YYYY-MM-DD HH:mm:ss')

        else
          return '-'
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
