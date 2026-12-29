'use client'
import type { FC } from 'react'
import React from 'react'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { Button } from '@/components/ui/button'
import {
  DialogClose,
  DialogFooter,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useGlobalStore } from '@/context/global-context'

export type SystemUserFormValue = {
  name: string
  email: string
  status: string
}

type SystemUserInfoFormProps = {
  defaultValues: SystemUserFormValue
  onSubmitAction: (values: SystemUserFormValue) => Promise<void>
}

const SystemUserInfoForm: FC<SystemUserInfoFormProps> = ({
  defaultValues,
  onSubmitAction,
}) => {
  const { t } = useTranslation()
  const userInfo = useGlobalStore(s => s.userInfo)
  const formSchema = z.object({
    name: z
      .string({ error: t('add.nameRequired', { ns: 'settings' }) })
      .min(2, { message: t('add.nameMinTip', { ns: 'settings' }) })
      .max(50, { message: t('add.nameMaxTip', { ns: 'settings' }) }),
    email: z
      .email({ message: t('add.emailInvalid', { ns: 'settings' }) }),
    status: z.string(),
  })
  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues,
    onSubmit: async ({ value }) => {
      await onSubmitAction(value)
      Form.reset()
    },
  })

  return (
    <form onSubmit={(e) => {
      e.preventDefault()
      Form.handleSubmit()
    }} className="space-y-8">
      <FieldGroup>
        <Form.Field
          name="name"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldContent>
                <FieldLabel>{t('add.name', { ns: 'settings' })}</FieldLabel>
                <Input
                  placeholder={t('add.namePlaceholder', { ns: 'settings' }) as string}
                  value={field.state.value}
                  onChange={e => field.handleChange(e.target.value)}
                />
              </FieldContent>
              {isInvalid && <FieldError errors={field.state.meta.errors} />}
            </Field>
          }}
        />
        <Form.Field
          name="email"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldContent>
                <FieldLabel>{t('add.email', { ns: 'settings' })}</FieldLabel>
                <Input
                  placeholder={
                    t('add.emailPlaceholder', { ns: 'settings' }) as string
                  }
                  value={field.state.value}
                  onChange={e => field.handleChange(e.target.value)}
                />
              </FieldContent>
              {isInvalid && <FieldError errors={field.state.meta.errors} />}
            </Field>
          }}
        />
        <Form.Field
          name="status"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldContent>
                <FieldLabel>{t('add.status', { ns: 'settings' })}</FieldLabel>
                <Select
                  onValueChange={field.handleChange}
                  value={field.state.value}
                  disabled={defaultValues?.email === userInfo?.email}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue
                      placeholder={
                        t('add.statusPlaceholder', { ns: 'settings' }) as string
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="active">
                      {t('search.active', { ns: 'settings' })}
                    </SelectItem>
                    <SelectItem value="banned">
                      {t('search.banned', { ns: 'settings' })}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </FieldContent>
              {isInvalid && <FieldError errors={field.state.meta.errors} />}
            </Field>
          }}
        />
        <DialogFooter>
          <DialogClose asChild>
            <Button variant='secondary' onClick={() => Form.reset()}>{t('cancel', { ns: 'common' })}</Button>
          </DialogClose>
          <Form.Subscribe selector={s => [s.canSubmit, s.isSubmitting]} children={([canSubmit, isSubmitting]) => {
            return <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type="submit">
              {t('save', { ns: 'common' })}
            </Button>
          }} />
        </DialogFooter>
      </FieldGroup>
    </form>
  )
}

export default React.memo(SystemUserInfoForm)
