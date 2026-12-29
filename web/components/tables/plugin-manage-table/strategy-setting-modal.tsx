import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { memo } from 'react'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { PluginInstallationScope } from '@/server/api/enterprise'
import { useGetPluginSettings, useUpdatePluginSettings } from '@/services/plugin-settings'
import { QuestionMarkCircledIcon } from '@radix-ui/react-icons'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { Settings2Icon } from 'lucide-react'

const StrategySettingModal = () => {
  const { t } = useTranslation()
  const { isLoading, data: pluginSettings } = useGetPluginSettings()
  const { isPending: isUpdating, mutateAsync: updatePluginSettings } = useUpdatePluginSettings()

  const [allowedDraft, setAllowedDraft] = useState<PluginInstallationScope>()
  const [restrictDraft, setRestrictDraft] = useState<boolean>()
  const allowed = allowedDraft ?? pluginSettings?.pluginInstallationScope ?? 'PLUGIN_INSTALLATION_SCOPE_ALL'
  const restrict = restrictDraft ?? pluginSettings?.restrictToMarketplaceOnly ?? false

  const handleSettingsUpdate = useCallback(async (data: {
    allowed: PluginInstallationScope,
    restrictChecked: boolean
  }) => {
    const { allowed, restrictChecked } = data
    await updatePluginSettings({
      pluginInstallationScope: allowed,
      restrictToMarketplaceOnly: restrictChecked,
    })
    setAllowedDraft(undefined)
    setRestrictDraft(undefined)
    toast.success(t('updateSuccess', { ns: 'pluginManage' }))
  }, [updatePluginSettings, t])
  return <Popover>
    <PopoverTrigger asChild>
      <Button variant='secondary'><Settings2Icon className='h-4 w-4' />{t('strategySettings.button', { ns: 'pluginManage' })}</Button>
    </PopoverTrigger>
    <PopoverContent className='w-96'>
      <div>
        <h4 className="mb-2 font-bold tracking-tight">{t('strategySettings.title', { ns: 'pluginManage' })}</h4>
        <p className="system-sm text-muted-foreground">{t('strategySettings.description', { ns: 'pluginManage' })}</p>
      </div>
      {isLoading && <div className='flex h-24 items-center'><Loading /></div>}
      {!isLoading && <>
        <div className='mt-8 flex flex-col gap-y-2'>
          <div className='flex items-center gap-x-2'>
            <Label>{t('allowedLabel', { ns: 'pluginManage' })}</Label>
            <Tooltip>
              <TooltipTrigger asChild>
                <QuestionMarkCircledIcon className='ml-1 h-4 w-4 text-muted-foreground' />
              </TooltipTrigger>
              <TooltipContent>
                <p>{t('allowedTooltip', { ns: 'pluginManage' })}</p>
              </TooltipContent>
            </Tooltip>
          </div>
          <Select disabled={isUpdating} onValueChange={(v: PluginInstallationScope) => {
            setAllowedDraft(v)
            handleSettingsUpdate({
              allowed: v,
              restrictChecked: restrict,
            })
          }} value={allowed}>
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="PLUGIN_INSTALLATION_SCOPE_ALL">{t('allowedOptions.all', { ns: 'pluginManage' })}</SelectItem>
                <SelectItem value="PLUGIN_INSTALLATION_SCOPE_OFFICIAL_AND_SPECIFIC_PARTNERS">{t('allowedOptions.partner', { ns: 'pluginManage' })}</SelectItem>
                <SelectItem value="PLUGIN_INSTALLATION_SCOPE_OFFICIAL_ONLY">{t('allowedOptions.official', { ns: 'pluginManage' })}</SelectItem>
                <SelectItem value="PLUGIN_INSTALLATION_SCOPE_NONE">{t('allowedOptions.denied', { ns: 'pluginManage' })}</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
        <div className='mt-4 flex flex-row items-center gap-x-4 py-2'>
          <div className='flex items-center gap-x-2'>
            <label>{t('restrict', { ns: 'pluginManage' })}</label>
            <Tooltip>
              <TooltipTrigger asChild>
                <QuestionMarkCircledIcon className='ml-1 h-4 w-4 text-muted-foreground' />
              </TooltipTrigger>
              <TooltipContent>
                <p>{t('restrictTooltip', { ns: 'pluginManage' })}</p>
              </TooltipContent>
            </Tooltip>
          </div>
          {isUpdating ? <div className='h-3 w-3'><Loading /></div> : (
            <Switch disabled={isUpdating} checked={restrict} onCheckedChange={(v) => {
              setRestrictDraft(v)
              handleSettingsUpdate({
                allowed,
                restrictChecked: v,
              })
            }} />)}
        </div>
      </>}
    </PopoverContent>
  </Popover>
}

export default memo(StrategySettingModal)
