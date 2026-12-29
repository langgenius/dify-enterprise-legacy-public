'use client'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { useAbortResourceConfigChanges, useGetPluginInstanceConfig, useGetPluginResourceRequests, useUpdateResourceConfig } from '@/services/plugin-manage'
import { Info } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfigConfirmModal } from './config-confirm-modal'
import Loading from '@/components/loading'
import { useDebounceFn } from 'ahooks'
import { InputNumber } from '../base/input-number'

export type ResourceConfigFormProps = {
  instanceId: string
}

const toGigabytes = (bytes: number) => {
  return Number((bytes / 1024 / 1024 / 1024).toFixed(2))
}

const ResourceConfigFormContent = ({ instanceId }: ResourceConfigFormProps) => {
  const { t } = useTranslation()
  const { data: resourceRequests, isLoading: isLoadingResourceRequests } = useGetPluginResourceRequests()
  const { data: config, isLoading } = useGetPluginInstanceConfig(instanceId)
  const [cpuLimitDraft, setCpuLimitDraft] = useState<string>()
  const [memoryLimitDraft, setMemoryLimitDraft] = useState<string>()
  const { mutateAsync: updateResourceConfig, isPending: isSaving } = useUpdateResourceConfig(instanceId)
  const { mutateAsync: abortResourceConfigChanges, isPending: isAborting } = useAbortResourceConfigChanges(instanceId)

  const memoryRequest = resourceRequests?.memoryRequest
  const minCpuLimit = useMemo(() => resourceRequests?.cpuRequest ?? 0, [resourceRequests?.cpuRequest])
  const minMemoryLimit = useMemo(() => {
    if (!memoryRequest) return 0
    let value = memoryRequest
    if (typeof memoryRequest === 'number')
      value = Number.parseFloat(value.toString())
    return toGigabytes(value)
  }, [memoryRequest])
  const cpuLimit = cpuLimitDraft ?? String(config?.resourceConfig?.cpuLimit ?? minCpuLimit)
  const memoryLimit = memoryLimitDraft ?? String(config?.resourceConfig?.memoryLimit ? toGigabytes(config.resourceConfig.memoryLimit) : minMemoryLimit)
  const hasChanges = config?.dirty || false

  const validateAndSubmitCpu = useCallback((value: string) => {
    const numValue = Number.parseFloat(value)
    if (Number.isNaN(numValue) || numValue < minCpuLimit) {
      setCpuLimitDraft(String(minCpuLimit))
      updateResourceConfig({
        cpuLimit: String(minCpuLimit),
        memoryLimit: `${memoryLimit}Gi`,
      })
      return
    }
    setCpuLimitDraft(String(numValue))
    updateResourceConfig({
      cpuLimit: String(numValue),
      memoryLimit: `${memoryLimit}Gi`,
    })
  }, [minCpuLimit, memoryLimit, updateResourceConfig])

  const validateAndSubmitMemory = useCallback((value: string) => {
    const numValue = Number.parseFloat(value)
    if (Number.isNaN(numValue) || numValue < minMemoryLimit) {
      setMemoryLimitDraft(String(minMemoryLimit))
      updateResourceConfig({
        cpuLimit,
        memoryLimit: `${minMemoryLimit}Gi`,
      })
      return
    }
    setMemoryLimitDraft(String(numValue))
    updateResourceConfig({
      cpuLimit,
      memoryLimit: `${numValue}Gi`,
    })
  }, [minMemoryLimit, cpuLimit, updateResourceConfig])

  const { run: debouncedValidateCpu } = useDebounceFn(validateAndSubmitCpu, { wait: 1000 })

  const { run: debouncedValidateMemory } = useDebounceFn(validateAndSubmitMemory, { wait: 1000 })

  const clearDrafts = useCallback(() => {
    setCpuLimitDraft(undefined)
    setMemoryLimitDraft(undefined)
  }, [])

  const handleReset = async () => {
    await abortResourceConfigChanges()
    clearDrafts()
  }

  const handleCpuChange = useCallback((value: string) => {
    setCpuLimitDraft(value)
    debouncedValidateCpu(value)
  }, [debouncedValidateCpu])

  const handleMemoryChange = useCallback((value: string) => {
    setMemoryLimitDraft(value)
    debouncedValidateMemory(value)
  }, [debouncedValidateMemory])

  if (isLoading || isLoadingResourceRequests) return <Loading />

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2">
        <Label>
          {t('config.resource.title', { ns: 'pluginManage' })}
        </Label>
        <TooltipProvider>
          <Tooltip>
            <TooltipTrigger asChild>
              <Info className="h-4 w-4" />
            </TooltipTrigger>
            <TooltipContent side='right'>
              <p className="max-w-xs">{t('config.resource.tooltip', { ns: 'pluginManage' })}</p>
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="space-y-2">
          <Label className='text-gray-500'>{t('config.resource.cpuLimit.label', { ns: 'pluginManage' })}</Label>
          <div className="relative">
            <InputNumber
              id="cpu-limit"
              min={minCpuLimit}
              step="0.1"
              value={Number(cpuLimit)}
              onChange={value => handleCpuChange(String(value))}
              disabled={isSaving}
              unit={t('config.resource.cpuLimit.unit', { ns: 'pluginManage' })}
            />
          </div>
        </div>

        <div className="space-y-2">
          <Label className='text-gray-500'>{t('config.resource.memoryLimit.label', { ns: 'pluginManage' })}</Label>
          <div className="relative">
            <InputNumber
              id="memory-limit"
              min={minMemoryLimit}
              step="0.1"
              value={Number(memoryLimit)}
              onChange={value => handleMemoryChange(String(value))}
              disabled={isSaving}
              unit={t('config.resource.memoryLimit.unit', { ns: 'pluginManage' })}
            />
          </div>
        </div>
      </div>

      <Separator />

      <div className="flex justify-end gap-4">
        <Button variant="outline" onClick={handleReset} disabled={!hasChanges} loading={isAborting}>
          {t('discard', { ns: 'common' })}
        </Button>
        <ConfigConfirmModal
          instanceId={instanceId}
          label={t('config.confirm.resourceLabel', { ns: 'pluginManage' })}
          source="resource"
          buttonText={t('apply', { ns: 'common' })}
          onCompleted={clearDrafts}
          buttonProps={{
            variant: 'default',
            disabled: !hasChanges,
          }}
        />
      </div>
    </div>
  )
}

export const ResourceConfigForm = ({ instanceId }: ResourceConfigFormProps) => {
  return <ResourceConfigFormContent key={instanceId} instanceId={instanceId} />
}
