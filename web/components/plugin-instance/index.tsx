import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog'
import { useTranslation } from 'react-i18next'
import type { PluginItem } from '@/server/api/plugin_manager'
import type { ComponentProps } from 'react'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../ui/tabs'
import { InstanceEnvForm } from './instance-env-form'
import { Statistics } from './statistics'
import { ScrollArea } from '../ui/scroll-area'
import InstanceManage from './instance-manage'
import { useState } from 'react'
import { ResourceConfigForm } from './resource-config-form'

type PluginInstanceProps = Omit<ComponentProps<typeof Dialog>, 'children'> & {
  plugin: PluginItem
}

const PluginInstance = ({ plugin, ...props }: PluginInstanceProps) => {
  const { t } = useTranslation()
  const [activeTab, setActiveTab] = useState('statistics')

  return <Dialog
    {...props}
  >
    <DialogContent className='flex h-[768px] max-h-[75vh] w-3/4 min-w-[768px] flex-col sm:max-w-full'>
      <DialogHeader>
        <DialogTitle>
          {t('pluginInstance.title', { ns: 'pluginManage' })}
        </DialogTitle>
        <DialogDescription>{t('pluginInstance.description', { ns: 'pluginManage' })}</DialogDescription>
      </DialogHeader>
      <ScrollArea className='h-[calc(100%-64px)]'>
        <Tabs value={activeTab} onValueChange={setActiveTab}>
          <div className='sticky top-0 z-10 flex items-center justify-between bg-background backdrop-blur-xs'>
            <TabsList>
              <TabsTrigger className='min-w-32' value='statistics'>{t('statistics.title', { ns: 'pluginManage' })}</TabsTrigger>
              <TabsTrigger className='min-w-44' value='env'>{t('env.title', { ns: 'pluginManage' })}</TabsTrigger>
              <TabsTrigger className='min-w-44' value='resources'>{t('resources.title', { ns: 'pluginManage' })}</TabsTrigger>
              <TabsTrigger className='min-w-32' value='instance'>{t('pluginInstance.tabTitle', { ns: 'pluginManage' })}</TabsTrigger>
            </TabsList>
            <span>{t('pluginInstance.currentInstanceId', { ns: 'pluginManage' })}: {plugin.activeInstance?.id}</span>
          </div>
          <TabsContent className='h-full' value='env'>
            <InstanceEnvForm instanceId={plugin.activeInstance?.id ?? ''} />
          </TabsContent>
          <TabsContent className='h-full' value='resources'>
            <ResourceConfigForm instanceId={plugin.activeInstance?.id ?? ''} />
          </TabsContent>
          <TabsContent className='h-full' value='statistics'>
            <Statistics pluginInstanceId={plugin.activeInstance?.id ?? ''} />
          </TabsContent>
          <TabsContent className='h-full' value='instance'>
            <InstanceManage
              instanceId={plugin.activeInstance?.id ?? ''}
              pluginUniqueIdentifier={plugin.pluginUniqueIdentifier ?? ''}
              isActive={activeTab === 'instance'}
            />
          </TabsContent>
        </Tabs>
      </ScrollArea>
    </DialogContent>
  </Dialog>
}
export default PluginInstance
