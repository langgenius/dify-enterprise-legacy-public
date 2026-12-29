import { Label } from '@/components/ui/label'
import type { ListInstalledWorkspaceItem, PluginItem, PluginTypeSimpleRequest, Workspace } from '@/server/api/plugin_manager'
import { useTranslation } from 'react-i18next'
import WorkspaceSelector from './workspace-selector'
import type { FC, PropsWithChildren } from 'react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Trash2Icon, XIcon } from 'lucide-react'
import { PluginCategoryEnum, useApplyPluginToWorkspaces, useGetPluginInstalledWorkspaces, useGetWorkspaceUsedPluginVersions, useSetPluginAllWorkspacePolicy } from '@/services/plugin-manage'
import Loading from '@/components/loading'
import { ScrollArea } from '@/components/ui/scroll-area'
import { DialogClose, DialogFooter } from '@/components/ui/dialog'
import DeleteFromWorkspaceConfirm from './delete-from-workspace-confirm'
import DeleteFromWorkspaceAndAppsConfirm from './delete-from-workspace-and-apps-confirm'
import { toast } from 'sonner'

type InstalledWorkspaceListProps = {
  pluginId: PluginTypeSimpleRequest['pluginId']
  plugin: PluginItem
  allWorkspacePolicyEnabled: boolean
  onSuccess?: () => void
}
type WorkspaceWithVersion = Workspace & {
  installedVersion: string | undefined;
  targetVersion: string;
  originalPluginUniqueIdentifier: string | undefined;
  targetPluginUniqueIdentifier: string | undefined;
}

const InstalledWorkspaceList: FC<PropsWithChildren<InstalledWorkspaceListProps>> = ({ plugin, pluginId, allWorkspacePolicyEnabled, onSuccess }) => {
  const { t } = useTranslation()
  const [selectedWorkspaces, setSelectedWorkspaces] = useState<WorkspaceWithVersion[]>([])
  const { data: installedWorkspaces, isLoading } = useGetPluginInstalledWorkspaces(plugin.pluginUniqueIdentifier!)
  const { data: workspaceInstalledPluginVersions, isLoading: isWorkspaceInstalledPluginVersionsLoading } = useGetWorkspaceUsedPluginVersions(pluginId)
  const { isPending: isApplyPlugin, mutateAsync: applyPlugin } = useApplyPluginToWorkspaces()
  const { isPending: isSavingPolicy, mutateAsync: setAllWorkspacePolicy } = useSetPluginAllWorkspacePolicy()
  const [openDeleteDialog, setOpenDeleteDialog] = useState(false)
  const [installEverywhere, setInstallEverywhere] = useState(allWorkspacePolicyEnabled)
  const isPolicyChanged = installEverywhere !== allWorkspacePolicyEnabled
  const isSaving = isApplyPlugin || isSavingPolicy
  const isShowWorkspaceOnly = [
    PluginCategoryEnum.MODEL.toLocaleUpperCase(),
    PluginCategoryEnum.EXTENSION.toLocaleUpperCase(),
  ].includes(plugin.category?.toLocaleUpperCase() ?? '')

  useEffect(() => {
    setSelectedWorkspaces(installedWorkspaces?.data?.map(ws => ({
      id: ws.id,
      name: ws.name,
      owner: ws.owner,
      installedVersion: ws.installedVersion,
      targetVersion: ws.installedVersion!,
      originalPluginUniqueIdentifier: ws.installedPluginUniqueIdentifier,
      targetPluginUniqueIdentifier: ws.installedPluginUniqueIdentifier,
      status: undefined,
      createdAt: undefined,
    })) ?? [])
  }, [installedWorkspaces])

  const updateSelectedWorkspaces = useCallback((workspaces: Workspace[]) => {
    const workspacesWithVersion = workspaces.map((ws) => {
      const installedPlugin = workspaceInstalledPluginVersions?.data?.find(installedWs => installedWs.id === ws.id)
      return {
        ...ws,
        installedVersion: installedPlugin?.installedVersion,
        originalPluginUniqueIdentifier: installedPlugin?.installedPluginUniqueIdentifier,
        targetVersion: plugin.version!,
        targetPluginUniqueIdentifier: plugin.pluginUniqueIdentifier,
      }
    })
    setSelectedWorkspaces(workspacesWithVersion)
  }, [workspaceInstalledPluginVersions?.data, plugin.version, plugin.pluginUniqueIdentifier])

  const deletedWorkspaces = useMemo(() => {
    const deleteItems = installedWorkspaces?.data?.filter(ws => !selectedWorkspaces.some(selectedWs => selectedWs.id === ws.id)) ?? []
    return deleteItems
  }, [installedWorkspaces?.data, selectedWorkspaces])

  const counts = useMemo(() => {
    let upgrade = 0
    let downgrade = 0
    let newCount = 0
    let overrideCount = 0
    selectedWorkspaces.forEach((ws) => {
      if (!ws.installedVersion)
        newCount++
      else if (normalizeVersion(ws.targetVersion) > normalizeVersion(ws.installedVersion))
        upgrade++
      else if (normalizeVersion(ws.targetVersion) < normalizeVersion(ws.installedVersion))
        downgrade++
      else if (normalizeVersion(ws.targetVersion) === normalizeVersion(ws.installedVersion) && ws.originalPluginUniqueIdentifier !== ws.targetPluginUniqueIdentifier)
        overrideCount++
    })
    return {
      upgrade,
      downgrade,
      newCount,
      overrideCount,
    }
  }, [selectedWorkspaces])

  const hasWorkspaceChanges = useMemo(() => {
    return counts.newCount > 0 || counts.upgrade > 0 || counts.downgrade > 0 || counts.overrideCount > 0 || deletedWorkspaces.length > 0
  }, [counts, deletedWorkspaces])

  const hasAnyUpdate = hasWorkspaceChanges || isPolicyChanged

  const confirmApplyPlugin = useCallback(async () => {
    setOpenDeleteDialog(false)
    try {
      if (hasWorkspaceChanges) {
        await applyPlugin({
          pluginUniqueIdentifier: plugin.pluginUniqueIdentifier!,
          tenantIds: selectedWorkspaces.filter(ws => ws.targetVersion).map(ws => ws.id!),
          source: undefined,
        })
      }
      if (isPolicyChanged) {
        await setAllWorkspacePolicy({
          pluginUniqueIdentifier: plugin.pluginUniqueIdentifier!,
          enabled: installEverywhere,
        })
        if (installEverywhere)
          toast.success(t('installManage.applyToAllSuccess', { ns: 'pluginManage' }))
      }
    }
    catch {
      toast.error(t('installManage.saveError', { ns: 'pluginManage' }))
      return
    }
    onSuccess?.()
  }, [applyPlugin, hasWorkspaceChanges, installEverywhere, isPolicyChanged, onSuccess, plugin.pluginUniqueIdentifier, selectedWorkspaces, setAllWorkspacePolicy, t])

  const handleCheckDeletedWorkspaces = useCallback(() => {
    if (deletedWorkspaces.length > 0)
      setOpenDeleteDialog(true)
    else
      confirmApplyPlugin()
  }, [confirmApplyPlugin, deletedWorkspaces])

  const handleDeleteWorkspace = useCallback((workspaceId: string) => {
    setSelectedWorkspaces(prev => prev.filter(ws => ws.id !== workspaceId))
  }, [setSelectedWorkspaces])

  const handleUndoDeleteWorkspace = useCallback((workspace: ListInstalledWorkspaceItem) => {
    setSelectedWorkspaces(prev => prev.concat({
      ...workspace,
      originalPluginUniqueIdentifier: workspace.installedPluginUniqueIdentifier,
      targetVersion: workspace.installedVersion!,
      targetPluginUniqueIdentifier: workspace.installedPluginUniqueIdentifier,
      status: undefined,
      createdAt: undefined,
    }))
  }, [setSelectedWorkspaces])

  const normalizedPluginVersion = useMemo(() => {
    return normalizeVersion(plugin.version!)
  }, [plugin.version])

  return <>
    <div className='flex items-center justify-between gap-x-2'>
      <Label>{t('installManage.targetWorkspaces', { ns: 'pluginManage' })}</Label>
      <WorkspaceSelector
        value={selectedWorkspaces}
        onChange={updateSelectedWorkspaces}
        disabled={installEverywhere}
        disabledReason={t('installManage.workspaceChangeBlockedByPolicy', { ns: 'pluginManage' })}
        renderInstalledVersion={(workspace) => {
          const installedVersion = workspaceInstalledPluginVersions?.data?.find(ws => ws.id === workspace.id)?.installedVersion
          if (!installedVersion) return null
          const normalizedInstalledVersion = normalizeVersion(installedVersion)
          if (normalizedInstalledVersion < normalizedPluginVersion)
            return <Badge variant='outline' className='border-primary text-primary'>{installedVersion}</Badge>
          else if (normalizedInstalledVersion > normalizedPluginVersion)
            return <Badge variant='outline' className='border-orange-400 text-orange-400'>{installedVersion}</Badge>
          else
            return <Badge variant='outline' className='text-muted-foreground'>{installedVersion}</Badge>
        }}
      />
    </div>
    <ScrollArea className='h-96 rounded-md border border-dashed border-gray-200 p-2'>
      {(isLoading || isWorkspaceInstalledPluginVersionsLoading) && <Loading />}
      {!isLoading && selectedWorkspaces.length === 0 && <div className='mt-8 text-center text-sm text-muted-foreground'>{t('installManage.noWorkspaces', { ns: 'pluginManage' })}</div>}
      {!isLoading && selectedWorkspaces.length > 0
        && selectedWorkspaces.map(ws => (
          <div key={ws.id} className='flex items-center gap-x-2 rounded-md p-2 hover:bg-gray-50'>
            <div className='flex flex-1 items-center gap-x-2'>
              <Avatar className="h-6 w-6 shrink-0 bg-primary">
                <AvatarFallback className="bg-primary text-xs text-primary-foreground uppercase">{ws.name?.[0]}</AvatarFallback>
              </Avatar>
              <span>{ws.name}</span>
            </div>
            <div className='w-80 shrink-0'>
              {renderWorkspaceVersionChangeBadge(ws, t)}
            </div>
            <Button
              className='w-9 shrink-0 text-muted-foreground hover:text-red-400'
              variant='ghost'
              disabled={installEverywhere}
              title={installEverywhere ? t('installManage.workspaceChangeBlockedByPolicy', { ns: 'pluginManage' }) : undefined}
              onClick={() => handleDeleteWorkspace(ws.id!)}
            >
              <Trash2Icon className='h-4 w-4' />
            </Button>
          </div>
        ))
      }
      {deletedWorkspaces.length > 0 && (
        deletedWorkspaces.map(ws => (
          <div key={ws.id} className='relative flex cursor-not-allowed items-center gap-x-2 rounded-md p-2'>
            <div className='flex flex-1 items-center gap-x-2'>
              <Avatar className="h-6 w-6 shrink-0 bg-primary/25">
                <AvatarFallback className="bg-primary/25 text-xs text-primary-foreground/25 uppercase">{ws.name?.[0]}</AvatarFallback>
              </Avatar>
              <span className='text-muted-foreground/25 line-through'>{ws.name}</span>
            </div>
            <div className='w-48 shrink-0'>
              <Badge variant='outline' className='gap-1 text-muted-foreground/25'>
                <span>{t('installManage.uninstall', { ns: 'pluginManage' })}</span>
                {ws.installedVersion}
              </Badge>
            </div>
            <Button className='w-9 shrink-0 text-muted-foreground hover:text-red-400' variant='ghost'
              onClick={() => handleUndoDeleteWorkspace(ws)}>
              <XIcon className='h-4 w-4' />
            </Button>
          </div>
        ))
      )}
    </ScrollArea>
    <div className='flex items-center gap-x-3 rounded-md border border-gray-200 p-3'>
      <Checkbox
        id='all-workspace-policy'
        checked={installEverywhere}
        disabled={isSaving}
        onCheckedChange={checked => setInstallEverywhere(checked === true)}
      />
      <Label htmlFor='all-workspace-policy' className='flex flex-1 flex-col items-start gap-y-1 text-left leading-normal'>
        <span>{t('installManage.autoInstallLabel', { ns: 'pluginManage' })}</span>
        <span className='text-xs font-normal text-muted-foreground'>
          {t('installManage.autoInstallDescription', { ns: 'pluginManage' })}
        </span>
        {allWorkspacePolicyEnabled && !installEverywhere && (
          <span className='text-xs font-normal text-muted-foreground'>
            {t('installManage.autoInstallDisableNote', { ns: 'pluginManage' })}
          </span>
        )}
      </Label>
    </div>
    <DialogFooter className='justify-between gap-x-4 sm:justify-between'>
      <div className='flex items-center gap-x-2 text-sm'>
        <span className='text-muted-foreground'>{t('installManage.countsLabel', { ns: 'pluginManage' })}</span>
        <span className='font-medium'>
          {t('installManage.counts', {
            ns: 'pluginManage',
            upgrade: counts.upgrade,
            downgrade: counts.downgrade,
            new: counts.newCount,
            override: counts.overrideCount,
            uninstall: deletedWorkspaces.length,
          })}
        </span>
        {isPolicyChanged && (
          <Badge variant='outline' className='border-primary text-primary'>
            {installEverywhere
              ? t('installManage.autoInstallPendingOn', { ns: 'pluginManage' })
              : t('installManage.autoInstallPendingOff', { ns: 'pluginManage' })}
          </Badge>
        )}
      </div>
      <div className='flex items-center gap-x-2'>
        <DialogClose asChild>
          <Button variant='outline' disabled={isSaving}>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button variant='default' disabled={isSaving || !hasAnyUpdate} loading={isSaving} onClick={handleCheckDeletedWorkspaces}>{t('confirm', { ns: 'common' })}</Button>
      </div>
    </DialogFooter>
    {isShowWorkspaceOnly && <DeleteFromWorkspaceConfirm deletedWorkspaces={deletedWorkspaces} plugin={plugin} open={openDeleteDialog} setOpen={setOpenDeleteDialog} onConfirm={confirmApplyPlugin} />}
    {!isShowWorkspaceOnly && <DeleteFromWorkspaceAndAppsConfirm deletedWorkspaces={deletedWorkspaces} plugin={plugin} open={openDeleteDialog} setOpen={setOpenDeleteDialog} onConfirm={confirmApplyPlugin} />}
  </>
}

export default InstalledWorkspaceList

function renderWorkspaceVersionChangeBadge(workspace: WorkspaceWithVersion, t: ReturnType<typeof useTranslation>['t']) {
  if (!workspace.installedVersion) {
    return <Badge variant='outline' className='gap-1 border-green-400 text-green-400'>
      <span>{t('installManage.new', { ns: 'pluginManage' })}</span>
      {workspace.targetVersion}
    </Badge>
  }

  const normalizedTarget = normalizeVersion(workspace.targetVersion)
  const normalizedInstalled = normalizeVersion(workspace.installedVersion)
  if (normalizedTarget > normalizedInstalled) {
    return <Badge variant='outline' className='gap-1 border-primary text-primary'>
      <span>{t('installManage.upgrade', { ns: 'pluginManage' })}</span>
      {workspace.installedVersion}
      <span> → </span>
      {workspace.targetVersion}
    </Badge>
  }
  if (normalizedTarget < normalizedInstalled) {
    return <Badge variant='outline' className='gap-1 border-orange-400 text-orange-400'>
      <span>{t('installManage.downgrade', { ns: 'pluginManage' })}</span>
      {workspace.installedVersion}
      <span> → </span>
      {workspace.targetVersion}
    </Badge>
  }
  if (normalizedTarget === normalizedInstalled) {
    if (workspace.originalPluginUniqueIdentifier !== workspace.targetPluginUniqueIdentifier) {
      return <Badge variant='outline' className='gap-1 border-sky-300 text-sky-300'>
        <span>{t('installManage.override', { ns: 'pluginManage' })}</span>
        {workspace.targetVersion}
        <span>SHA-256: {workspace.targetPluginUniqueIdentifier?.slice(workspace.targetPluginUniqueIdentifier!.length - 8)}</span>
      </Badge>
    }
    return <Badge variant='outline' className='gap-1 text-muted-foreground'>
      <span>{t('installManage.installed', { ns: 'pluginManage' })}</span>
      {workspace.installedVersion}
    </Badge>
  }
}
function normalizeVersion(version: string) {
  return Number.parseInt(version.replaceAll(/[^0-9]/g, ''))
}
