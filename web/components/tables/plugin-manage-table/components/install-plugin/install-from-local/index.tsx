import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { FC } from 'react'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useInstallPlugin, useParseLocalPackageFile } from '@/services/plugin-manage'
import { toast } from 'sonner'
import LocalPackage from './local-package'
import Uploader from './uploader'
import PluginStrategyCheck from './plugin-strategy-check'
import type { PluginFromLocal } from '@/types/common'
import Loading from '@/components/loading'

type InstallFromLocalProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

const InstallFromLocal: FC<InstallFromLocalProps> = ({ open, onOpenChange }) => {
  const { t } = useTranslation()
  const [selectedFile, setSelectedFile] = useState<File | null>(null)
  const [packageInfo, setPackageInfo] = useState<PluginFromLocal | null>(null)
  const { mutateAsync: parseLocalPackageFile, isPending: isParsing } = useParseLocalPackageFile()
  const { mutateAsync: installPlugin, isPending: isInstalling } = useInstallPlugin()

  const handleFileSelect = async (file: File | null) => {
    setSelectedFile(file)
    if (!file) {
      setPackageInfo(null)
      return
    }

    try {
      const info = await parseLocalPackageFile(file)
      setPackageInfo(info)
    }
    catch (error: any) {
      toast.error(error.message || t('installPlugin.installFromLocal.parseError', { ns: 'pluginManage' }))
      setPackageInfo(null)
    }
  }

  const handleInstall = useCallback(async () => {
    if (!selectedFile || !packageInfo)
      return
    await installPlugin({
      pluginUniqueIdentifier: packageInfo.pluginUniqueIdentifier,
      source: 'package',
    })
    toast.success(t('installPlugin.installFromLocal.success', { ns: 'pluginManage' }))
    onOpenChange(false)
  }, [selectedFile, packageInfo, installPlugin, t, onOpenChange])

  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className='w-[630px] sm:max-w-[630px]' onPointerDownOutside={(e) => {
      e.preventDefault()
    }} onEscapeKeyDown={(e) => {
      e.preventDefault()
    }}>
      <DialogHeader>
        <DialogTitle>{t('installPlugin.installFromLocal.title', { ns: 'pluginManage' })}</DialogTitle>
        <DialogDescription>{t('installPlugin.installFromLocal.description', { ns: 'pluginManage' })}</DialogDescription>
      </DialogHeader>
      <div className='flex items-center gap-2'>
        <span>{t('installPlugin.installFromLocal.installTipStart', { ns: 'pluginManage' })}</span>
        <span className='font-bold'>{t('installPlugin.installFromLocal.installTip', { ns: 'pluginManage' })}</span>
        <span>{t('installPlugin.installFromLocal.installTipEnd', { ns: 'pluginManage' })}</span>
      </div>
      <div className='flex flex-col gap-4'>
        <Uploader accept='.difypkg' onFileSelectAction={handleFileSelect}>
          {isParsing && (
            <div className='flex min-h-[118px] items-center justify-center text-sm text-muted-foreground'>
              <div className='mr-4 shrink-0'>
                <Loading />
              </div>
              <span>{t('installPlugin.installFromLocal.localPackage.loadingDescription', { ns: 'pluginManage' })}</span>
            </div>
          )}
          {packageInfo && !isParsing && <LocalPackage className='w-full hover:bg-gray-50' packageInfo={packageInfo} />}
        </Uploader>
      </div>
      <PluginStrategyCheck category={packageInfo?.category ?? null} />
      <DialogFooter className='flex gap-2'>
        <DialogClose asChild>
          <Button variant='secondary'>{t('installPlugin.installFromLocal.cancel', { ns: 'pluginManage' })}</Button>
        </DialogClose>
        <Button type='button' onClick={handleInstall} disabled={!selectedFile || !packageInfo || isInstalling} loading={isInstalling}>
          {t('installPlugin.installFromLocal.install', { ns: 'pluginManage' })}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog >
}

export default InstallFromLocal
