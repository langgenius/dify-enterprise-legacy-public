'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useForm } from '@tanstack/react-form'
import { useCallback, useState } from 'react'
import { useGetCredential, useGetToolInfo, useUpdateCredential } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import { toast } from 'sonner'
import { Input } from '@/components/ui/input'
import { useGetLanguage } from '@/context/i18n'
import ToolSelector from '../components/tool-selector'
import { Asterisk, TriangleAlert } from 'lucide-react'
import Link from 'next/link'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import Loading from '@/components/loading'
import { useCredentialStore } from '../credential-store'
import FormFieldItem from '../components/base/form-field-item'
import { type CredentialPluginArgs, createUpdateCredentialPayload, getCredentialArg, getDialogErrorMessage, parseToolCredentialSchemas } from '../credential-types'

const EditToolsPluginCredential = () => {
  const currentCredential = useCredentialStore(s => s.credential)
  const showDetailDialog = useCredentialStore(s => s.showEditCredentialDialog)
  const setShowDetailDialog = useCredentialStore(s => s.setShowEditCredentialDialog)
  const { isLoading: isGettingCredentialInfo, data: credentialInfo } = useGetCredential(currentCredential?.id)
  const { isLoading: isGettingToolInfo, data: toolInfos } = useGetToolInfo(credentialInfo?.pluginId ?? null)
  const { mutateAsync: updateCredential } = useUpdateCredential()
  const [selectedVersion, setSelectedVersion] = useState<string>()
  const versionInfo = toolInfos?.data?.find(i => i.version === (selectedVersion ?? credentialInfo?.pluginVersion))
  const language = useGetLanguage()
  const { t } = useTranslation()
  const setShowErrorDialog = useCredentialStore(state => state.setShowErrorDialog)

  const Form = useForm({
    defaultValues: {
      id: currentCredential?.id ?? '',
      pluginId: currentCredential?.pluginId ?? '',
      pluginName: currentCredential?.pluginName ?? '',
      pluginIcon: credentialInfo?.pluginIcon ?? '',
      pluginVersion: currentCredential?.pluginVersion ?? '',
      displayName: currentCredential?.displayName ?? '',
      pluginArgs: (credentialInfo?.pluginArgs ?? {}) as CredentialPluginArgs,
    },
    onSubmit: async ({ value }) => {
      try {
        await updateCredential(createUpdateCredentialPayload(value, CredentialType.CREDENTIAL_TYPE_PLUGIN))
        setSelectedVersion(undefined)
        setShowDetailDialog(false)
        toast.success(t('addToolsPlugin.success', { ns: 'credentials' }))
        Form.reset()
      }
      catch (error: unknown) {
        const message = getDialogErrorMessage(error)
        if (message)
          setShowErrorDialog?.(true, message)
      }
    },
  })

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
                  {schema.url && <Link href={schema.url} className='text-xs text-primary'>{schema.help?.[language] || schema.help?.en_US}</Link>}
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

  const handleOpenChange = (value: boolean) => {
    setShowDetailDialog(value)
    if (!value)
      setSelectedVersion(undefined)
  }

  return <Dialog open={showDetailDialog} onOpenChange={handleOpenChange}>
    <DialogContent onPointerDownOutside={(e) => {
      e.stopPropagation()
      e.preventDefault()
    }} className='w-[640px] max-w-[640px]'>
      <DialogHeader>
        <DialogTitle>{t('editToolsPlugin.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('editToolsPlugin.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      {(isGettingCredentialInfo || isGettingToolInfo || !toolInfos?.data) && <div className='flex h-96 items-center justify-center py-4'>
        <Loading />
      </div>}
      {!isGettingCredentialInfo && !isGettingToolInfo && toolInfos?.data && <form onSubmit={(e) => {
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
              <ToolSelector disabled value={field.state.value as string} />
              {!field.state.meta.isValid && <p className='text-xs text-red-500'>{t('addToolsPlugin.choosePluginPlaceholder', { ns: 'credentials' })}</p>}
            </div>
          }} />
          <Form.Field
            name='pluginVersion'
            validators={{
              onChange({ value }) {
                if (!value || value === '')
                  return t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })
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
                  setSelectedVersion(v)
                }}>
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder={t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })}>
                      {field.state.value ?? null}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    {toolInfos?.data?.map(info => <SelectItem key={info.version} value={info.version!}>{info.version}</SelectItem>)}
                  </SelectContent>
                </Select>
                {!isGettingToolInfo && !versionInfo && <div className='flex items-start'><TriangleAlert className='mr-1 h-4 w-4 shrink-0 text-orange-400' /> <span className='text-sm'>{t('editToolsPlugin.pluginVersionNotFound', { ns: 'credentials' })}</span></div>}
                {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
              </div>
            }} />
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
          <Form.Subscribe selector={s => [s.canSubmit, s.isSubmitting]} children={([canSubmit, isSubmitting]) => {
            return <div className='flex items-center justify-end gap-2'>
              <DialogClose asChild>
                <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
              </DialogClose>
              <Button disabled={!canSubmit || !versionInfo || isSubmitting} loading={isSubmitting} type='button' onClick={async () => {
                await Form.validateAllFields('change')
                Form.handleSubmit()
              }}>{t('save', { ns: 'common' })}</Button>
            </div>
          }}></Form.Subscribe>
        </div>
      </form>}
    </DialogContent>
  </Dialog>
}
export default EditToolsPluginCredential
