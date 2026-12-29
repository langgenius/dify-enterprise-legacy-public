'use client'

import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Info } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { Button } from '@/components/ui/button'
import { DeleteResourceGroupDialog } from '@/components/usage-control-dialogs/delete-resource-group-dialog'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useResourceGroupSettings, useUpdateResourceGroup } from '@/services/usage-control'
import { toast } from 'sonner'
import type { ResourceGroupSettings } from '@/types/usage-control'

type GroupSettingsProps = {
  resourceGroupId: string
}

export function GroupSettings({ resourceGroupId }: GroupSettingsProps) {
  const { t } = useTranslation()
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)
  const { data: settings } = useResourceGroupSettings(resourceGroupId)
  const [isEditing, setIsEditing] = useState(false)
  const updateResourceGroup = useUpdateResourceGroup()
  const initialForm = useMemo(() => settings ? { ...settings } : null, [settings])
  const [form, setForm] = useState<ResourceGroupSettings | null>(null)
  const currentForm = form ?? initialForm

  const handleSave = async () => {
    if (!currentForm) return
    try {
      await updateResourceGroup.mutateAsync({
        id: resourceGroupId,
        name: currentForm.name,
        description: currentForm.description,
        policyEnabled: currentForm.policyEnabled,
        tokenQuota: currentForm.tokenQuota,
        rpmLimit: currentForm.rpmLimit,
        concurrencyLimit: currentForm.concurrencyLimit,
        rpmAction: currentForm.rpmAction,
        concurrencyAction: currentForm.concurrencyAction,
        tokenAction: currentForm.tokenAction,
      })
      toast.success(t('saveSuccess', { ns: 'common' }))
      setForm(null)
      setIsEditing(false)
    }
    catch (error) {
      console.error('更新资源组失败:', error)
    }
  }

  const handleCancel = () => {
    setForm(null)
    setIsEditing(false)
  }

  const handleEdit = () => {
    setForm({ ...currentForm } as ResourceGroupSettings)
    setIsEditing(true)
  }

  if (!currentForm) return null

  const updateField = <K extends keyof ResourceGroupSettings>(key: K, value: ResourceGroupSettings[K]) => {
    if (!isEditing) return
    setForm(prev => prev ? {
      ...prev,
      [key]: value,
    } : null)
  }

  return (
    <div className={cn(
      'resource-group-settings max-w-[600px] space-y-6',
      isEditing && 'is-editing',
    )}>
      <div className="space-y-2">
        <label className="text-sm font-medium">
          {t('settings.name', { ns: 'usageControl' })}
          <span className="ml-0.5 text-red-500">*</span>
        </label>
        <Input
          value={currentForm.name}
          onChange={e => updateField('name', e.target.value)}
          disabled={!isEditing}
        />
      </div>

      <div className="space-y-2">
        <label className="text-sm font-medium">
          {t('settings.description', { ns: 'usageControl' })}
        </label>
        <Textarea
          value={currentForm.description}
          onChange={e => updateField('description', e.target.value)}
          disabled={!isEditing}
          rows={3}
          className='max-h-[150px] resize-none'
        />
      </div>

      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <span className="text-sm font-semibold">
              {t('settings.policyEnabled', { ns: 'usageControl' })}
            </span>
            <Tooltip>
              <TooltipTrigger asChild>
                <Info className="h-4 w-4 text-gray-400" />
              </TooltipTrigger>
              <TooltipContent>
                {t('settings.policyEnabledDescription', { ns: 'usageControl' })}
              </TooltipContent>
            </Tooltip>
          </div>
          <Switch
            checked={currentForm.policyEnabled}
            onCheckedChange={v => updateField('policyEnabled', v)}
            disabled={!isEditing}
          />
        </div>
        <p className="text-xs text-gray-500">
          {t('settings.policyEnabledSubDescription', { ns: 'usageControl' })}
        </p>
      </div>

      {currentForm.policyEnabled && (
        <>
          <SettingsField label={t('settings.tokenQuota', { ns: 'usageControl' })}>
            <NumberInputWithSuffix
              value={currentForm.tokenQuota}
              onChange={v => updateField('tokenQuota', v)}
              suffix="Tokens"
              disabled={!isEditing}
            />
          </SettingsField>

          <SettingsField
            label={t('settings.rpmLimit', { ns: 'usageControl' })}
            tooltip={t('settings.rpmLimitTip', { ns: 'usageControl' })}
          >
            <NumberInputWithSuffix
              value={currentForm.rpmLimit}
              onChange={v => updateField('rpmLimit', v)}
              suffix="RPM"
              disabled={!isEditing}
            />
          </SettingsField>

          <SettingsField label={t('settings.concurrencyLimit', { ns: 'usageControl' })}>
            <NumberInputWithSuffix
              value={currentForm.concurrencyLimit}
              onChange={v => updateField('concurrencyLimit', v)}
              suffix={t('table.AppConcurrency', { ns: 'usageControl' })}
              disabled={!isEditing}
            />
          </SettingsField>
        </>
      )}

      <div className="flex items-center gap-4 pt-4">
        <Button
          size="sm"
          className="py-1.5"
          onClick={isEditing ? handleSave : handleEdit}
          disabled={updateResourceGroup.isPending}
        >
          {updateResourceGroup.isPending
            ? t('saving', { ns: 'common' })
            : isEditing
              ? t('save', { ns: 'common' })
              : t('settings.edit', { ns: 'usageControl' })}
        </Button>
        <button
          className="ml-4 cursor-pointer rounded-md border border-red-200 px-2 py-1.5 text-sm font-medium text-red-500 hover:text-red-600"
          onClick={isEditing ? handleCancel : () => setDeleteDialogOpen(true)}
        >
          {isEditing ? t('cancel', { ns: 'common' }) : t('settings.deleteGroup', { ns: 'usageControl' })}
        </button>
      </div>
      <DeleteResourceGroupDialog
        open={deleteDialogOpen}
        onOpenChange={setDeleteDialogOpen}
        groupName={currentForm.name}
        resourceGroupId={resourceGroupId}
      />
    </div>
  )
}

function SettingsField({
  label,
  tooltip,
  children,
}: {
  label: string
  tooltip?: string
  children: React.ReactNode
}) {
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-1">
        <label className="text-sm font-medium">{label}</label>
        {tooltip && (
          <Tooltip>
            <TooltipTrigger asChild>
              <Info className="h-3.5 w-3.5 text-gray-400" />
            </TooltipTrigger>
            <TooltipContent>{tooltip}</TooltipContent>
          </Tooltip>
        )}
      </div>
      {children}
    </div>
  )
}

function NumberInputWithSuffix({
  value,
  onChange,
  suffix,
  disabled,
}: {
  value: number
  onChange: (value: number) => void
  suffix: string
  disabled?: boolean
}) {
  const [inputValue, setInputValue] = useState(String(value))

  useEffect(() => {
    setInputValue(String(value))
  }, [value])

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const newValue = e.target.value
    setInputValue(newValue)
    if (newValue !== '')
      onChange(Number(newValue))
  }

  const handleBlur = () => {
    if (inputValue === '') {
      setInputValue('0')
      onChange(0)
    }
    else {
      setInputValue(String(value))
    }
  }

  return (
    <div className="relative w-40">
      <Input
        type="number"
        value={inputValue}
        onChange={handleChange}
        onBlur={handleBlur}
        disabled={disabled}
        className="pr-10"
      />
      <span className="pointer-events-none absolute top-0 right-0 flex h-full items-center justify-center rounded-r-md
    border border-[rgb(221,221,221)] bg-[rgb(248,247,247)] px-2.5 text-sm text-gray-800">
        {suffix}
      </span>
    </div>
  )
}
