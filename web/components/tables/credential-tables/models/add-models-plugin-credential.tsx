'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useForm, useStore } from '@tanstack/react-form'
import { useCallback, useState } from 'react'
import { useCreateCredential, useGetModelInfo } from '@/services/credentials'
import { CredentialType } from '@/types/credential'
import { Input } from '@/components/ui/input'
import { useGetLanguage } from '@/context/i18n'
import { Asterisk } from 'lucide-react'
import Link from 'next/link'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import ModelSelector from '../components/model-selector'
import type { CreateCredentialReply, GeneralModel, GetInstalledModelItem } from '@/server/api/plugin_manager'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import FormFieldItem from '../components/base/form-field-item'
import { PredictiveInput } from '@/components/base/predictive-input'
import { useCredentialStore } from '../credential-store'
import { type CredentialPluginArgs, type ModelCredentialFormSchema, createCredentialPayload, getCredentialArg, getDialogErrorMessage, parseModelCredentialSchemas } from '../credential-types'

export enum ModelTypeEnum {
  textGeneration = 'llm',
  textEmbedding = 'text-embedding',
  rerank = 'reranking',
  speech2text = 'speech2text',
  moderation = 'moderation',
  tts = 'tts',
  text2Image = 'text2img',
}

export const MODEL_TYPE_TEXT: Record<string, string> = {
  [ModelTypeEnum.textGeneration]: 'LLM',
  [ModelTypeEnum.textEmbedding]: 'Text Embedding',
  [ModelTypeEnum.rerank]: 'Rerank',
  [ModelTypeEnum.speech2text]: 'Speech to text',
  [ModelTypeEnum.moderation]: 'Moderation',
  [ModelTypeEnum.tts]: 'TTS',
  [ModelTypeEnum.text2Image]: 'Text to Image',
}

type AddToolsCredentialProps = {
  onAddSuccess: (v: CreateCredentialReply) => void
}

type GetInstalledModelItemExtended = GetInstalledModelItem & {
  help: {
    title: Record<string, string>
    url: Record<string, string>
  }
}

function AddModelsCredential(props: AddToolsCredentialProps) {
  const setShowAddCredentialDialog = useCredentialStore(s => s.setShowAddCredentialDialog)
  const showAddCredentialDialog = useCredentialStore(s => s.showAddCredentialDialog)
  const addCredentialDefaultValues = useCredentialStore(s => s.addCredentialDefaultValues)
  const setAddCredentialDefaultValues = useCredentialStore(s => s.setAddCredentialDefaultValues)

  const { mutateAsync: createCredential } = useCreateCredential()
  const [pluginId, setPluginId] = useState<string | null>(addCredentialDefaultValues?.pluginId || null)
  const { data: modelInfos } = useGetModelInfo(pluginId)
  const [versionInfo, setVersionInfo] = useState<GetInstalledModelItemExtended | null>(null)
  const language = useGetLanguage()
  const { t } = useTranslation()
  const setShowErrorDialog = useCredentialStore(s => s.setShowErrorDialog)

  const Form = useForm({
    defaultValues: {
      pluginId: addCredentialDefaultValues?.pluginId || '',
      pluginName: addCredentialDefaultValues?.pluginName || '',
      pluginIcon: addCredentialDefaultValues?.pluginIcon || '',
      pluginVersion: '',
      displayName: '',
      generalModel: 'GENERAL_MODEL_GENERAL' as GeneralModel | '',
      __model_type: '',
      customerModelName: '',
      pluginArgs: {} as CredentialPluginArgs,
    },
    onSubmit: async ({ value }) => {
      try {
        const ret = await createCredential({
          ...createCredentialPayload(value, CredentialType.CREDENTIAL_TYPE_MODEL),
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
        else
          console.error(error)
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

  const models = versionInfo?.models as {
    deprecated: boolean,
    model: string
  }[] | null
  const availableModelsName = models?.filter(model => !model.deprecated && model.model !== '').map(model => model.model) ?? []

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
                  {schema.url && <Link href={schema.url} className='text-xs text-muted-foreground'>{schema.help?.[language] || schema.help?.en_US}</Link>}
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
              {schema.url && <Link href={schema.url} className='text-xs text-muted-foreground'>{schema.help?.[language] || schema.help?.en_US}</Link>}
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
                if (!value)
                  return t('addModelsPlugin.modelTypePlaceholder', { ns: 'credentials' })
                return undefined
              },
            }}
            children={(field) => {
              return <div className='mt-2 flex flex-col gap-2'>
                <Select name={field.name} value={field.state.value} onValueChange={(v) => {
                  field.handleChange(v as ModelTypeEnum)
                  Form.resetField('customerModelName')
                }}>
                  <SelectTrigger className='w-full'>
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
                <PredictiveInput
                  value={field.state.value as string}
                  options={availableModelsName}
                  placeholder={t('addModelsPlugin.modelNamePlaceholder', { ns: 'credentials' })}
                  onChange={v => field.handleChange(v)} />
                {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
              </div>
            }}
          />
        </div>
      }
      } />
  }

  return <Dialog open={showAddCredentialDialog} onOpenChange={handleOpenChange}>
    <DialogTrigger asChild>
      <Button>{t('addToolsPlugin.title', { ns: 'credentials' })}</Button>
    </DialogTrigger>
    <DialogContent onPointerDownOutside={(e) => {
      e.stopPropagation()
      e.preventDefault()
    }} className='w-[640px] max-w-[640px]' >
      <DialogHeader>
        <DialogTitle>{t('addToolsPlugin.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('addToolsPlugin.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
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
              <ModelSelector
                footer={<Link href='/dashboard/plugin-manage' className='px-2 py-1 text-center text-xs text-primary' onClick={() => {
                  setShowAddCredentialDialog?.(false)
                }}>{t('installInPluginManager', { ns: 'credentials' })}</Link>}
                disabled={!!addCredentialDefaultValues?.pluginId}
                value={field.state.value as string}
                onValueChange={(v, p) => {
                  setPluginId(v)
                  field.handleChange(v)
                  setVersionInfo(null)
                  Form.setFieldValue('pluginName', p.name!)
                  Form.setFieldValue('pluginIcon', p.icon!)
                  Form.setFieldValue('pluginVersion', '')
                  Form.setFieldValue('displayName', '')
                }} />
              {!field.state.meta.isValid && <p className='text-xs text-red-500'>{t('addToolsPlugin.choosePluginPlaceholder', { ns: 'credentials' })}</p>}
            </div>
          }} />
          <Form.Subscribe selector={s => s.values.pluginId} children={(pluginId) => {
            if (!pluginId || pluginId === '')
              return null
            return <Form.Field name='pluginVersion'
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
                    const info = modelInfos?.data?.find(i => i.version === v) as GetInstalledModelItemExtended
                    setVersionInfo(info || null)
                    Form.setFieldValue('generalModel', info?.providerCredentialSchema !== null ? 'GENERAL_MODEL_GENERAL' as GeneralModel : 'GENERAL_MODEL_CUSTOMER' as GeneralModel)
                  }}>
                    <SelectTrigger className='w-full'>
                      <SelectValue placeholder={t('addToolsPlugin.chooseVersionPlaceholder', { ns: 'credentials' })} />
                    </SelectTrigger>
                    <SelectContent>
                      {modelInfos?.data?.map(info => <SelectItem key={info.version} value={info.version!}>{info.version}</SelectItem>)}
                    </SelectContent>
                  </Select>
                  {!field.state.meta.isValid && <p className='text-xs text-red-500'>{field.state.meta.errors?.join(',')}</p>}
                </div>
              }} />
          }} />
          <Form.Subscribe selector={s => s.values.pluginVersion} children={(version) => {
            if (!version || version === '') return null
            const info = modelInfos?.data?.find(i => i.version === version)
            if (!info) return null
            return <>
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
                    <RadioGroup disabled={info?.modelCredentialSchema === null || info?.providerCredentialSchema === null}
                      className='flex items-center gap-x-2' id={field.name}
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
            </>
          }}></Form.Subscribe>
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
              <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type='button' onClick={async () => {
                await Form.validateAllFields('change')
                Form.handleSubmit()
              }}>{t('save', { ns: 'common' })}</Button>
            </div>
          </div>
        }}></Form.Subscribe>
      </DialogFooter>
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
        <DialogTitle>{t('addModelsPlugin.distributeCredential.title', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('addModelsPlugin.distributeCredential.description', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      <p>{t('addModelsPlugin.distributeCredential.content', { ns: 'credentials' })}</p>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('addModelsPlugin.distributeCredential.cancel', { ns: 'credentials' })}</Button>
        </DialogClose>
        <Button type='button' onClick={() => {
          props.onConfirm()
          props.onOpenChange(false)
        }
        }>{t('addModelsPlugin.distributeCredential.confirm', { ns: 'credentials' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

const AddModelsPluginCredential = () => {
  const [openDistribute, setOpenDistribute] = useState(false)
  const showAddCredentialDialog = useCredentialStore(s => s.showAddCredentialDialog)
  const setCredential = useCredentialStore(s => s.setCredential)
  const setShowDistributeCredentialDialog = useCredentialStore(s => s.setShowDistributeCredentialDialog)

  const handleAddSuccess = useCallback((v: CreateCredentialReply) => {
    setCredential({
      ...v,
      usedWorkspaces: [],
      allocateWorkspaces: [],
      isAllTenant: false,
      createdAt: undefined,
      updatedAt: undefined,
    })
    setOpenDistribute(true)
  }, [setCredential])

  const handleConfirmDistributeNow = useCallback(() => {
    setShowDistributeCredentialDialog(true)
  }, [setShowDistributeCredentialDialog])
  return <>
    <AddModelsCredential key={showAddCredentialDialog ? 'open' : 'closed'} onAddSuccess={handleAddSuccess} />
    {openDistribute && <DistributeCredentialAfterCreate onOpenChange={setOpenDistribute} onConfirm={handleConfirmDistributeNow} />}
  </>
}

export default AddModelsPluginCredential
