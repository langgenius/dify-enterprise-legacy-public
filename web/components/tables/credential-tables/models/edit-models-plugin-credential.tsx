'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useForm, useStore } from '@tanstack/react-form'
import { useCallback, useState } from 'react'
import { useGetCredential, useGetModelInfo, useUpdateCredential } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import { toast } from 'sonner'
import { Input } from '@/components/ui/input'
import { useGetLanguage } from '@/context/i18n'
import { Asterisk, TriangleAlert } from 'lucide-react'
import Link from 'next/link'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import ModelSelector from '../components/model-selector'
import type { GeneralModel, GetInstalledModelItem } from '@/server/api/plugin_manager'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { MODEL_TYPE_TEXT } from './add-models-plugin-credential'
import { useCredentialStore } from '../credential-store'
import Loading from '@/components/loading'
import FormFieldItem from '../components/base/form-field-item'
import { type CredentialPluginArgs, type ModelCredentialFormSchema, createUpdateCredentialPayload, getCredentialArg, getDialogErrorMessage, parseModelCredentialSchemas } from '../credential-types'

type GetInstalledModelItemExtended = GetInstalledModelItem & {
  help: {
    title: Record<string, string>
    url: Record<string, string>
  }
}
const EditModelsPluginCredential = () => {
  const showEditCredentialDialog = useCredentialStore(s => s.showEditCredentialDialog)
  const setShowEditCredentialDialog = useCredentialStore(s => s.setShowEditCredentialDialog)
  const currenCredential = useCredentialStore(s => s.credential)

  const { isLoading, data: credentialInfo } = useGetCredential(currenCredential?.id)
  const { isLoading: isGettingModelInfo, data: modelInfos } = useGetModelInfo(credentialInfo?.pluginId ?? null)
  const { mutateAsync: updateCredential } = useUpdateCredential()

  const [selectedVersion, setSelectedVersion] = useState<string>()
  const versionInfo = modelInfos?.data?.find(i => i.version === (selectedVersion ?? credentialInfo?.pluginVersion)) as GetInstalledModelItemExtended | undefined
  const language = useGetLanguage()
  const { t } = useTranslation()
  const setShowErrorDialog = useCredentialStore(state => state.setShowErrorDialog)

  const Form = useForm({
    defaultValues: {
      id: currenCredential?.id ?? '',
      pluginId: currenCredential?.pluginId ?? '',
      pluginName: currenCredential?.pluginName ?? '',
      pluginIcon: credentialInfo?.pluginIcon ?? '',
      pluginVersion: currenCredential?.pluginVersion ?? '',
      displayName: currenCredential?.displayName ?? '',
      generalModel: (credentialInfo?.generalModel ?? '') as GeneralModel | '',
      __model_type: credentialInfo?.customerModelType ?? '',
      customerModelName: credentialInfo?.customerModelName ?? '',
      pluginArgs: (credentialInfo?.pluginArgs ?? {}) as CredentialPluginArgs,
    },
    onSubmit: async ({ value }) => {
      try {
        await updateCredential(createUpdateCredentialPayload(value, CredentialType.CREDENTIAL_TYPE_MODEL))
        setSelectedVersion(undefined)
        setShowEditCredentialDialog(false)
        toast.success(t('editModelsPlugin.success', { ns: 'credentials' }))
        Form.reset()
      }
      catch (error: unknown) {
        const message = getDialogErrorMessage(error)
        if (message)
          setShowErrorDialog?.(true, message)
      }
    },
  })

  const generalModel = useStore(Form.store, s => s.values.generalModel)
  const renderCredentialFields = useCallback(() => {
    let schemas: ModelCredentialFormSchema[] = []
    if (generalModel === 'GENERAL_MODEL_CUSTOMER') {
      if (!versionInfo?.modelCredentialSchema)
        schemas = []
      else
        schemas = parseModelCredentialSchemas(versionInfo.modelCredentialSchema)
    }
    else {
      if (!versionInfo?.providerCredentialSchema)
        schemas = []
      else
        schemas = parseModelCredentialSchemas(versionInfo.providerCredentialSchema)
    }
    return schemas.map((schema, index) => {
      if (schema.show_on && schema.show_on.length !== 0) {
        return <Form.Subscribe key={`${schema.variable}_${index}`}
          selector={(s) => {
            if (!s.values.pluginArgs) return undefined
            return schema.show_on?.map((condition) => {
              if (condition.variable === '__model_type')
                return s.values.__model_type
              return getCredentialArg(s.values.pluginArgs, condition.variable)
            })
          }}
          children={(showOnValue) => {
            if (!schema.show_on?.some(condition => showOnValue?.includes(condition.value))) {
              const hasSiblingMatch = schemas.some((other, otherIdx) => {
                if (otherIdx === index || other.variable !== schema.variable) return false
                if (!other.show_on || other.show_on.length === 0) return true
                return other.show_on.some((cond) => {
                  const current = cond.variable === '__model_type'
                    ? Form.getFieldValue('__model_type')
                    : getCredentialArg(Form.getFieldValue('pluginArgs'), cond.variable)
                  return current === cond.value
                })
              })
              if (!hasSiblingMatch) {
                setTimeout(() => {
                  Form.deleteField(`pluginArgs.${schema.variable}`)
                }, 100)
              }
              return null
            }
            const fieldValue = Form.getFieldValue(`pluginArgs.${schema.variable}`)
            if (!fieldValue && schema.default) {
              setTimeout(() => {
                Form.setFieldValue(`pluginArgs.${schema.variable}`, schema.default)
              }, 130)
            }
            return <Form.Field name={`pluginArgs.${schema.variable}`}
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
        const fieldValue = Form.getFieldValue(`pluginArgs.${schema.variable}`)
        if (!fieldValue && schema.default) {
          setTimeout(() => {
            Form.setFieldValue(`pluginArgs.${schema.variable}`, schema.default)
          }, 100)
        }
        return <Form.Field key={`${schema.variable}_${index}`} name={`pluginArgs.${schema.variable}`}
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
      }
    })
  }, [generalModel, versionInfo, Form, t, language])

  function renderCommonModelFields() {
    return <Form.Subscribe selector={s => s.values.generalModel}
      children={(generalModel) => {
        if (generalModel === 'GENERAL_MODEL_GENERAL')
          return null
        return <div className='rounded border border-gray-200 bg-gray-50 p-4'>
          <div className='flex items-center justify-start gap-x-1'>
            <Label>{t('addModelsPlugin.modelType', { ns: 'credentials' })}</Label>
            <Asterisk className='h-3 w-3 text-red-500' />
          </div>
          <Form.Field name="__model_type"
            validators={{
              onChange({ value }) {
                if (!value || value === '')
                  return t('addModelsPlugin.modelTypePlaceholder', { ns: 'credentials' })
                return undefined
              },
            }}
            children={(field) => {
              return <div className='mt-2 flex flex-col gap-2'>
                <Select name={field.name} value={field.state.value}>
                  <SelectTrigger disabled>
                    <SelectValue placeholder={t('addModelsPlugin.modelTypePlaceholder', { ns: 'credentials' })} />
                  </SelectTrigger>
                  <SelectContent>
                    {(versionInfo?.supportedModelTypes as string[])?.map(type => (
                      <SelectItem key={type} value={type}>{MODEL_TYPE_TEXT[type] ?? type}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
              </div>
            }} />
          <div className='mt-4 flex items-center justify-start gap-x-1'>
            <Label className='mt-4'>{t('addModelsPlugin.modelName', { ns: 'credentials' })}</Label>
            <Asterisk className='h-3 w-3 text-red-500' />
          </div>
          <Form.Field name="customerModelName"
            validators={{
              onChange({ value }) {
                if (!value || value === '')
                  return t('addModelsPlugin.modelNamePlaceholder', { ns: 'credentials' })
                return undefined
              },
            }}
            children={(field) => {
              return <div className='mt-2 flex flex-col gap-2'>
                <Input disabled value={field.state.value as string} placeholder={t('addModelsPlugin.modelNamePlaceholder', { ns: 'credentials' })}
                  onChange={e => field.handleChange(e.target.value)} />
                {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
              </div>
            }}
          />
        </div>
      }} />
  }

  const handleOpenChange = (value: boolean) => {
    setShowEditCredentialDialog(value)
    if (!value)
      setSelectedVersion(undefined)
  }

  return <Dialog open={showEditCredentialDialog} onOpenChange={handleOpenChange}>
    <DialogContent onPointerDownOutside={(e) => {
      e.stopPropagation()
      e.preventDefault()
    }} className='w-[640px] max-w-[640px]'>
      <DialogHeader>
        <DialogTitle>{t('editModelsPlugin.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('editModelsPlugin.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      {(isLoading || isGettingModelInfo || !modelInfos?.data) && <div className='flex h-96 items-center justify-center'>
        <Loading />
      </div>}
      {!isLoading && !isGettingModelInfo && modelInfos?.data && <>
        <form onSubmit={(e) => {
          e.stopPropagation()
          e.preventDefault()
        }}>
          <div className='flex max-h-[500px] flex-col gap-4 overflow-y-auto p-1'>
            <Form.Field name='pluginId' validators={{
              onChange({ value }) {
                if (!value || value === '')
                  return t('addModelsPlugin.chooseModelPlaceholder', { ns: 'credentials' })
                return undefined
              },
            }} children={(field) => {
              return <div className='flex flex-col gap-2'>
                <div className='flex items-center justify-start gap-x-1'>
                  <Label className='font-normal' htmlFor={field.name}>{t('addModelsPlugin.chooseModel', { ns: 'credentials' })}</Label>
                  <Asterisk className='h-3 w-3 text-red-500' />
                </div>
                <ModelSelector disabled value={field.state.value as string} />
                {!field.state.meta.isValid && <p className='text-xs text-red-500'>{t('addToolsPlugin.choosePluginPlaceholder', { ns: 'credentials' })}</p>}
              </div>
            }} />
            <Form.Field name='pluginVersion'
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
                      <SelectValue placeholder={t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })} />
                    </SelectTrigger>
                    <SelectContent>
                      {modelInfos?.data?.map(info => <SelectItem key={info.version} value={info.version!}>{info.version}</SelectItem>)}
                    </SelectContent>
                  </Select>
                  {!isGettingModelInfo && !versionInfo && <div className='flex items-start'><TriangleAlert className='mr-1 h-4 w-4 shrink-0 text-orange-400' /> <span className='text-sm'>{t('editModelsPlugin.pluginVersionNotFound', { ns: 'credentials' })}</span></div>}
                  {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
                </div>
              }} />
            <Separator />
            <Form.Field name='generalModel'
              validators={{
                onChange({ value }) {
                  if (value !== 'GENERAL_MODEL_GENERAL' && value !== 'GENERAL_MODEL_CUSTOMER')
                    return t('addModelsPlugin.isCommonModelPlaceholder', { ns: 'credentials' })
                  return undefined
                },
              }}
              children={(field) => {
                return <div className='flex flex-col gap-2'>
                  <Label className='font-normal' htmlFor={field.name}>{t('addModelsPlugin.isCommonModel', { ns: 'credentials' })}</Label>
                  <RadioGroup disabled className='flex items-center gap-x-2' id={field.name}
                    value={field.state.value} onValueChange={v => field.handleChange(v as GeneralModel)}>
                    <RadioGroupItem value='GENERAL_MODEL_GENERAL' id='yes' />
                    <Label htmlFor='yes'>{t('yes', { ns: 'common' })}</Label>
                    <RadioGroupItem value='GENERAL_MODEL_CUSTOMER' id='no' />
                    <Label htmlFor='no'>{t('no', { ns: 'common' })}</Label>
                  </RadioGroup>
                  {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
                </div>
              }} />
            {renderCommonModelFields()}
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
          </div>
        </form>
        <DialogFooter className='flex w-full sm:justify-between'>
          <Form.Subscribe selector={s => [s.canSubmit, s.isSubmitting]} children={([canSubmit, isSubmitting]) => {
            return <div className='flex w-full items-center justify-between'>
              <div>
                {
                  versionInfo?.help?.title && versionInfo.help.url && (
                    <a href={versionInfo.help.url[language] || versionInfo.help.url.en_US} target='_blank' className='text-xs text-primary hover:underline'>
                      {versionInfo.help.title[language] || versionInfo.help.title.en_US}
                    </a>
                  )
                }
              </div>
              <div className='flex items-center gap-2'>
                <DialogClose asChild>
                  <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
                </DialogClose>
                <Button disabled={!canSubmit || !versionInfo || isSubmitting} loading={isSubmitting} type='button' onClick={async () => {
                  await Form.validateAllFields('change')
                  Form.handleSubmit()
                }}>{t('save', { ns: 'common' })}</Button>
              </div>
            </div>
          }}></Form.Subscribe>
        </DialogFooter>
      </>}
    </DialogContent>
  </Dialog>
}
export default EditModelsPluginCredential
