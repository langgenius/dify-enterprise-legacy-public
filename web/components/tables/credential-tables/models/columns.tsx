'use client'
import type { ColumnDef } from '@tanstack/react-table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import ToolsCellAction from './components/cell-action'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import dayjs from '@/hooks/use-dayjs'
import ModelNameCell from './components/model-name-cell'
import AllWorkspacesSpan from './components/all-workspaces-span'
import { type CredentialTableRow, isCredentialItem } from '../credential-types'

export const getColumns = () => {
  const columns: ColumnDef<CredentialTableRow>[] = [
    {
      header: 'version',
      accessorFn: row => isCredentialItem(row) ? row.pluginVersion : undefined,
    },
    {
      header: 'displayName',
      accessorFn: row => isCredentialItem(row) ? row.displayName : undefined,
    },
    {
      header: 'model',
      accessorFn: row => isCredentialItem(row) ? row.customerModelName : undefined,
      maxSize: 200,
      cell({ row }) {
        if (!isCredentialItem(row.original))
          return null
        return <ModelNameCell model={row.original.customerModelName} type={row.original.customerModelType} />
      },
    },
    {
      header: 'distributedWorkspace',
      accessorFn: row => isCredentialItem(row) ? row.allocateWorkspaces : undefined,
      size: 256,
      cell: ({ row }) => {
        if (!isCredentialItem(row.original))
          return null
        if (row.original.isAllTenant)
          return <AllWorkspacesSpan />
        const workspaces = row.original.allocateWorkspaces
        if (!workspaces?.length)
          return <span>0</span>
        return (
          <Tooltip>
            <TooltipTrigger className='min-w-9 text-left'>
              {workspaces?.length ?? 0}
            </TooltipTrigger>
            <TooltipContent className='max-h-64 w-64 overflow-y-auto'>
              <div className='flex flex-col gap-2'>
                {workspaces?.map(workspace => (
                  <div key={workspace.id} className='flex items-center gap-x-2'>
                    <Avatar className="h-6 w-6 shrink-0">
                      <AvatarImage />
                      <AvatarFallback className="bg-primary text-xs text-primary-foreground uppercase">{workspace.name?.[0]}</AvatarFallback>
                    </Avatar>
                    <span className='truncate text-muted-foreground'>{workspace.name}</span>
                  </div>
                ))}
              </div>
            </TooltipContent>
          </Tooltip>
        )
      },
    },
    {
      header: 'createdAt',
      accessorFn: row => isCredentialItem(row) ? row.createdAt : undefined,
      minSize: 200,
      cell: ({ getValue }) => {
        return (
          <div className='text-nowrap'>
            {dayjs(getValue() as string).format('YYYY-MM-DD HH:mm').toLocaleString()}
          </div>
        )
      },
    },
    {
      header: 'updatedAt',
      accessorFn: row => isCredentialItem(row) ? row.updatedAt : undefined,
      minSize: 200,
      cell: ({ getValue }) => {
        return <div className='text-nowrap'>
          {dayjs(getValue() as string).format('YYYY-MM-DD HH:mm').toLocaleString()}
        </div>
      },
    },
    {
      id: 'actions',
      cell: ({ row }) => {
        if (!isCredentialItem(row.original))
          return null
        const data = row.original
        return <ToolsCellAction data={data} />
      },
    },
  ]

  return columns
}
