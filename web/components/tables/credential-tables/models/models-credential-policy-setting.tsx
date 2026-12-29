'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { CirclePlusIcon, CircleXIcon, Settings2Icon } from 'lucide-react'
import { memo, useCallback, useMemo, useState } from 'react'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { DialogProps } from '@radix-ui/react-dialog'
import ModelSelector from '../components/model-selector'
import type { CheckCredentialPolicyReply, ListInstalledPluginItem } from '@/server/api/plugin_manager'
import { useDownloadCredentialPolicyAffectScope, useGetCredentialPolicy, useGetCredentialPolicyAffectScope, useUpdateCredentialPolicySetting } from '@/services/credentials'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import PluginAvatar from '../../../base/plugin-avatar'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Badge } from '@/components/ui/badge'

type CredentialPolicySettingConfirmProps = DialogProps & {
  isLoading?: boolean;
  onConfirm?: () => void;
  affectScope?: CheckCredentialPolicyReply;
  onExport: () => void;
  isExporting?: boolean;
}
const CredentialPolicySettingConfirm = (props: CredentialPolicySettingConfirmProps) => {
  const { t } = useTranslation()
  return <Dialog modal {...props}>
    <DialogContent className='sm:max-w-4xl'>
      <DialogHeader>
        <DialogTitle>{t('policySetting.modelsConfirm.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('policySetting.modelsConfirm.description', {
          ns: 'credentials',
          usageCount: props.affectScope?.usageCount,
        })}</DialogDescription>
      </DialogHeader>
      <ScrollArea className='relative max-h-[500px] w-full overflow-y-auto'>
        <Table>
          <TableHeader className='sticky top-0 z-10 bg-background'>
            <TableRow>
              <TableHead>{t('policySetting.modelsConfirm.table.workspace', { ns: 'credentials' })}</TableHead>
              <TableHead>{t('policySetting.modelsConfirm.table.pluginName', { ns: 'credentials' })}</TableHead>
              <TableHead>{t('policySetting.modelsConfirm.table.modelName', { ns: 'credentials' })}</TableHead>
              <TableHead>{t('policySetting.modelsConfirm.table.credentialName', { ns: 'credentials' })}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {
              (props.affectScope?.items && props.affectScope?.items.length > 0)
                ? props.affectScope?.items.map((item, index) => (<TableRow key={`${item.workspace?.id}_${index}`}>
                  <TableCell>{item.workspace?.name}</TableCell>
                  <TableCell>{item.providerName}</TableCell>
                  <TableCell>{item.generalModel === 'GENERAL_MODEL_GENERAL' ? t('policySetting.modelsConfirm.officialModel', { ns: 'credentials' }) : item.customerModelName}</TableCell>
                  <TableCell>
                    {item.credentialName}
                    {item.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('policySetting.modelsConfirm.table.default', { ns: 'credentials' })}</Badge>}
                  </TableCell>
                </TableRow>))
                : <TableRow>
                  <TableCell
                    colSpan={4}
                    className="h-24 text-center"
                  >
                    {t('noResult', { ns: 'common' })}
                  </TableCell>
                </TableRow>
            }
          </TableBody>
        </Table>
      </ScrollArea>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant="secondary">{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button variant='secondary' loading={props.isExporting} onClick={props.onExport}>{t('policySetting.modelsConfirm.export', { ns: 'credentials' })}</Button>
        <Button variant='default' loading={props.isLoading} disabled={props.isLoading} onClick={() => {
          props.onConfirm?.()
        }}>{t('policySetting.modelsConfirm.confirm', { ns: 'credentials' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

const ModelsCredentialPolicySetting = () => {
  const [open, setOpen] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [modelsDraft, setModelsDraft] = useState<Record<'allow' | 'deny', ListInstalledPluginItem[]>>()
  const [allowCustomModelCredentialsDraft, setAllowCustomModelCredentialsDraft] = useState<'allow' | 'deny'>()
  const { t } = useTranslation()

  const { data: currentPolicy } = useGetCredentialPolicy(open)
  const policyKey = currentPolicy ? currentPolicy.allowModelsUseCustomToken ? 'allow' : 'deny' : 'allow'
  const models = useMemo(() => {
    if (modelsDraft)
      return modelsDraft
    const policyModels = currentPolicy?.exceptModelPlugins?.map(model => ({
      pluginId: model.pluginId,
      name: model.pluginName,
      icon: model.pluginIcon,
      iconDark: model.pluginIconDark,
      author: model.pluginName,
      label: {},
    })) ?? []
    return {
      allow: policyKey === 'allow' ? policyModels : [],
      deny: policyKey === 'deny' ? policyModels : [],
    }
  }, [currentPolicy?.exceptModelPlugins, modelsDraft, policyKey])
  const allowCustomModelCredentials = allowCustomModelCredentialsDraft ?? policyKey

  const { isPending, mutateAsync: updatePolicySetting } = useUpdateCredentialPolicySetting()

  const { isPending: isGetAffectScope, mutateAsync: getAffectScope, data: affectScope } = useGetCredentialPolicyAffectScope()

  const { isPending: isExporting, mutateAsync: exportAffectScope } = useDownloadCredentialPolicyAffectScope()
  const handleExport = useCallback(async () => {
    await exportAffectScope({
      type: 'CREDENTIAL_TYPE_MODEL',
      allowToolsUseCustomToken: false,
      exceptToolPlugins: [],
      allowModelsUseCustomToken: allowCustomModelCredentials === 'allow',
      exceptModelPlugins: models[allowCustomModelCredentials].map(model => model.pluginId!),
    })
    toast.success(t('policySetting.exportSuccess', { ns: 'credentials' }) || 'Exported successfully')
  }, [allowCustomModelCredentials, exportAffectScope, models, t])

  const handleConfirmUpdateSettings = useCallback(async () => {
    try {
      await updatePolicySetting({
        type: 'CREDENTIAL_TYPE_MODEL',
        allowToolsUseCustomToken: false,
        exceptToolPlugins: [],
        allowModelsUseCustomToken: allowCustomModelCredentials === 'allow',
        exceptModelPlugins: models[allowCustomModelCredentials].map(model => model.pluginId!),
      })
      toast.success(t('policySetting.saveSuccess', { ns: 'credentials' }) || 'Saved successfully')
      setModelsDraft(undefined)
      setAllowCustomModelCredentialsDraft(undefined)
      setConfirmOpen(false)
      setOpen(false)
    }
    catch (error) { console.error(error) }
  }, [allowCustomModelCredentials, models, updatePolicySetting, t])

  const handleConfirmSettings = useCallback(async () => {
    if (allowCustomModelCredentials === 'allow' && models.allow.length === 0) {
      handleConfirmUpdateSettings()
      return
    }
    if (isGetAffectScope) return
    try {
      await getAffectScope({
        type: 'CREDENTIAL_TYPE_MODEL',
        allowToolsUseCustomToken: false,
        exceptToolPlugins: [],
        allowModelsUseCustomToken: allowCustomModelCredentials === 'allow',
        exceptModelPlugins: models[allowCustomModelCredentials].map(model => model.pluginId!),
      })
      setModelsDraft(models)
      setAllowCustomModelCredentialsDraft(allowCustomModelCredentials)
      setConfirmOpen(true)
      setOpen(false)
    }
    catch (error) {
      console.error('Failed to get credential policy affect scope:', error)
    }
  }, [allowCustomModelCredentials, getAffectScope, handleConfirmUpdateSettings, isGetAffectScope, models])

  const handleModelChange = useCallback((value: string, model: ListInstalledPluginItem) => {
    setModelsDraft((prev) => {
      const next = prev ?? models
      const data = next[allowCustomModelCredentials]
      if (data.find(m => m.pluginId === model.pluginId))
        next[allowCustomModelCredentials] = data.filter(m => m.pluginId !== model.pluginId)
      else
        next[allowCustomModelCredentials] = [...data, model]
      return { ...next }
    })
  }, [allowCustomModelCredentials, models])
  const handleOpenChange = useCallback((value: boolean) => {
    setOpen(value)
    if (!value) {
      setModelsDraft(undefined)
      setAllowCustomModelCredentialsDraft(undefined)
    }
  }, [])
  return <>
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button variant='outline'>
          <Settings2Icon className='h-4 w-4' />
          <span>{t('policySetting.button', { ns: 'credentials' })}</span>
        </Button>
      </DialogTrigger>
      <DialogContent className='min-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('policySetting.title', { ns: 'credentials' })}</DialogTitle>
          <DialogDescription>{t('policySetting.description', { ns: 'credentials' })}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-y-3 p-4">
          <Label>{t('policySetting.models', { ns: 'credentials' })}</Label>
          <div className="flex items-center gap-x-4">
            <Label className="system-sm font-normal text-muted-foreground">{t('policySetting.allowCustomModelCredentials', { ns: 'credentials' })}</Label>
            <RadioGroup className="flex items-center gap-x-4" value={allowCustomModelCredentials} onValueChange={(v: 'allow' | 'deny') => {
              setModelsDraft(models)
              setAllowCustomModelCredentialsDraft(v)
            }}>
              <div className="flex items-center gap-x-2">
                <RadioGroupItem value='allow' id='model_allow' />
                <Label htmlFor='model_allow'>{t('policySetting.allow', { ns: 'credentials' })}</Label>
              </div>
              <div className="flex items-center gap-x-2">
                <RadioGroupItem value='deny' id='model_deny' />
                <Label htmlFor='model_deny'>{t('policySetting.disallow', { ns: 'credentials' })}</Label>
              </div>
            </RadioGroup>
          </div>
          <div className="rounded-lg border-[1.5px] border-primary">
            <div className="flex h-8 items-center justify-between px-2">
              <Label className="text-xs font-normal text-muted-foreground">
                {t('policySetting.exceptPlugins',
                  {
                    ns: 'credentials',
                    type: allowCustomModelCredentials === 'allow'
                      ? t('policySetting.disallow', { ns: 'credentials' })
                      : t('policySetting.allow', { ns: 'credentials' }),
                  })}
              </Label>
              <ModelSelector
                selectedPlugin={models[allowCustomModelCredentials]}
                closeOnSelect={false}
                trigger={
                  <Button className="bg-primary-foreground text-primary" variant='secondary' size='sm'>
                    <CirclePlusIcon /> {t('add', { ns: 'common' })}
                  </Button>
                }
                onValueChange={handleModelChange} />
            </div>
            <div className="flex flex-col items-start gap-y-2 p-2">
              <p className="m-0 text-xs text-muted-foreground">
                {t('policySetting.exceptPluginCount', {
                  ns: 'credentials',
                  count: models[allowCustomModelCredentials]?.length,
                })}
              </p>
              <div className='max-h-48 overflow-y-auto'>
                <div className='flex flex-wrap gap-2'>
                  {models[allowCustomModelCredentials].map((model, index) => (
                    <div key={model.pluginId} className="group inline-flex items-center gap-x-1 rounded-full bg-gray-100 p-1">
                      <PluginAvatar plugin={model} />
                      <div className='flex flex-1 items-center'>
                        <div className='flex flex-1 items-center justify-between'>
                          <div className='mx-1 w-full max-w-[80px] grow truncate'>
                            <span className="system-sm">{model.name}</span>
                          </div>
                          <span className="shrink-0 system-sm text-muted-foreground">{model.author}</span>
                        </div>
                        <CircleXIcon onClick={() => {
                          setModelsDraft((prev) => {
                            const next = prev ?? models
                            const data = next[allowCustomModelCredentials]
                            next[allowCustomModelCredentials] = data.filter((_, i) => i !== index)
                            return { ...next }
                          })
                        }} className="invisible h-3 w-3 shrink-0 cursor-pointer text-muted-foreground group-hover:visible" />
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            </div>
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">{t('cancel', { ns: 'common' })}</Button>
          </DialogClose>
          <Button variant='default' loading={isGetAffectScope} onClick={handleConfirmSettings}>{t('save', { ns: 'common' })}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
    <CredentialPolicySettingConfirm affectScope={affectScope} isLoading={isPending} open={confirmOpen} onOpenChange={setConfirmOpen} onConfirm={handleConfirmUpdateSettings} isExporting={isExporting} onExport={handleExport} />
  </>
}

export default memo(ModelsCredentialPolicySetting)
