import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { ChevronDownIcon, PlusIcon } from 'lucide-react'
import { memo, useEffect, useState } from 'react'
import InstallFromMarketplace from './install-from-marketplace'
import InstallTask from './install-task'
import PluginInstallLogs from './install-logs'
import { useTranslation } from 'react-i18next'
import InstallFromLocal from './install-from-local'
import { useGetPluginSettings } from '@/services/plugin-settings'
import { useInstallPluginStore } from './install-plugin-store'
import { getMarketplaceEnabled } from '@/config'

const InstallPlugin = () => {
  const { t } = useTranslation()
  const marketplaceEnabled = getMarketplaceEnabled()
  const [openInstallFromMarketplace, setOpenInstallFromMarketplace] = useState(false)
  const [openInstallLogsDialog, setOpenInstallLogsDialog] = useState(false)
  const [openInstallFromLocal, setOpenInstallFromLocal] = useState(false)

  const { data: pluginSettings } = useGetPluginSettings()
  const setPluginSettings = useInstallPluginStore(s => s.setPluginSettings)
  useEffect(() => {
    if (pluginSettings)
      setPluginSettings(pluginSettings)
  }, [pluginSettings, setPluginSettings])

  return <>
    <div className='flex items-center gap-x-4'>
      <InstallTask onClick={() => {
        setOpenInstallLogsDialog(true)
      }} />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant='outline'><PlusIcon /> <span>{t('installPlugin.button', { ns: 'pluginManage' })}</span><ChevronDownIcon /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuGroup>
            {marketplaceEnabled && <DropdownMenuItem onClick={() => {
              setOpenInstallFromMarketplace(true)
            }}>{t('installPlugin.installFromMarketplace.label', { ns: 'pluginManage' })}</DropdownMenuItem>}
            <DropdownMenuItem onClick={() => {
              setOpenInstallFromLocal(true)
            }}>{t('installPlugin.installFromLocal.label', { ns: 'pluginManage' })}</DropdownMenuItem>
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
    <InstallFromMarketplace open={openInstallFromMarketplace} onOpenChange={setOpenInstallFromMarketplace} />
    <InstallFromLocal open={openInstallFromLocal} onOpenChange={setOpenInstallFromLocal} />
    <PluginInstallLogs open={openInstallLogsDialog} onOpenChange={setOpenInstallLogsDialog} />
  </>
}
export default memo(InstallPlugin)
