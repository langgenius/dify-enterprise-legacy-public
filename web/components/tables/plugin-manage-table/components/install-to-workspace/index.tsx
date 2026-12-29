import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import type { PluginItem, PluginTypeSimpleRequest } from '@/server/api/plugin_manager'
import { useTranslation } from 'react-i18next'
import InstalledWorkspaceList from './installed-workspace-list'
import { useState } from 'react'

type InstallToWorkspaceProps = {
  pluginId: PluginTypeSimpleRequest['pluginId']
  plugin: PluginItem
  allWorkspacePolicyEnabled: boolean
}

const InstallToWorkspace = ({ pluginId, plugin, allWorkspacePolicyEnabled }: InstallToWorkspaceProps) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return <Dialog modal open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>
      <span className='cursor-pointer py-1 font-normal text-primary'>
        {t('installManage.button', { ns: 'pluginManage' })}
      </span>
    </DialogTrigger>
    <DialogContent className='w-[960px] sm:max-w-none'>
      <DialogHeader>
        <DialogTitle>
          {t('installManage.title', { ns: 'pluginManage' })}
        </DialogTitle>
        <DialogDescription>{t('installManage.description', { ns: 'pluginManage' })}</DialogDescription>
      </DialogHeader>
      {open && (
        <InstalledWorkspaceList
          pluginId={pluginId}
          plugin={plugin}
          allWorkspacePolicyEnabled={allWorkspacePolicyEnabled}
          onSuccess={() => setOpen(false)}
        />
      )}
    </DialogContent>
  </Dialog>
}
export default InstallToWorkspace
