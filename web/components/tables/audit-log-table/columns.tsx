'use client'
import type { ColumnDef } from '@tanstack/react-table'
import type { AuditEvent } from '@/server/api/audit'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import CopyToClipboard from '@/components/copy-to-clipboard'
import CellAction from './cell/cell-action'
import OperatorTypeCell from './cell/operator-type'
import OperationTypeCell from './cell/operation-type'
import ResourceTypeCell from './cell/resource-type'
import { cn } from '@/lib/utils'

type AuditLogColumnProps = {
  showDetailDialog: () => void
}

export const getColumns = (props: AuditLogColumnProps) => {
  const columns: ColumnDef<AuditEvent>[] = [
    {
      header: 'Time',
      size: 100,
      accessorKey: 'eventTime',
      cell: ({ getValue }) => {
        return <div className='inline-block truncate'>{new Date(getValue() as string).toLocaleString()}</div>
      },
    },
    {
      header: 'Workspace',
      accessorKey: 'workspace',
      cell: ({ getValue }) => {
        const workspace = getValue() as AuditEvent['workspace']
        if (!workspace?.workspaceId)
          return <div className='inline-block truncate text-nowrap'>{workspace?.workspaceName}</div>

        return (
          <Tooltip>
            <TooltipTrigger asChild>
              <div className='inline-block truncate text-nowrap'>{workspace?.workspaceName}</div>
            </TooltipTrigger>
            <TooltipContent aria-label={workspace.workspaceId}>
              <div className='flex flex-row items-center gap-2'>
                <span>{workspace?.workspaceId}</span>
                <CopyToClipboard value={workspace?.workspaceId} />
              </div>
            </TooltipContent>
          </Tooltip>
        )
      },
    },
    {
      header: 'Operator',
      accessorKey: 'operator',
      cell: ({ getValue }) => {
        const operator = getValue() as AuditEvent['operator']
        if (!operator?.operatorId) {
          return <div className='flex flex-nowrap items-center gap-2'>
            <Avatar className='h-6 w-6 rounded-full bg-primary'>
              <AvatarImage src={operator?.operatorAvatarUrl} />
            </Avatar>
            <span className='inline-block truncate'>
              {operator?.operatorName}
            </span>
            <OperatorTypeCell operatorType={operator?.operatorType} />
          </div>
        }
        return (
          <Tooltip>
            <TooltipTrigger asChild>
              <div className='flex flex-nowrap items-center gap-2'>
                <Avatar className='h-6 w-6'>
                  {operator?.operatorAvatarUrl ? <AvatarImage src={operator?.operatorAvatarUrl} /> : <AvatarFallback className='rounded-full bg-primary text-white uppercase'>{operator?.operatorName?.[0]}</AvatarFallback>}
                </Avatar>
                <span className='inline-block truncate'>
                  {operator?.operatorName}
                </span>
                <OperatorTypeCell operatorType={operator?.operatorType} />
              </div>
            </TooltipTrigger>
            <TooltipContent aria-label={operator.operatorId}>
              <div className='flex flex-row items-center gap-2'>
                <span>{operator?.operatorId}</span>
                <CopyToClipboard value={operator?.operatorId} />
              </div>
            </TooltipContent>
          </Tooltip>
        )
      },
    },
    {
      header: 'Action',
      accessorKey: 'operation',
      cell: ({ getValue }) => {
        return (
          <div className='truncate text-nowrap'>
            <OperationTypeCell operationType={getValue() as string} />
          </div>
        )
      },
    },
    {
      header: 'Resource Type',
      accessorKey: 'resourceType',
      size: 100,
      cell: ({ getValue }) => {
        return <div className='truncate text-nowrap'>
          <ResourceTypeCell resourceType={getValue() as string} />
        </div>
      },
    },
    {
      header: 'Resource',
      accessorKey: 'resource',
      size: 100,
      cell: ({ getValue }) => {
        const resource = getValue() as AuditEvent['resource']
        if (!resource?.resourceId) {
          return <div className='flex flex-nowrap items-center gap-1'>
            <span className={cn('inline-block truncate break-all')}>
              {resource?.resourceName as string}
            </span>
            {resource?.parentResource && <span className='text-nowrap text-muted-foreground'>(<span className='inline-block truncate'>{resource.parentResource.resourceName}</span>)</span>}
          </div>
        }
        return (
          <Tooltip>
            <TooltipTrigger asChild>
              <div className='flex flex-nowrap items-center gap-1'>
                <span className={cn('inline-block truncate break-all')}>
                  {resource?.resourceName as string}
                </span>
                {resource?.parentResource && <span className='text-nowrap text-muted-foreground'>(<span className='inline-block truncate'>{resource.parentResource.resourceName}</span>)</span>}
              </div>
            </TooltipTrigger>
            <TooltipContent aria-label={resource.resourceId}>
              <div className='flex flex-row items-center gap-2'>
                <span>{resource?.resourceId}</span>
                <CopyToClipboard value={resource?.resourceId} />
              </div>
            </TooltipContent>
          </Tooltip>
        )
      },
    },
    {
      id: 'actions',
      size: 100,
      cell: ({ row }) => {
        const data = row.original
        return <CellAction data={data} showDetailDialog={props.showDetailDialog} />
      },
    },
  ]

  return columns
}
