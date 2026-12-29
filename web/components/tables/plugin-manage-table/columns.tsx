'use client'
import type { ColumnDef } from '@tanstack/react-table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { PluginInstanceItem, PluginItem } from '@/server/api/plugin_manager'
import { useTranslation } from 'react-i18next'
import { DotsHorizontalIcon, QuestionMarkCircledIcon } from '@radix-ui/react-icons'
import PluginAvatar from '@/components/base/plugin-avatar'
import InstallToWorkspace from './components/install-to-workspace'
import WorkspaceHoverCard from './workspace-hover-card'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import UninstallPlugin from './components/uninstall-plugin'
import type { PropsWithChildren } from 'react'
import { useCallback, useState } from 'react'
import PluginInstance from '@/components/plugin-instance'
import { usePluginManageStore } from './store'
import { PodList } from '@/components/plugin-instance/pod-list'
import { ScrollArea } from '@/components/ui/scroll-area'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'

export const getColumns = () => {
  const columns: ColumnDef<PluginItem>[] = [
    {
      header: 'name',
      accessorKey: 'pluginName',
      cell: ({ row, getValue }) => {
        const pluginName = getValue() as string
        return <div className='flex items-center gap-x-2 pl-2'>
          <PluginAvatar plugin={{
            name: pluginName,
            icon: row.original.pluginIcon,
          }} />
          <span>{pluginName}</span>
        </div>
      },
    },
    {
      header: 'version',
      accessorKey: 'version',
      size: 200,
      cell: ({ getValue, row }) => {
        const value = getValue() as string
        const checksum = row.original.checksum
        return (
          <Tooltip>
            <TooltipTrigger>
              <span>{value}</span>
            </TooltipTrigger>
            <TooltipContent>SHA-256: {checksum?.slice(0, 8)}</TooltipContent>
          </Tooltip>
        )
      },
    },
    {
      header: 'installedWorkspaces',
      accessorKey: 'installations',
      cell: ({ getValue, row }) => {
        const workspaces = getValue() as PluginItem['installations']
        if (!workspaces?.length)
          return <span className='text-muted-foreground'>0</span>
        return <WorkspaceHoverCard pluginUniqueIdentifier={row.original.pluginUniqueIdentifier}>
          <span className='cursor-pointer text-muted-foreground hover:text-primary'>{workspaces?.length ?? 0}</span>
        </WorkspaceHoverCard>
      },
    },
    {
      id: 'pod',
      header: () => {
        return <PodHeader />
      },
      size: 200,
      accessorKey: 'activeInstance.replicas',
      cell: ({ getValue, row }) => {
        const value = getValue() as number ?? 0
        const pluginInstanceId = row.original.activeInstance?.id
        const pluginName = row.original.pluginName

        if (!pluginInstanceId) {
          return (
            <div className='text-nowrap'>
              {value}
            </div>
          )
        }
        return <PodContent pluginInstanceId={pluginInstanceId} pluginName={pluginName ?? ''}>{value}</PodContent>
      },
    },
    {
      header: 'actions',
      id: 'actions',
      size: 200,
      cell: ({ row }) => {
        const parent = row.getParentRow()?.original as unknown as {
          pluginId: string
          allWorkspacePolicyEnabled?: boolean
        }
        return <div className='flex items-center justify-start gap-x-2'>
          <InstallToWorkspace
            pluginId={parent?.pluginId}
            plugin={row.original}
            allWorkspacePolicyEnabled={!!parent?.allWorkspacePolicyEnabled}
          />
          <UninstallPluginForDocker plugin={row.original} />
        </div>
      },
    },
  ]

  return columns
}

function PodHeader() {
  const { t } = useTranslation()
  return <div className='flex items-center gap-1'>
    <span>{t('table.pod', { ns: 'pluginManage' })}</span>
    <Tooltip>
      <TooltipTrigger>
        <QuestionMarkCircledIcon className='h-4 w-4 cursor-pointer text-muted-foreground hover:text-zinc-400' />
      </TooltipTrigger>
      <TooltipContent>{t('table.podTooltip', { ns: 'pluginManage' })}</TooltipContent>
    </Tooltip>
  </div>
}

function PodContent({ children, pluginInstanceId, pluginName }: PropsWithChildren<{
  pluginInstanceId: NonNullable<PluginInstanceItem['id']>,
  pluginName: NonNullable<PluginItem['pluginName']>
}>) {
  const [open, setOpen] = useState(false)
  return <HoverCard open={open} onOpenChange={setOpen}>
    <HoverCardTrigger asChild>
      <div className='inline-block min-w-4 cursor-pointer text-foreground hover:text-primary'>
        {children}
      </div>
    </HoverCardTrigger>
    <HoverCardContent alignOffset={4} align='start' className='w-96 border border-border bg-popover p-5 text-muted-foreground'
    >
      <ScrollArea className='flex max-h-96 flex-col p-0'>
        <PodList pluginInstanceId={pluginInstanceId} pluginName={pluginName} />
      </ScrollArea>
    </HoverCardContent>
  </HoverCard>
}

function UninstallPluginForDocker(props: React.ComponentProps<typeof UninstallPlugin>) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [openInstance, setOpenInstance] = useState(false)
  const features = usePluginManageStore(s => s.features)
  const updatePlugin = usePluginManageStore(s => s.updatePlugin)

  const handleOpenInstance = useCallback(() => {
    setOpenInstance(true)
    updatePlugin(props.plugin)
  }, [props.plugin, updatePlugin])

  const handleOpenUninstall = useCallback((open: boolean) => {
    setOpen(open)
    if (open)
      updatePlugin(props.plugin)
  }, [props.plugin, updatePlugin])

  if (!features.serverless?.enabled)
    return <UninstallPlugin {...props} open={open} setOpen={handleOpenUninstall} />
  return <>
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger>
        <DotsHorizontalIcon className='h-4 w-4' />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem onClick={handleOpenInstance}>
          <span className='cursor-pointer text-primary'>{t('pluginInstance.button', { ns: 'pluginManage' })}</span>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => handleOpenUninstall(true)}>
          <span className='cursor-pointer text-destructive'>{t('uninstall.button', { ns: 'pluginManage' })}</span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
    <UninstallPlugin {...props} trigger={<span />} open={open} setOpen={setOpen} />
    <PluginInstance plugin={props.plugin} open={openInstance} onOpenChange={setOpenInstance} />
  </>
}
