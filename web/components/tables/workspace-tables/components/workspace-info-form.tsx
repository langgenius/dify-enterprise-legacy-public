'use client'
import React from 'react'
import { useForm } from '@tanstack/react-form'
import { z } from 'zod'
import { Input } from '@/components/ui/input'
import {
  DialogClose,
  DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useTranslation } from 'react-i18next'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
export type WorkspaceFormValue = {
  name: string
  email: string
  status: string
}
type WorkspaceInfoFormProps = {
  edit?: boolean;
  defaultValues: WorkspaceFormValue;
  onSubmitAction: (value: WorkspaceFormValue) => Promise<void>
}

export default function WorkspaceInfoForm({ onSubmitAction, defaultValues, edit = false }: WorkspaceInfoFormProps) {
  const { t } = useTranslation()
  const formSchema = z.object({
    name: z
      .string({
        error: t('add.nameRequired', { ns: 'workspace' }),
      })
      .min(2, { message: t('add.nameMinTip', { ns: 'workspace' }) })
      .max(50, { message: t('add.nameMaxTip', { ns: 'workspace' }) }),
    email: edit ? z.string() : z.email(t('add.emailInvalid', { ns: 'workspace' })),
    status: z.string({ message: t('add.statusRequired', { ns: 'workspace' }) }),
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
  return <form onSubmit={(e) => {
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
              <FieldLabel>{t('add.name', { ns: 'workspace' })}</FieldLabel>
              <Input
                placeholder={t('add.namePlaceholder', { ns: 'workspace' }) as string}
                value={field.state.value}
                onChange={e => field.handleChange(e.target.value)}
              />
              {isInvalid && <FieldError errors={field.state.meta.errors} />}
            </FieldContent>
          </Field>
        }}
      />
      {edit && <Form.Field name="status" children={(field) => {
        return <Field data-invalid={field.state.meta.isTouched && !field.state.meta.isValid}>
          <FieldContent>
            <FieldLabel>{t('add.status', { ns: 'workspace' })}</FieldLabel>
            <Select
              onValueChange={v => field.handleChange(v)}
              value={field.state.value}
            >
              <SelectTrigger className='w-full'>
                <SelectValue
                  placeholder={
                    t('add.statusPlaceholder', { ns: 'workspace' }) as string
                  }
                />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="normal">
                  {t('search.status.normal', { ns: 'workspace' })}
                </SelectItem>
                <SelectItem value="archive">
                  {t('search.status.archive', { ns: 'workspace' })}
                </SelectItem>
              </SelectContent>
            </Select>
          </FieldContent>
        </Field>
      }} />
      }
      {!edit && (
        <Form.Field
          name="email"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldContent>
                <FieldLabel>{t('add.email', { ns: 'workspace' })}</FieldLabel>
                <Input
                  placeholder={t('add.emailPlaceholder', { ns: 'workspace' }) as string}
                  value={field.state.value}
                  onChange={e => field.handleChange(e.target.value)}
                />
                {isInvalid && <FieldError errors={field.state.meta.errors} />}
              </FieldContent>
            </Field>
          }}
        />
      )}
    </FieldGroup>
    <DialogFooter>
      <DialogClose asChild><Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button></DialogClose>
      <Form.Subscribe selector={s => [s.canSubmit, s.isSubmitting]} children={([canSubmit, isSubmitting]) => {
        return <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type="submit">
          {t('save', { ns: 'common' })}
        </Button>
      }} />
    </DialogFooter>
  </form>
}
