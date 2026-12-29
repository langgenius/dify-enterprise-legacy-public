import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import type { useDayjs } from '@/hooks/use-dayjs'
import { Badge } from '@/components/ui/badge'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { PodList } from './pod-list'
import CellActions from './components/cell-actions'
import type { PluginInstanceItem, PluginItem } from '@/server/api/plugin_manager'
import { ScrollArea } from '../ui/scroll-area'
import type { PropsWithChildren } from 'react'
import { useState } from 'react'

type UseDayjsReturn = ReturnType<typeof useDayjs>

type GetInstanceColumnsParams = {
  t: TFunction
  dayjs: UseDayjsReturn
}

export const getInstanceColumns = ({ t, dayjs }: GetInstanceColumnsParams) => {
  const columns: ColumnDef<PluginInstanceItem>[] = [
    {
      accessorKey: 'id',
      header: t('pluginInstance.id', { ns: 'pluginManage' }) as string,
      cell: ({ row }) => (
        <div className="max-w-[300px] truncate" title={row.original.id}>
          {row.original.id}
        </div>
      ),
    },
    {
      accessorKey: 'status',
      header: t('pluginInstance.status', { ns: 'pluginManage' }) as string,
      cell: ({ row }) => {
        const status = row.original.status
        let variant: 'default' | 'secondary' | 'destructive' | 'outline-solid' = 'default'
        if (status?.includes('FAILED') || status?.includes('UNHEALTHY'))
          variant = 'destructive'
        else if (status?.includes('RUNNING'))
          variant = 'default'
        else
          variant = 'secondary'

        return <Badge variant={variant}>{status?.replace('PLUGIN_INSTANCE_STATUS_', '')}</Badge>
      },
    },
    {
      accessorKey: 'replicas',
      header: t('pluginInstance.podCount', { ns: 'pluginManage' }) as string,
      cell: ({ row }) => {
        const count = row.original.replicas ?? 0
        if (count === 0)
          return <span>{count}</span>
        return <PodContent pluginInstanceId={row.original.id!} pluginName={''}>{count}</PodContent>
      },
    },
    {
      accessorKey: 'createdAt',
      header: t('pluginInstance.createdAt', { ns: 'pluginManage' }) as string,
      cell: ({ row }) => dayjs(row.original.createdAt).toLocaleString(),
    },
    {
      id: 'actions',
      header: t('pluginInstance.actions', { ns: 'pluginManage' }) as string,
      cell: ({ row }) => <CellActions status={row.original.status} instanceId={row.original.id} />,
    },
  ]

  return columns
}

function PodContent({ children, pluginInstanceId, pluginName }: PropsWithChildren<{
  pluginInstanceId: NonNullable<PluginInstanceItem['id']>,
  pluginName: NonNullable<PluginItem['pluginName']>
}>) {
  const [open, setOpen] = useState(false)
  return <Popover modal={true} open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      <div className='inline-block cursor-pointer text-primary' onMouseEnter={() => {
        setOpen(true)
      }}>
        {children}
      </div>
    </PopoverTrigger>
    <PopoverContent className='min-w-96'>
      <ScrollArea className='flex max-h-96 flex-col'>
        <PodList pluginInstanceId={pluginInstanceId} pluginName={pluginName} />
      </ScrollArea>
    </PopoverContent>
  </Popover>
}
