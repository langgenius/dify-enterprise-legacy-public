import { useTranslation } from 'react-i18next'
import { useInstallPluginStore } from '../install-plugin-store'
import { AlertTriangleIcon } from 'lucide-react'

type PluginStrategyCheckProps = {
  category: string | null | undefined
}

const PluginStrategyCheck = ({ category }: PluginStrategyCheckProps) => {
  const { t } = useTranslation()
  const pluginSettings = useInstallPluginStore(s => s.pluginSettings)

  if (!pluginSettings || !category) return null
  if (pluginSettings.pluginInstallationScope === 'PLUGIN_INSTALLATION_SCOPE_ALL') return null
  if (pluginSettings.pluginInstallationScope === 'PLUGIN_INSTALLATION_SCOPE_NONE') {
    return <div className='flex items-center gap-x-2 text-orange-400'>
      <AlertTriangleIcon className='h-4 w-4 shrink-0' />
      <span className='text-sm'>{t('installPlugin.installFromLocal.none', { ns: 'pluginManage' })}</span>
    </div>
  }
  if (pluginSettings.pluginInstallationScope === 'PLUGIN_INSTALLATION_SCOPE_OFFICIAL_ONLY') {
    if (category !== 'langgenius') {
      return <div className='flex items-center gap-x-2 text-orange-400'>
        <AlertTriangleIcon className='h-4 w-4 shrink-0' />
        <span className='text-sm'>{t('installPlugin.installFromLocal.officialOnly', { ns: 'pluginManage' })}</span>
      </div>
    }
    else { return null }
  }
  if (pluginSettings.pluginInstallationScope === 'PLUGIN_INSTALLATION_SCOPE_OFFICIAL_AND_SPECIFIC_PARTNERS') {
    if (category !== 'langgenius' && category !== 'partner') {
      return <div className='flex items-center gap-x-2 text-orange-400'>
        <AlertTriangleIcon className='h-4 w-4 shrink-0' />
        <span className='text-sm'>{t('installPlugin.installFromLocal.specificPartnersOnly', { ns: 'pluginManage' })}</span>
      </div>
    }
    else { return null }
  }
  return null
}

export default PluginStrategyCheck
