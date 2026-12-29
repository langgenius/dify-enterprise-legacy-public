'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { CirclePlusIcon, CircleXIcon, Settings2Icon } from 'lucide-react'
import { memo, useCallback, useMemo, useState } from 'react'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { DialogProps } from '@radix-ui/react-dialog'
import ToolSelector from '../components/tool-selector'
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
        <DialogTitle>{t('policySetting.toolsConfirm.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('policySetting.toolsConfirm.description', {
          ns: 'credentials',
          usageCount: props.affectScope?.usageCount,
        })}</DialogDescription>
      </DialogHeader>
      <ScrollArea className='relative max-h-[500px] w-full overflow-y-auto'>
        <Table allowScroll={false} className='table-fixed'>
          <TableHeader className='sticky top-0 z-10 bg-background'>
            <TableRow>
              <TableHead className='w-1/4 whitespace-normal'>{t('policySetting.toolsConfirm.table.workspace', { ns: 'credentials' })}</TableHead>
              <TableHead className='w-1/4 whitespace-normal'>{t('policySetting.toolsConfirm.table.appName', { ns: 'credentials' })}</TableHead>
              <TableHead className='w-1/4 whitespace-normal'>{t('policySetting.toolsConfirm.table.pluginName', { ns: 'credentials' })}</TableHead>
              <TableHead className='w-1/4 whitespace-normal'>{t('policySetting.toolsConfirm.table.credentialName', { ns: 'credentials' })}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {
              (props.affectScope?.items && props.affectScope?.items.length > 0)
                ? props.affectScope?.items.map((item, index) => (<TableRow key={`${item.workspace?.id}_${index}`}>
                  <TableCell>
                    <div className='truncate' title={item.workspace?.name}>{item.workspace?.name}</div>
                  </TableCell>
                  <TableCell>
                    <div className='truncate' title={item.workflow?.appName}>{item.workflow?.appName}</div>
                  </TableCell>
                  <TableCell>
                    <div className='truncate' title={item.providerName}>{item.providerName}</div>
                  </TableCell>
                  <TableCell>
                    <div className='flex min-w-0 items-center gap-1'>
                      <span className='min-w-0 truncate' title={item.credentialName}>{item.credentialName}</span>
                      {item.isDefault && <Badge variant='outline' className='shrink-0 rounded-sm text-muted-foreground'>{t('policySetting.toolsConfirm.table.default', { ns: 'credentials' })}</Badge>}
                    </div>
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
        <Button variant='secondary' loading={props.isExporting} onClick={props.onExport}>{t('policySetting.toolsConfirm.export', { ns: 'credentials' })}</Button>
        <Button variant='default' loading={props.isLoading} disabled={props.isLoading} onClick={() => {
          props.onConfirm?.()
        }}>{t('policySetting.toolsConfirm.confirm', { ns: 'credentials' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

const ToolsCredentialPolicySetting = () => {
  const [open, setOpen] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [toolsDraft, setToolsDraft] = useState<Record<'allow' | 'deny', ListInstalledPluginItem[]>>()
  const [allowCustomToolCredentialsDraft, setAllowCustomToolCredentialsDraft] = useState<'allow' | 'deny'>()
  const { t } = useTranslation()

  const { data: currentPolicy } = useGetCredentialPolicy(open)
  const policyKey = currentPolicy ? currentPolicy.allowToolsUseCustomToken ? 'allow' : 'deny' : 'allow'
  const tools = useMemo(() => {
    if (toolsDraft)
      return toolsDraft
    const policyTools = currentPolicy?.exceptToolPlugins?.map(plugin => ({
      pluginId: plugin.pluginId,
      name: plugin.pluginName,
      icon: plugin.pluginIcon,
      iconDark: plugin.pluginIconDark,
      author: plugin.pluginName,
      label: {},
    })) ?? []
    return {
      allow: policyKey === 'allow' ? policyTools : [],
      deny: policyKey === 'deny' ? policyTools : [],
    }
  }, [currentPolicy?.exceptToolPlugins, policyKey, toolsDraft])
  const allowCustomToolCredentials = allowCustomToolCredentialsDraft ?? policyKey

  const { isPending, mutateAsync: updatePolicySetting } = useUpdateCredentialPolicySetting()

  const { isPending: isGetAffectScope, mutateAsync: getAffectScope, data: affectScope } = useGetCredentialPolicyAffectScope()

  const { isPending: isExporting, mutateAsync: exportAffectScope } = useDownloadCredentialPolicyAffectScope()
  const handleExport = useCallback(async () => {
    await exportAffectScope({
      type: 'CREDENTIAL_TYPE_PLUGIN',
      allowToolsUseCustomToken: allowCustomToolCredentials === 'allow',
      exceptToolPlugins: tools[allowCustomToolCredentials].map(tool => tool.pluginId!),
      allowModelsUseCustomToken: false,
      exceptModelPlugins: [],
    })
    toast.success(t('policySetting.exportSuccess', { ns: 'credentials' }) || 'Exported successfully')
  }, [allowCustomToolCredentials, exportAffectScope, t, tools])

  const handleConfirmUpdateSettings = useCallback(async () => {
    try {
      await updatePolicySetting({
        type: 'CREDENTIAL_TYPE_PLUGIN',
        allowToolsUseCustomToken: allowCustomToolCredentials === 'allow',
        exceptToolPlugins: tools[allowCustomToolCredentials].map(tool => tool.pluginId!),
        allowModelsUseCustomToken: false,
        exceptModelPlugins: [],
      })
      toast.success(t('policySetting.saveSuccess', { ns: 'credentials' }) || 'Saved successfully')
      setToolsDraft(undefined)
      setAllowCustomToolCredentialsDraft(undefined)
      setConfirmOpen(false)
      setOpen(false)
    }
    catch (error) { console.error(error) }
  }, [allowCustomToolCredentials, tools, updatePolicySetting, t])

  const handleConfirmSettings = useCallback(async () => {
    if (allowCustomToolCredentials === 'allow' && tools.allow.length === 0) {
      handleConfirmUpdateSettings()
      return
    }
    if (isGetAffectScope) return
    try {
      await getAffectScope({
        type: 'CREDENTIAL_TYPE_PLUGIN',
        allowToolsUseCustomToken: allowCustomToolCredentials === 'allow',
        exceptToolPlugins: tools[allowCustomToolCredentials].map(tool => tool.pluginId!),
        allowModelsUseCustomToken: false,
        exceptModelPlugins: [],
      })
      setToolsDraft(tools)
      setAllowCustomToolCredentialsDraft(allowCustomToolCredentials)
      setConfirmOpen(true)
      setOpen(false)
    }
    catch (error) {
      console.error('Failed to get credential policy affect scope:', error)
    }
  }, [allowCustomToolCredentials, getAffectScope, handleConfirmUpdateSettings, isGetAffectScope, tools])

  const handleToolChange = useCallback((value: string, tool: ListInstalledPluginItem) => {
    setToolsDraft((prev) => {
      const next = prev ?? tools
      const data = next[allowCustomToolCredentials]
      if (data.find(t => t.pluginId === tool.pluginId))
        next[allowCustomToolCredentials] = data.filter(t => t.pluginId !== tool.pluginId)
      else
        next[allowCustomToolCredentials] = [...data, tool]
      return { ...next }
    })
  }, [allowCustomToolCredentials, tools])
  const handleOpenChange = useCallback((value: boolean) => {
    setOpen(value)
    if (!value) {
      setToolsDraft(undefined)
      setAllowCustomToolCredentialsDraft(undefined)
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
      <DialogContent className='sm:min-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('policySetting.title', { ns: 'credentials' })}</DialogTitle>
          <DialogDescription>{t('policySetting.description', { ns: 'credentials' })}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-y-3 p-4">
          <Label>{t('policySetting.tools', { ns: 'credentials' })}</Label>
          <div className="flex items-center gap-x-4">
            <Label className="system-sm font-normal text-muted-foreground">{t('policySetting.allowCustomToolCredentials', { ns: 'credentials' })}</Label>
            <RadioGroup className="flex items-center gap-x-4" value={allowCustomToolCredentials} onValueChange={(v: 'allow' | 'deny') => {
              setToolsDraft(tools)
              setAllowCustomToolCredentialsDraft(v)
            }}>
              <div className="flex items-center gap-x-2">
                <RadioGroupItem value='allow' id='tool_allow' />
                <Label htmlFor='tool_allow'>{t('policySetting.allow', { ns: 'credentials' })}</Label>
              </div>
              <div className="flex items-center gap-x-2">
                <RadioGroupItem value='deny' id='tool_deny' />
                <Label htmlFor='tool_deny'>{t('policySetting.disallow', { ns: 'credentials' })}</Label>
              </div>
            </RadioGroup>
          </div>
          <div className="rounded-lg border-[1.5px] border-primary">
            <div className="flex h-8 items-center justify-between px-2">
              <Label className="text-xs font-normal text-muted-foreground">
                {t('policySetting.exceptPlugins',
                  {
                    ns: 'credentials',
                    type: allowCustomToolCredentials === 'allow'
                      ? t('policySetting.disallow', { ns: 'credentials' })
                      : t('policySetting.allow', { ns: 'credentials' }),
                  })}
              </Label>
              <ToolSelector
                selectedPlugin={tools[allowCustomToolCredentials]}
                closeOnSelect={false}
                trigger={
                  <Button className="bg-primary-foreground text-primary" variant='secondary' size='sm'>
                    <CirclePlusIcon /> {t('add', { ns: 'common' })}
                  </Button>
                }
                onValueChange={handleToolChange} />
            </div>
            <div className="flex flex-col items-start gap-y-2 p-2">
              <p className="m-0 text-xs text-muted-foreground">{t('policySetting.exceptPluginCount', {
                ns: 'credentials',
                count: tools[allowCustomToolCredentials]?.length,
              })}</p>
              <div className='max-h-48 overflow-y-auto'>
                <div className='flex flex-wrap gap-2'>
                  {tools[allowCustomToolCredentials].map((tool, index) => (<div key={tool.pluginId} className="group inline-flex items-center gap-x-1 rounded-full bg-gray-100 p-1">
                    <PluginAvatar plugin={tool} />
                    <div className='flex flex-1 items-center'>
                      <div className='flex flex-1 items-center justify-between'>
                        <div className='mx-1 w-full max-w-[80px] grow truncate'>
                          <span className="system-sm">{tool.name}</span>
                        </div>
                        <span className="shrink-0 system-sm text-muted-foreground">{tool.author}</span>
                      </div>
                      <CircleXIcon onClick={() => {
                        setToolsDraft((prev) => {
                          const next = prev ?? tools
                          const data = next[allowCustomToolCredentials]
                          next[allowCustomToolCredentials] = data.filter((_, i) => i !== index)
                          return { ...next }
                        })
                      }} className="invisible h-3 w-3 shrink-0 cursor-pointer text-muted-foreground group-hover:visible" />
                    </div>
                  </div>))}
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

export default memo(ToolsCredentialPolicySetting)
