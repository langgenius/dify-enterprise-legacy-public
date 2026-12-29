'use client'
import type { FC } from 'react'
import React, { useState } from 'react'
import { useForm } from '@tanstack/react-form'
import { toast } from 'sonner'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { DialogClose, DialogDescription } from '@radix-ui/react-dialog'
import { Input } from '@/components/ui/input'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { useAddAdminApi } from '@/services/admin-apis'
import CopyToClipboard from '@/components/copy-to-clipboard'
import { Field, FieldContent, FieldError, FieldLabel } from '@/components/ui/field'

const AddApiKeyDialog: FC = () => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { mutateAsync: addAdminApi, data: addAdminRet, reset } = useAddAdminApi()

  const formSchema = z.object({
    name: z
      .string({
        error: t('add.nameRequired', { ns: 'adminApis' }),
      })
      .min(2, { message: t('add.nameMinTip', { ns: 'adminApis' }) })
      .max(50, { message: t('add.nameMaxTip', { ns: 'adminApis' }) }),
  })

  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      name: '',
    },
    onSubmit: async ({ value }) => {
      await addAdminApi({ name: value.name })
      toast.success(t('add.successTip', { ns: 'adminApis' }))
      Form.reset()
    },
  })

  function renderResultOrForm() {
    const { secretKey: adminApiKey } = addAdminRet || { data: null }
    if (adminApiKey) {
      return <>
        <div className='flex items-center space-x-2'>
          <span>{adminApiKey}</span>
          <CopyToClipboard value={adminApiKey} />
        </div>
        <DialogFooter>
          <Button onClick={() => {
            setOpen(false)
            reset()
            Form.reset()
          }}>
            {t('done', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </>
    }
    else {
      return <form onSubmit={(e) => {
        e.preventDefault()
        Form.handleSubmit()
      }} className="space-y-8">
        <Form.Field
          name="name"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldContent>
                <FieldLabel>{t('add.name', { ns: 'adminApis' })}</FieldLabel>
                <Input placeholder={t('add.namePlaceholder', { ns: 'adminApis' })} value={field.state.value} onChange={e => field.handleChange(e.target.value)} />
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
            children={([canSubmit, isSubmitting]) => {
              return <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type="submit">
                {t('generate', { ns: 'common' })}
              </Button>
            }} />
        </DialogFooter>
      </form>
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(isOpen) => {
        setOpen(isOpen)
      }}
    >
      <DialogTrigger asChild>
        <Button>
          {t('add', { ns: 'common' })}
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-[640px]">
        <DialogHeader>
          <DialogTitle>{t('add.title', { ns: 'adminApis' })}</DialogTitle>
          <DialogDescription>
            {t('add.description', { ns: 'adminApis' })}
          </DialogDescription>
        </DialogHeader>
        {renderResultOrForm()}
      </DialogContent>
    </Dialog>
  )
}

export default React.memo(AddApiKeyDialog)
