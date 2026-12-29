'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import type { PluginItem } from '@/server/api/plugin_manager'
import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import UninstallWorkspaceList from './uninstall-workspace-list'
import UninstallWorkspaceAppsList from './uninstall-workspace-apps-list'
import { PluginCategoryEnum, useDownloadPluginUninstallAffectScope, useUninstallPlugin } from '@/services/plugin-manage'
import { toast } from 'sonner'

type UninstallPluginProps = {
  plugin: PluginItem
  onConfirm?: () => void
  trigger?: React.ReactNode
  open?: boolean
  setOpen?: (open: boolean) => void
}

const UninstallPlugin = ({ plugin, onConfirm, trigger, open, setOpen }: UninstallPluginProps) => {
  const { t } = useTranslation()
  const [internalOpen, setInternalOpen] = useState(false)
  const openDialog = open ?? internalOpen
  const { isPending, mutateAsync: uninstallPlugin } = useUninstallPlugin()
  const { isPending: isDownloading, mutateAsync: downloadPluginUninstallAffectScope } = useDownloadPluginUninstallAffectScope()
  const isShowWorkspaceOnly = [
    PluginCategoryEnum.MODEL.toLocaleUpperCase(),
    PluginCategoryEnum.EXTENSION.toLocaleUpperCase(),
  ].includes(plugin.category?.toLocaleUpperCase() ?? '')
  const isTrigger = PluginCategoryEnum.TRIGGER.toLocaleUpperCase() === plugin.category?.toLocaleUpperCase()

  const handleOpenChange = (value: boolean) => {
    if (open === undefined)
      setInternalOpen(value)
    setOpen?.(value)
  }

  const handleUninstall = async () => {
    if (!plugin.pluginUniqueIdentifier) {
      toast.error(t('uninstall.error.missingIdentifier', { ns: 'pluginManage' }))
      return
    }

    try {
      await uninstallPlugin({
        pluginUniqueIdentifier: plugin.pluginUniqueIdentifier,
      })
      toast.success(t('uninstall.success', { ns: 'pluginManage' }))
      onConfirm?.()
      handleOpenChange(false)
    }
    catch {
      toast.error(t('uninstall.error.failed', { ns: 'pluginManage' }))
    }
  }

  const handleDownload = async () => {
    await downloadPluginUninstallAffectScope({
      pluginUniqueIdentifier: plugin.pluginUniqueIdentifier,
    })
    toast.success(t('uninstall.exportSuccess', { ns: 'pluginManage' }))
  }

  return (
    <Dialog modal open={openDialog} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        {trigger || (
          <Button variant='ghost' className='py-1 font-normal text-destructive'>
            {t('uninstall.button', { ns: 'pluginManage' })}
          </Button>
        )}
      </DialogTrigger>
      <DialogContent className='w-[640px] max-w-none'>
        <DialogHeader>
          <DialogTitle>
            {t('uninstall.title', {
              ns: 'pluginManage',
              pluginCategory: t(`category.${plugin.category?.toLocaleLowerCase()}`, { ns: 'pluginManage' }),
            })}
          </DialogTitle>
          <DialogDescription>
            {isShowWorkspaceOnly
              ? t('uninstall.affectedWorkspaces', {
                ns: 'pluginManage',
                pluginName: plugin.pluginName,
              })
              : isTrigger
                ? t('uninstall.affectedApps', {
                  ns: 'pluginManage',
                  pluginName: plugin.pluginName,
                })
                : t('uninstall.affectedAppsAndRagPipelines', {
                  ns: 'pluginManage',
                  pluginName: plugin.pluginName,
                })}
          </DialogDescription>
        </DialogHeader>
        {openDialog && (
          <>
            {isShowWorkspaceOnly && (
              <UninstallWorkspaceList plugin={plugin} />
            )}
            {!isShowWorkspaceOnly && (
              <UninstallWorkspaceAppsList plugin={plugin} />
            )}
          </>
        )}
        <DialogFooter className='gap-x-4'>
          <DialogClose asChild>
            <Button variant='secondary' disabled={isPending}>
              {t('cancel', { ns: 'common' })}
            </Button>
          </DialogClose>
          <Button disabled={isPending} loading={isDownloading} onClick={handleDownload}>{t('uninstall.export', { ns: 'pluginManage' })}</Button>
          <Button
            variant='destructive'
            onClick={handleUninstall}
            disabled={isPending}
            loading={isPending}
          >
            {t('uninstall.confirm', { ns: 'pluginManage' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default UninstallPlugin
