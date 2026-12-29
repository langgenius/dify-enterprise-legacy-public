'use client'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useAbortPluginInstanceEnvConfig, useDeletePluginInstanceEnv, useGetPluginInstanceConfig, useSavePluginInstanceEnv } from '@/services/plugin-manage'
import { Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ConfigConfirmModal } from './config-confirm-modal'
import Loading from '@/components/loading'
import { EnvList } from './env-list'

export type InstanceEnvFormProps = {
  instanceId: string
}

export const InstanceEnvForm = ({ instanceId }: InstanceEnvFormProps) => {
  const { t } = useTranslation()
  const { data: config, isLoading } = useGetPluginInstanceConfig(instanceId)
  const { mutateAsync: abortEnvConfigChanges } = useAbortPluginInstanceEnvConfig(instanceId)

  // Create wrapper hooks for EnvList component
  const useFetchEnv = () => {
    const result = useGetPluginInstanceConfig(instanceId)
    return {
      ...result,
      data: result.data?.env || { items: [] },
    } as any
  }

  const useSaveEnv = () => {
    return useSavePluginInstanceEnv(instanceId) as any
  }

  const useDeleteEnv = () => {
    return useDeletePluginInstanceEnv(instanceId) as any
  }

  const handleReset = () => {
    abortEnvConfigChanges()
  }

  if (isLoading) return <Loading />

  const hasChanges = config?.dirty || false

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2">
        <Label>
          {t('config.env.title', { ns: 'pluginManage' })}
        </Label>
        <Tooltip>
          <TooltipTrigger asChild>
            <Info className="h-4 w-4" />
          </TooltipTrigger>
          <TooltipContent side='right'>
            <p className="max-w-xs">{t('config.env.tooltip', { ns: 'pluginManage' })}</p>
          </TooltipContent>
        </Tooltip>
      </div>

      <EnvList
        useFetch={useFetchEnv}
        useSave={useSaveEnv}
        useDelete={useDeleteEnv}
      />

      <Separator />

      <div className="flex justify-end gap-4">
        <Button variant="outline" onClick={handleReset} disabled={!hasChanges}>
          {t('discard', { ns: 'common' })}
        </Button>
        <ConfigConfirmModal
          instanceId={instanceId}
          label={t('config.confirm.envLabel', { ns: 'pluginManage' })}
          source="env"
          buttonText={t('apply', { ns: 'common' })}
          buttonProps={{
            variant: 'default',
            disabled: !hasChanges,
          }}
        />
      </div>
    </div>
  )
}
