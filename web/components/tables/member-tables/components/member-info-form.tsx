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

export type MemberFormValue = {
  name: string
  email: string
  status: string
}

type MemberInfoFormProps = {
  defaultValues: MemberFormValue
  onSubmitAction: (values: MemberFormValue) => Promise<void>
}

const MemberInfoForm: FC<MemberInfoFormProps> = ({
  defaultValues,
  onSubmitAction,
}) => {
  const { t } = useTranslation()

  const formSchema = z.object({
    name: z
      .string({ error: t('add.nameRequired', { ns: 'member' }) })
      .min(2, { message: t('add.nameMinTip', { ns: 'member' }) })
      .max(50, { message: t('add.nameMaxTip', { ns: 'member' }) }),
    email: z
      .email({ message: t('add.emailInvalid', { ns: 'member' }) }),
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
                <FieldLabel>{t('add.name', { ns: 'member' })}</FieldLabel>
                <Input
                  placeholder={t('add.namePlaceholder', { ns: 'member' })}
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
                <FieldLabel>{t('add.email', { ns: 'member' })}</FieldLabel>
                <Input
                  placeholder={t('add.emailPlaceholder', { ns: 'member' })}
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
                <FieldLabel>{t('add.status', { ns: 'member' })}</FieldLabel>
                <Select
                  onValueChange={v => field.handleChange(v)}
                  value={field.state.value}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder={t('add.statusPlaceholder', { ns: 'member' })} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="pending">
                      {t('search.status.pending', { ns: 'member' })}
                    </SelectItem>
                    <SelectItem value="active">
                      {t('search.status.active', { ns: 'member' })}
                    </SelectItem>
                    <SelectItem value="banned">
                      {t('search.status.banned', { ns: 'member' })}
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
          <Form.Subscribe
            selector={s => [s.canSubmit, s.isSubmitting]}
            children={([canSubmit, isSubmitting]) => (
              <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type="submit">
                {t('save', { ns: 'common' })}
              </Button>
            )} />
        </DialogFooter>
      </FieldGroup>
    </form>
  )
}

export default React.memo(MemberInfoForm)
