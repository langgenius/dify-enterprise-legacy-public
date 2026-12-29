'use client'
import { useState } from 'react'
import BreadCrumb from '@/components/breadcrumb'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Heading } from '@/components/ui/heading'
import { Input } from '@/components/ui/input'
import { Separator } from '@/components/ui/separator'
import { Checkbox } from '@/components/ui/checkbox'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'
import { CircleAlertIcon } from 'lucide-react'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useGetPasswordPolicy, useUpdatePasswordPolicy } from '@/services/password-policy'
import { toast } from 'sonner'
import { useDebounceFn } from 'ahooks'
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useSystemUserSettings } from '@/services/authentication'
import Loading from '@/components/loading'
import Link from 'next/link'
import type { PasswordPolicyConfig } from '@/server/api/enterprise'

export default function PasswordPolicyPage() {
  const { t } = useTranslation()
  const { isLoading, data: passwordPolicy } = useGetPasswordPolicy()
  const { isFetching: isGettingSystemUserSettings, data: systemUserSettings } = useSystemUserSettings()
  const breadcrumbItems = [{
    title: 'PasswordPolicy',
    link: '/dashboard/password-policy',
  }]
  const showLoading = isGettingSystemUserSettings || isLoading
  const showPasswordPolicyForm = !showLoading && systemUserSettings?.enableEmailPasswordLogin
  const showPasswordPolicyNotEnabled = !showLoading && !systemUserSettings?.enableEmailPasswordLogin

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'passwordPolicy' })}
            description={t('description', { ns: 'passwordPolicy' })}
          />
        </div>
        <Separator />
        {
          showLoading && <div className='flex items-center justify-center'><Loading /></div>
        }
        {showPasswordPolicyForm && <PasswordPolicyForm passwordPolicy={passwordPolicy} />}
        {showPasswordPolicyNotEnabled && <PasswordPolicyNotEnabled />}
      </div>
    </>
  )
}
function PasswordPolicyNotEnabled() {
  const { t } = useTranslation()
  return <div className='flex min-h-96 items-center justify-center gap-x-2 font-normal text-muted-foreground'>
    <span>{t('notEnabledTip', { ns: 'passwordPolicy' })}</span>
    <Link className='text-primary' href='/dashboard/login-settings'> {t('title', { ns: 'loginSettings' })} </Link>
    <span>{t('notEnabledTip2', { ns: 'passwordPolicy' })}</span>
    <Link className='text-primary' href='/dashboard/login-settings'> {t('emailPasswordLogin.title', { ns: 'loginSettings' })} </Link>
    <span>{t('notEnabledTip3', { ns: 'passwordPolicy' })}</span>
  </div>
}

type PasswordPolicyFormProps = {
  passwordPolicy?: NonNullable<PasswordPolicyConfig>
}

function PasswordPolicyForm({ passwordPolicy }: PasswordPolicyFormProps) {
  const { t } = useTranslation()
  const { isPending, mutateAsync: updatePasswordPolicy } = useUpdatePasswordPolicy()

  const schemas = z.object({
    minLength: z.number().min(8, t('minLengthTip', { ns: 'passwordPolicy' })).max(64, t('maxLengthTip', { ns: 'passwordPolicy' })),
    requireDigit: z.boolean(),
    requireLowercase: z.boolean(),
    requireUppercase: z.boolean(),
    requireSpecial: z.boolean(),
    forbidRepeated: z.boolean(),
    forbidSequential: z.boolean(),
    expiryEnabled: z.boolean(),
    expiryDays: z.number().min(1, t('minExpiryDaysTip', { ns: 'passwordPolicy' })).max(3650, t('maxExpiryDaysTip', { ns: 'passwordPolicy' })),
  })

  const Form = useForm({
    defaultValues: {
      minLength: passwordPolicy?.minLength ?? 8,
      requireDigit: passwordPolicy?.requireDigit ?? true,
      requireLowercase: passwordPolicy?.requireLowercase ?? true,
      requireUppercase: passwordPolicy?.requireUppercase ?? true,
      requireSpecial: passwordPolicy?.requireSpecial ?? false,
      forbidRepeated: passwordPolicy?.forbidRepeated ?? false,
      forbidSequential: passwordPolicy?.forbidSequential ?? false,
      expiryEnabled: passwordPolicy?.expiryEnabled ?? false,
      expiryDays: passwordPolicy?.expiryDays ?? 90,
    },
    validators: {
      onChange: schemas,
    },
    onSubmit: async (values) => {
      await updatePasswordPolicy(values.value)
      toast.success(t('updateSuccess', { ns: 'passwordPolicy' }))
    },
  })
  const { run: debouncedSubmit } = useDebounceFn(() => {
    Form.handleSubmit()
  })
  const complexityBooleanFields = [
    {
      name: 'requireDigit',
      label: t('requireDigit', { ns: 'passwordPolicy' }),
      tip: t('requireDigitTip', { ns: 'passwordPolicy' }),
    },
    {
      name: 'requireLowercase',
      label: t('requireLowercase', { ns: 'passwordPolicy' }),
      tip: t('requireLowercaseTip', { ns: 'passwordPolicy' }),
    },
    {
      name: 'requireUppercase',
      label: t('requireUppercase', { ns: 'passwordPolicy' }),
      tip: t('requireUppercaseTip', { ns: 'passwordPolicy' }),
    },
    {
      name: 'requireSpecial',
      label: t('requireSpecial', { ns: 'passwordPolicy' }),
      tip: t('requireSpecialTip', { ns: 'passwordPolicy' }),
    },
    {
      name: 'forbidRepeated',
      label: t('forbidRepeated', { ns: 'passwordPolicy' }),
      tip: t('forbidRepeatedTip', { ns: 'passwordPolicy' }),
    },
    {
      name: 'forbidSequential',
      label: t('forbidSequential', { ns: 'passwordPolicy' }),
      tip: t('forbidSequentialTip', { ns: 'passwordPolicy' }),
    },
  ] as const
  const defaultAccordionValue = passwordPolicy ? ['complexity-requirements', 'expiry-settings'] : ['complexity-requirements']
  const [accordionValue, setAccordionValue] = useState<string[]>(defaultAccordionValue)
  return (
    <form onSubmit={(e) => {
      e.preventDefault()
    }}>
      <Accordion type='multiple' defaultValue={['complexity-requirements']} value={accordionValue} onValueChange={setAccordionValue}>
        <AccordionItem className='mt-8 rounded-md border px-4' value='complexity-requirements'>
          <AccordionTrigger className='justify-start'>
            <span className='mr-2'>{t('complexRequirementLabel', { ns: 'passwordPolicy' })}</span>
          </AccordionTrigger>
          <AccordionContent className='px-4'>
            <FieldGroup className='gap-y-4'>
              <Form.Field name='minLength' children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent className='flex-row'>
                    <FieldLabel htmlFor='password-policy-min-length' className='font-normal text-zinc-950'>{t('minLength', { ns: 'passwordPolicy' })}</FieldLabel>
                    <FieldDescription>( {t('minLengthTip', { ns: 'passwordPolicy' })} )</FieldDescription>
                  </FieldContent>
                  <Input
                    id='password-policy-min-length'
                    className='max-w-64'
                    type='number'
                    min={8}
                    max={64}
                    value={field.state.value}
                    onChange={(e) => {
                      const value = Number.parseInt(e.target.value, 10)
                      field.handleChange(value)
                      if (!Number.isNaN(value))
                        debouncedSubmit()
                    }}
                    disabled={isPending}
                  />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </Field>
              }} />
              {complexityBooleanFields.map(({ name, label, tip }) => (
                <Form.Field key={name} name={name} children={(field) => {
                  const id = `password-policy-${name}`
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid} orientation='horizontal'>
                    <Checkbox
                      id={id}
                      disabled={isPending}
                      checked={field.state.value}
                      onCheckedChange={(checked) => {
                        field.handleChange(checked === true)
                        debouncedSubmit()
                      }}
                    />
                    <FieldContent className='flex-row'>
                      <FieldLabel htmlFor={id} className='font-normal text-zinc-950'>{label}</FieldLabel>
                      <FieldDescription>( {tip} )</FieldDescription>
                    </FieldContent>
                  </Field>
                }} />
              ))}
            </FieldGroup>
          </AccordionContent>
        </AccordionItem>
        <AccordionItem className='mt-4 rounded-md border px-4 last:border-b' value='expiry-settings'>
          <AccordionTrigger className='justify-start'>
            <span className='mr-2'>{t('expirySettingLabel', { ns: 'passwordPolicy' })}</span>
          </AccordionTrigger>
          <AccordionContent className='px-4'>
            <FieldGroup className='gap-y-4'>
              <Form.Field name='expiryEnabled' children={(field) => {
                const id = 'password-policy-expiry-enabled'
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid} orientation='horizontal'>
                  <Checkbox
                    id={id}
                    disabled={isPending}
                    checked={field.state.value}
                    onCheckedChange={(checked) => {
                      field.handleChange(checked === true)
                      debouncedSubmit()
                    }}
                  />
                  <FieldContent>
                    <FieldLabel htmlFor={id} className='font-normal text-zinc-950'>
                      <span>{t('expiryEnabled', { ns: 'passwordPolicy' })}</span>
                      <Tooltip>
                        <TooltipTrigger>
                          <CircleAlertIcon className='h-4 w-4 text-muted-foreground' />
                        </TooltipTrigger>
                        <TooltipContent>
                          <span>{t('expiryEnabledTooltip', { ns: 'passwordPolicy' })}</span>
                        </TooltipContent>
                      </Tooltip>
                    </FieldLabel>
                    <FieldDescription>{t('expiryEnabledTooltip', { ns: 'passwordPolicy' })}</FieldDescription>
                  </FieldContent>
                </Field>
              }} />
              <Form.Subscribe selector={s => s.values.expiryEnabled} children={(expiryEnabled) => {
                return <Form.Field name='expiryDays' children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent className='flex-row'>
                      <FieldLabel htmlFor='password-policy-expiry-days' className='font-normal text-zinc-950'>{t('expiryDays', { ns: 'passwordPolicy' })}</FieldLabel>
                      <FieldDescription>( {t('day', { ns: 'common' })} )</FieldDescription>
                    </FieldContent>
                    <Input
                      id='password-policy-expiry-days'
                      type='number'
                      className='max-w-64'
                      min={1}
                      max={3650}
                      value={field.state.value}
                      onChange={(e) => {
                        const value = Number.parseInt(e.target.value, 10)
                        field.handleChange(value)
                        if (!Number.isNaN(value))
                          debouncedSubmit()
                      }}
                      disabled={!expiryEnabled || isPending}
                    />
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }} />
              }} />
            </FieldGroup>
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </form>
  )
}
