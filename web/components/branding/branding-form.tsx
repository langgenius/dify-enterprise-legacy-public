'use client'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import Upload from '@/components/base/upload'
import { useUpdateBrandingInfo } from '@/services/branding'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { z } from 'zod'
import { useForm } from '@tanstack/react-form'
import { toast } from 'sonner'
import { useBrandingStore } from './branding-store'
import { Field, FieldContent, FieldError } from '../ui/field'

export default function BrandForm() {
  const { t } = useTranslation()
  const setBrandingFormRef = useBrandingStore(s => s.setBrandingForm)
  const setIsInEditMode = useBrandingStore(s => s.setIsInEditMode)
  const brandingInfo = useBrandingStore(s => s.brandingInfo)

  const { mutateAsync: updateBrandingInfo } = useUpdateBrandingInfo()

  const formSchema = z.object({
    applicationTitle: z.string({ error: t('application.required', { ns: 'branding' }) })
      .min(1).max(50, { message: t('application.maxLengthLimit', { ns: 'branding' }) }).nonempty({ message: t('application.required', { ns: 'branding' }) }),
    loginPageLogo: z.string({ error: t('loginPageLogo.required', { ns: 'branding' }) }).nonempty({ message: t('loginPageLogo.required', { ns: 'branding' }) }),
    workspaceLogo: z.string({ error: t('workspaceLogo.required', { ns: 'branding' }) }).nonempty({ message: t('workspaceLogo.required', { ns: 'branding' }) }),
    favicon: z.string({ error: t('favicon.required', { ns: 'branding' }) }).nonempty({ message: t('favicon.required', { ns: 'branding' }) }),
  })
  const Form = useForm({
    defaultValues: {
      applicationTitle: brandingInfo.applicationTitle,
      loginPageLogo: brandingInfo.loginPageLogo,
      workspaceLogo: brandingInfo.workspaceLogo,
      favicon: brandingInfo.favicon,
    },
    validators: {
      onChange: formSchema,
    },
    onSubmit: async ({ value }) => {
      await updateBrandingInfo({
        applicationTitle: value.applicationTitle,
        loginPageLogo: value.loginPageLogo,
        workspaceLogo: value.workspaceLogo,
        favicon: value.favicon,
      })
      toast.success(t('updateSuccess', { ns: 'branding' }))
      setIsInEditMode(false)
    },
  })

  useEffect(() => {
    setBrandingFormRef({
      submit: Form.handleSubmit,
      reset: Form.reset,
    })
    return () => setBrandingFormRef(undefined)
  }, [Form.handleSubmit, Form.reset, setBrandingFormRef])

  return (
    <form onSubmit={(e) => {
      e.preventDefault()
      Form.handleSubmit()
    }}>
      <div className='space-y-4'>
        <Card className='w-[660px]'>
          <CardHeader>
            <CardTitle>{t('application.title', { ns: 'branding' })}</CardTitle>
            <CardDescription>
              <p>{t('application.description', { ns: 'branding' })}</p>
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Form.Field
              name='applicationTitle'
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <Input
                      type="applicationTitle"
                      autoComplete='off'
                      value={field.state.value}
                      onChange={e => field.handleChange(e.target.value)}
                    />
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </FieldContent>
                </Field>
              }} />
          </CardContent>
        </Card>
        <Card className='w-[660px]'>
          <CardHeader>
            <CardTitle>{t('loginPageLogo.title', { ns: 'branding' })}</CardTitle>
            <CardDescription>
              <p>{t('loginPageLogo.usageDescription', { ns: 'branding' })}</p>
              <p>{t('loginPageLogo.requirementsDescription', { ns: 'branding' })}</p>
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Form.Field name='loginPageLogo'
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <Upload value={field.state.value} onSuccess={(str) => {
                      field.handleChange(str)
                    }} />
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </FieldContent>
                </Field>
              }}
            />
          </CardContent>
        </Card>
        <Card className='w-[660px]'>
          <CardHeader>
            <CardTitle>{t('workspaceLogo.title', { ns: 'branding' })}</CardTitle>
            <CardDescription>
              <p>{t('workspaceLogo.usageDescription', { ns: 'branding' })}</p>
              <p>{t('workspaceLogo.requirementsDescription', { ns: 'branding' })}</p>
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Form.Field name='workspaceLogo'
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <Upload value={field.state.value} onSuccess={(str) => {
                      field.handleChange(str)
                    }} />
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </FieldContent>
                </Field>
              }}
            />
          </CardContent>
        </Card>
        <Card className='w-[660px]'>
          <CardHeader>
            <CardTitle>{t('favicon.title', { ns: 'branding' })}</CardTitle>
            <CardDescription>
              <p>{t('favicon.usageDescription', { ns: 'branding' })}</p>
              <p>{t('favicon.requirementsDescription', { ns: 'branding' })}</p>
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Form.Field name='favicon'
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <Upload value={field.state.value} onSuccess={(str) => {
                      field.handleChange(str)
                    }} />
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </FieldContent>
                </Field>
              }}
            />
          </CardContent>
        </Card>
      </div>
    </form>
  )
}
