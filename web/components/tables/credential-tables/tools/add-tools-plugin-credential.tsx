'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useForm } from '@tanstack/react-form'
import { useCallback, useState } from 'react'
import { useCreateCredential, useGetToolInfo } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import type { CreateCredentialReply, GetInstalledToolItem } from '@/server/api/plugin_manager'
import { Input } from '@/components/ui/input'
import { useGetLanguage } from '@/context/i18n'
import ToolSelector from '../components/tool-selector'
import { Asterisk } from 'lucide-react'
import Link from 'next/link'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import FormFieldItem from '../components/base/form-field-item'
import { useCredentialStore } from '../credential-store'
import { type CredentialPluginArgs, createCredentialPayload, getCredentialArg, getDialogErrorMessage, parseToolCredentialSchemas } from '../credential-types'

type AddToolsCredentialProps = {
  onAddSuccess: (v: CreateCredentialReply) => void
}

function AddToolsCredential(props: AddToolsCredentialProps) {
  const setShowAddCredentialDialog = useCredentialStore(s => s.setShowAddCredentialDialog)
  const showAddCredentialDialog = useCredentialStore(s => s.showAddCredentialDialog)
  const addCredentialDefaultValues = useCredentialStore(s => s.addCredentialDefaultValues)
  const setAddCredentialDefaultValues = useCredentialStore(s => s.setAddCredentialDefaultValues)

  const { mutateAsync: createCredential } = useCreateCredential()
  const [pluginId, setPluginId] = useState<string | null>(addCredentialDefaultValues?.pluginId || null)
  const { data: toolInfos } = useGetToolInfo(pluginId)
  const [versionInfo, setVersionInfo] = useState<GetInstalledToolItem | null>(null)
  const language = useGetLanguage()
  const { t } = useTranslation()
  const setShowErrorDialog = useCredentialStore(state => state.setShowErrorDialog)

  const Form = useForm({
    defaultValues: {
      pluginId: addCredentialDefaultValues?.pluginId || '',
      pluginName: addCredentialDefaultValues?.pluginName || '',
      pluginIcon: addCredentialDefaultValues?.pluginIcon || '',
      pluginVersion: '',
      displayName: '',
      pluginArgs: {} as CredentialPluginArgs,
    },
    onSubmit: async ({ value }) => {
      try {
        const ret = await createCredential({
          ...createCredentialPayload(value, CredentialType.CREDENTIAL_TYPE_PLUGIN),
        })
        setShowAddCredentialDialog?.(false)
        setAddCredentialDefaultValues?.(undefined)
        Form.reset()
        props?.onAddSuccess(ret)
      }
      catch (error: unknown) {
        const message = getDialogErrorMessage(error)
        if (message)
          setShowErrorDialog?.(true, message)
      }
    },
  })
  const handleOpenChange = useCallback((open: boolean) => {
    setShowAddCredentialDialog?.(open)
    if (!open) {
      Form.reset()
      setPluginId(null)
      setVersionInfo(null)
      setAddCredentialDefaultValues?.(undefined)
    }
  }, [Form, setAddCredentialDefaultValues, setShowAddCredentialDialog])

  const renderCredentialFields = useCallback(() => {
    const schemas = parseToolCredentialSchemas(versionInfo?.credentialsSchema)
    if (schemas.length === 0)
      return null
    return schemas.map((schema) => {
      if (schema.show_on && schema.show_on.length !== 0) {
        return <Form.Subscribe key={schema.name}
          selector={(s) => {
            if (!s.values.pluginArgs) return undefined
            return schema.show_on?.map((condition) => {
              return getCredentialArg(s.values.pluginArgs, condition.variable)
            })
          }}
          children={(showOnValue) => {
            if (!schema.show_on?.some(condition => showOnValue?.includes(condition.value))) {
              Form.deleteField(`pluginArgs.${schema.name}`)
              return null
            }
            return <Form.Field name={`pluginArgs.${schema.name}`}
              validators={{
                onChange: ({ value }) => {
                  if (schema.required && (!value || value === ''))
                    return t('required', { ns: 'common' })
                  return undefined
                },
              }}
              children={(formField) => {
                return <div className='flex flex-col gap-2'>
                  <div className='flex items-center justify-start gap-x-1'>
                    <Label className='font-normal' htmlFor={formField.name}>{schema.label[language] || schema.label.en_US}</Label>
                    {schema.required && <Asterisk className='h-3 w-3 text-red-500' />}
                  </div>
                  <FormFieldItem name={formField.name}
                    value={formField.state.value as string}
                    type={schema.type}
                    placeholder={schema.placeholder}
                    options={schema.options}
                    onValueChange={v => formField.handleChange(v)} />
                  {!formField.state.meta.isValid && <p className='text-xs text-red-500'>{formField.state.meta.errors?.join(',')}</p>}
                  {schema.url && <Link href={schema.url} className='text-xs text-muted-foreground'>{schema.help?.[language] || schema.help?.en_US}</Link>}
                </div>
              }} />
          }} />
      }
      else {
        return <Form.Field key={schema.name} name={`pluginArgs.${schema.name}`}
          validators={{
            onChange: ({ value }) => {
              if (schema.required && (!value || value === ''))
                return t('required', { ns: 'common' })
              return undefined
            },
          }}
          children={(formField) => {
            return <div className='flex flex-col gap-2'>
              <div className='flex items-center justify-start gap-x-1'>
                <Label className='font-normal' htmlFor={formField.name}>{schema.label[language] || schema.label.en_US}</Label>
                {schema.required && <Asterisk className='h-3 w-3 text-red-500' />}
              </div>
              <FormFieldItem name={formField.name}
                value={formField.state.value as string}
                type={schema.type}
                placeholder={schema.placeholder}
                options={schema.options}
                onValueChange={v => formField.handleChange(v)} />
              {!formField.state.meta.isValid && <p className='text-xs text-red-500'>{formField.state.meta.errors?.join(',')}</p>}
              {schema.url && <Link href={schema.url} className='text-xs text-primary'>{(schema.help?.[language] || schema.help?.en_US) ?? t('help', { ns: 'common' })}</Link>}
            </div>
          }} />
      }
    })
  }, [Form, language, t, versionInfo])

  return <Dialog open={showAddCredentialDialog} onOpenChange={handleOpenChange}>
    <DialogTrigger asChild>
      <Button>{t('addToolsPlugin.title', { ns: 'credentials' })}</Button>
    </DialogTrigger>
    <DialogContent onPointerDownOutside={(e) => {
      e.stopPropagation()
      e.preventDefault()
    }} className='w-[640px] max-w-[640px]'>
      <DialogHeader>
        <DialogTitle>{t('addToolsPlugin.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('addToolsPlugin.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      <form onSubmit={(e) => {
        e.stopPropagation()
        e.preventDefault()
      }}>
        <div className='flex flex-col gap-4'>
          <Form.Field name='pluginId' validators={{
            onChange({ value }) {
              if (!value || value === '')
                return t('addToolsPlugin.choosePluginPlaceholder', { ns: 'credentials' })
              return undefined
            },
          }} children={(field) => {
            return <div className='flex flex-col gap-2'>
              <div className='flex items-center justify-start gap-x-1'>
                <Label className='font-normal' htmlFor={field.name}>{t('addToolsPlugin.choosePlugin', { ns: 'credentials' })}</Label>
                <Asterisk className='h-3 w-3 text-red-500' />
              </div>
              <ToolSelector
                footer={<Link href='/dashboard/plugin-manage' className='px-2 py-1 text-center text-xs text-primary' onClick={() => {
                  handleOpenChange(false)
                }}>{t('installInPluginManager', { ns: 'credentials' })}</Link>}
                disabled={!!addCredentialDefaultValues?.pluginId}
                value={field.state.value as string}
                onValueChange={(v, p) => {
                  setPluginId(v)
                  field.handleChange(v)
                  setVersionInfo(null)
                  Form.setFieldValue('pluginName', p.name!)
                  Form.setFieldValue('pluginIcon', p.icon!)
                  Form.resetField('pluginVersion')
                  Form.resetField('displayName')
                }} />
              {!field.state.meta.isValid && <p className='text-xs text-red-500'>{t('addToolsPlugin.choosePluginPlaceholder', { ns: 'credentials' })}</p>}
            </div>
          }} />
          <Form.Subscribe selector={s => s.values.pluginId} children={(pluginId) => {
            if (!pluginId) return null
            return <Form.Field name='pluginVersion'
              validators={{
                onChange({ value }) {
                  if (!value || value === '')
                    return t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })
                  const info = toolInfos?.data?.find(i => i.version === value)
                  if (!info || parseToolCredentialSchemas(info.credentialsSchema).length === 0)
                    return t('addToolsPlugin.noCredentialFields', { ns: 'credentials' })
                  return undefined
                },
              }}
              children={(field) => {
                return <div className='flex flex-col gap-2'>
                  <div className='flex items-center justify-start gap-x-1'>
                    <Label className='font-normal' htmlFor={field.name}>{t('addToolsPlugin.chooseVersion', { ns: 'credentials' })}</Label>
                    <Asterisk className='h-3 w-3 text-red-500' />
                  </div>
                  <Select name={field.name} value={field.state.value} onValueChange={(v) => {
                    field.handleChange(v)
                    const info = toolInfos?.data?.find(i => i.version === v)
                    setVersionInfo(info || null)
                  }}>
                    <SelectTrigger className='w-full'>
                      <SelectValue placeholder={t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })} />
                    </SelectTrigger>
                    <SelectContent>
                      {toolInfos?.data?.map(info => <SelectItem key={info.version} value={info.version!}>{info.version}</SelectItem>)}
                    </SelectContent>
                  </Select>
                  {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
                </div>
              }} />
          }} />
          <Form.Subscribe selector={s => s.values.pluginVersion} children={(version) => {
            if (!version) return null
            const info = toolInfos?.data?.find(i => i.version === version)
            if (!info || !info.credentialsSchema) return null
            return <>
              <Separator />
              <Form.Field name='displayName'
                validators={{
                  onChange({ value }) {
                    if (!value || value === '')
                      return t('addToolsPlugin.credentialNamePlaceholder', { ns: 'credentials' })
                    return undefined
                  },
                }}
                children={(field) => {
                  return <div className='flex flex-col gap-2'>
                    <div className='flex items-center justify-start gap-x-1'>
                      <Label className='font-normal' htmlFor={field.name}>{t('addToolsPlugin.credentialName', { ns: 'credentials' })}</Label>
                      <Asterisk className='h-3 w-3 text-red-500' />
                    </div>
                    <Input autoComplete='off' value={field.state.value as string} placeholder={t('addToolsPlugin.credentialNamePlaceholder', { ns: 'credentials' })} onChange={e => field.handleChange(e.target.value)} />
                    {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
                  </div>
                }} />
              {renderCredentialFields()}
            </>
          }}></Form.Subscribe>

          <Form.Subscribe selector={s => [s.canSubmit, s.isSubmitting]} children={([canSubmit, isSubmitting]) => {
            return <div className='flex items-center justify-end gap-2'>
              <DialogClose asChild>
                <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
              </DialogClose>
              <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type='button' onClick={async () => {
                await Form.validateAllFields('change')
                Form.handleSubmit()
              }}>{t('save', { ns: 'common' })}</Button>
            </div>
          }}></Form.Subscribe>
        </div>
      </form>
    </DialogContent>
  </Dialog>
}

type DistributeCredentialAfterCreateProps = {
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}
function DistributeCredentialAfterCreate(props: DistributeCredentialAfterCreateProps) {
  const { t } = useTranslation()
  return <Dialog open onOpenChange={props.onOpenChange}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('addToolsPlugin.distributeCredential.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('addToolsPlugin.distributeCredential.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      <p>{t('addToolsPlugin.distributeCredential.content', { ns: 'credentials' })}</p>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('addToolsPlugin.distributeCredential.cancel', { ns: 'credentials' })}</Button>
        </DialogClose>
        <Button type='button' onClick={() => {
          props.onConfirm()
          props.onOpenChange(false)
        }
        }>{t('addToolsPlugin.distributeCredential.confirm', { ns: 'credentials' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

const AddToolsPluginCredential = () => {
  const [openDistribute, setOpenDistribute] = useState(false)
  const showAddCredentialDialog = useCredentialStore(s => s.showAddCredentialDialog)
  const setCredential = useCredentialStore(s => s.setCredential)
  const setShowDistributeCredentialDialog = useCredentialStore(s => s.setShowDistributeCredentialDialog)

  const handleAddSuccess = useCallback((v: CreateCredentialReply) => {
    setCredential({
      ...v,
      usedWorkspaces: [],
      allocateWorkspaces: [],
      createdAt: undefined,
      updatedAt: undefined,
      isAllTenant: false,
    })
    setOpenDistribute(true)
  }, [setCredential])

  const handleConfirmDistributeNow = useCallback(() => {
    setShowDistributeCredentialDialog(true)
  }, [setShowDistributeCredentialDialog])
  return <>
    <AddToolsCredential key={showAddCredentialDialog ? 'open' : 'closed'} onAddSuccess={handleAddSuccess} />
    {openDistribute && <DistributeCredentialAfterCreate onOpenChange={setOpenDistribute} onConfirm={handleConfirmDistributeNow} />}
  </>
}
export default AddToolsPluginCredential
