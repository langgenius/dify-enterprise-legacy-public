'use client'

import { useTranslation } from 'react-i18next'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { COMPRESSION_OPTIONS, PROTOCOL_LABELS, PROTOCOL_OPTIONS } from './types'
import { Field, FieldContent, FieldError } from '@/components/ui/field'
import Input from '@/components/base/form/components/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import type { Protocol } from '@/server/api/enterprise'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { ChevronDown, PlusIcon, Trash2Icon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { ReactFormExtendedApi } from '@tanstack/react-form'
import type { EndpointFormValues } from './types'
import { endpointUsesTls } from './scheme'

type EndpointFormProps = {
  form: ReactFormExtendedApi<EndpointFormValues, any, any, any, any, any, any, any, any, any, any, any>
}

const EndpointForm = ({ form }: EndpointFormProps) => {
  const { t } = useTranslation()
  return (
    <div className='flex flex-col gap-6'>
      <form.Field
        name='endpoint'
        children={(field) => {
          const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
          return (
            <Field data-invalid={isInvalid}>
              <FieldContent>
                <label className='flex items-center gap-1 text-sm font-medium'>
                  {t('parameterConfig.endpoint', { ns: 'otel' })}
                  <span className='text-destructive'>*</span>
                </label>
                <Input
                  value={field.state.value as string}
                  onChange={e => field.handleChange(e.target.value)}
                  placeholder='https://otel-collector:4318'
                  className='w-full'
                />
                <p className='text-xs text-muted-foreground'>
                  {t('parameterConfig.endpointHint', { ns: 'otel' })}
                </p>
                {isInvalid && <FieldError errors={field.state.meta.errors} />}
              </FieldContent>
            </Field>
          )
        }}
      />

      <form.Field
        name='protocol'
        children={(field) => {
          return (
            <Field>
              <FieldContent>
                <label
                  className='flex items-center gap-1 text-sm font-medium'
                  title={t('parameterConfig.protocolTooltip', { ns: 'otel' })}
                >
                  {t('parameterConfig.transportProtocol', { ns: 'otel' })}
                </label>
                <Select
                  value={field.state.value}
                  onValueChange={v => field.handleChange(v as Protocol)}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue>
                      {field.state.value ? PROTOCOL_LABELS[field.state.value as Protocol] : ''}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    {PROTOCOL_OPTIONS.map(p => (
                      <SelectItem key={p} value={p}>{PROTOCOL_LABELS[p]}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FieldContent>
            </Field>
          )
        }}
      />
      <form.Subscribe
        selector={(state): boolean => endpointUsesTls(state.values.endpoint as string)}
        children={(tlsEnabled) => {
          if (!tlsEnabled)
            return null
          return <>
            <form.Field name='tlsInsecureSkipVerify'
              listeners={{
                onChange: () => {
                  form.validateField('tlsCaPem', 'change')
                },
              }}
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <div className='flex items-start justify-between'>
                      <div className='flex flex-col gap-1'>
                        <Label>{t('parameterConfig.tlsSkipVerify', { ns: 'otel' })}</Label>
                        <span className='text-xs text-muted-foreground'>
                          {t('parameterConfig.tlsSkipVerifyHint', { ns: 'otel' })}
                        </span>
                      </div>
                      <Switch checked={field.state.value as boolean} onCheckedChange={v => field.handleChange(v)} />
                    </div>
                  </FieldContent>
                </Field>
              }} />
            <form.Subscribe selector={(state): boolean => state.values.tlsInsecureSkipVerify}
              children={(tlsInsecureSkipVerify) => {
                return <form.Field name='tlsCaPem' children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <label className='text-sm font-medium'>
                        {t('parameterConfig.tlsCaPem', { ns: 'otel' })}
                        {!tlsInsecureSkipVerify && <span className='text-destructive'>*</span>}
                      </label>
                      <Textarea
                        value={field.state.value as string}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder={t('parameterConfig.tlsCaPemPlaceholder', { ns: 'otel' })}
                        className='max-h-32 min-h-20 overflow-y-auto font-mono text-xs'
                        rows={4}
                      />
                      {isInvalid && <FieldError errors={field.state.meta.errors} />}
                    </FieldContent>
                  </Field>
                }} />
              }}
            />
            <div className='rounded-lg border'>
              <Collapsible defaultOpen={false} className='group/mtls'>
                <CollapsibleTrigger className='flex w-full items-center justify-between p-4'>
                  <p className='text-sm font-medium'>
                    {t('parameterConfig.mtls', { ns: 'otel' })}
                  </p>
                  <ChevronDown className='size-4 shrink-0 transition-transform group-data-[state=open]/mtls:rotate-180' />
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <div className='flex flex-col gap-6 border-t px-4 pt-4 pb-4'>
                    <form.Field name='tlsClientKeyPem' children={(field) => {
                      const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                      return <Field data-invalid={isInvalid}>
                        <FieldContent>
                          <Label>
                            {t('parameterConfig.tlsClientKeyPem', { ns: 'otel' })}
                          </Label>
                          <Textarea
                            value={field.state.value as string}
                            onChange={e => field.handleChange(e.target.value)}
                            placeholder={t('parameterConfig.tlsClientKeyPlaceholder', { ns: 'otel' })}
                            className='max-h-32 min-h-20 overflow-y-auto font-mono text-xs'
                            rows={4}
                          />
                        </FieldContent>
                      </Field>
                    }} />
                    <form.Field name='tlsClientCertPem' children={(field) => {
                      const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                      return <Field data-invalid={isInvalid}>
                        <FieldContent>
                          <Label>
                            {t('parameterConfig.tlsClientCertPem', { ns: 'otel' })}
                          </Label>
                          <Textarea
                            value={field.state.value as string}
                            onChange={e => field.handleChange(e.target.value)}
                            placeholder={t('parameterConfig.tlsClientCertPlaceholder', { ns: 'otel' })}
                            className='max-h-32 min-h-20 overflow-y-auto font-mono text-xs'
                            rows={4}
                          />
                        </FieldContent>
                      </Field>
                    }} />
                  </div>
                </CollapsibleContent>
              </Collapsible>
            </div>
          </>
        }}
      />
      <div className='border-t'></div>
      <div className='rounded-lg border'>
        <Collapsible defaultOpen={false} className='group/collapsible'>
          <CollapsibleTrigger className='flex w-full items-center justify-between p-4 text-left hover:bg-muted/50'>
            <span className='text-sm font-medium'>
              {t('parameterConfig.advancedOptions', { ns: 'otel' })}
            </span>
            <ChevronDown className='size-4 shrink-0 transition-transform group-data-[state=open]/collapsible:rotate-180' />
          </CollapsibleTrigger>
          <CollapsibleContent>
            <div className='flex flex-col gap-6 border-t px-4 pt-4 pb-4'>
              <form.Field name='headers' mode='array' children={(headersField) => {
                const values = headersField.state.value as Array<{
                  key: string,
                  value: string
                }>
                return <>
                  <Label>{t('parameterConfig.headers', { ns: 'otel' })}</Label>
                  {
                    values.map((_, i) => {
                      return <div className='flex items-center gap-x-4' key={`headers_${i}`}>
                        <div className='flex-1'>
                          <form.Field name={`headers[${i}].key`} children={(field) => {
                            return <Input className='w-full' value={field.state.value as string} onChange={e => field.handleChange(e.target.value)} />
                          }} />
                        </div>
                        <div className='flex-1'>
                          <form.Field name={`headers[${i}].value`} children={(field) => {
                            return <Input className='w-full' value={field.state.value as string} onChange={e => field.handleChange(e.target.value)} />
                          }} />
                        </div>
                        <Button
                          type='button'
                          size='icon'
                          variant='ghost'
                          className='shrink-0 text-muted-foreground hover:text-destructive'
                          onClick={() => headersField.removeValue(i)}
                          aria-label='Remove header'
                        >
                          <Trash2Icon className='h-4 w-4' />
                        </Button>
                      </div>
                    })
                  }
                  <Button variant='outline' className='border-dashed' onClick={() => {
                    headersField.pushValue({
                      key: '',
                      value: '',
                    })
                  }}>
                    <PlusIcon className='mr-1 size-4' />
                    {t('parameterConfig.addHeader', { ns: 'otel' })}
                  </Button>
                </>
              }} />

              <form.Field
                name='compression'
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return (
                    <Field data-invalid={isInvalid}>
                      <FieldContent>
                        <label
                          className='flex items-center gap-1 text-sm font-medium'
                          title={t('parameterConfig.compressionTooltip', { ns: 'otel' })}
                        >
                          {t('parameterConfig.compression', { ns: 'otel' })}
                        </label>
                        <Select
                          value={field.state.value as string}
                          onValueChange={v => field.handleChange(v)}
                        >
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {COMPRESSION_OPTIONS.map(option => (
                              <SelectItem key={option} value={option}>{option}</SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </FieldContent>
                    </Field>
                  )
                }}
              />

              <form.Field
                name='timeout'
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return (
                    <Field data-invalid={isInvalid}>
                      <FieldContent>
                        <label className='text-sm font-medium'>
                          {t('parameterConfig.timeout', { ns: 'otel' })}
                        </label>
                        <Input
                          value={field.state.value as string}
                          onChange={e => field.handleChange(e.target.value)}
                          placeholder={t('parameterConfig.timeoutPlaceholder', { ns: 'otel' })}
                          className='w-full'
                        />
                        {isInvalid && <FieldError errors={field.state.meta.errors} />}
                      </FieldContent>
                    </Field>
                  )
                }}
              />
            </div>
          </CollapsibleContent>
        </Collapsible>
      </div>
      <div>
        <a
          href='https://opentelemetry.io/docs/'
          target='_blank'
          rel='noopener noreferrer'
          className='text-sm text-primary'
        >
          {t('parameterConfig.viewOtelDoc', { ns: 'otel' })}
        </a>
      </div>
    </div>
  )
}

export default EndpointForm
