'use client'
import type { ColumnDef } from '@tanstack/react-table'
import CellAction from './cell/cell-action'
import type { SecretKey } from '@/server/api/enterprise'
import dayjs from '@/hooks/use-dayjs'

export const getColumns = () => {
  const columns: ColumnDef<SecretKey>[] = [
    {
      accessorKey: 'name',
      header: 'Name',
    },
    {
      accessorKey: 'secretKeyMasked',
      header: 'Secret Key',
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
        return dayjs(row.getValue('lastActiveAt')).format('YYYY-MM-DD HH:mm:ss')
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
