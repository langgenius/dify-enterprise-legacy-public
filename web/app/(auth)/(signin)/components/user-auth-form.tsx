'use client'
import * as z from 'zod'
import { useTranslation } from 'react-i18next'
import { useLogin, useManualCheckPasswordStatus } from '@/services/auth'
import { Button } from '@/components/ui/button'

import Input from '@/components/base/form/components/input'
import { Separator } from '@/components/ui/separator'
import { useGlobalPublicStore } from '@/context/global-public-context'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import { useRouter } from 'next/navigation'
import LoginWithSSO from './login-with-sso'
import { useForm } from '@tanstack/react-form'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { toast } from 'sonner'
import { encryptPassword } from '@/lib/encryption'

export default function UserAuthForm() {
  const router = useRouter()
  const ssoEnforcedSignin = useGlobalPublicStore(s => s.ssoEnforcedForSignin)
  const enableEmailPasswordLogin = useGlobalPublicStore(s => s.enableEmailPasswordLogin)
  const setFormType = useLoginStore(s => s.setFormType)
  const { t } = useTranslation()
  const { isPending, mutateAsync: login } = useLogin()
  const { isPending: isCheckingPasswordStatus, mutateAsync: checkPasswordStatus } = useManualCheckPasswordStatus()

  const formSchema = z.object({
    email: z
      .email({ error: t('form.emailRequired', { ns: 'login' }) }),
    password: z
      .string({ error: t('form.passwordRequired', { ns: 'login' }) })
      .min(8, { error: t('minLengthTip', { ns: 'passwordPolicy' }) })
      .max(64, { error: t('maxLengthTip', { ns: 'passwordPolicy' }) }),
  })

  const Form = useForm({
    defaultValues: {
      email: '',
      password: '',
    },
    validators: {
      onChange: formSchema,
    },
    onSubmit: async ({ value }) => {
      try {
        const res = await login({
          email: value.email,
          password: encryptPassword(value.password),
        })

        if (res.mfaRequired) {
          if (res.mfaSetup)
            setFormType(LoginFormType.MFA)
          else
            setFormType(LoginFormType.BIND_AUTHENTICATOR)
          return
        }
        else {
          const ret = await checkPasswordStatus()
          if (ret.daysToExpire && ret.daysToExpire > 0 && ret.daysToExpire <= 7) {
            toast.warning(t('passwordExpireTip', {
              ns: 'passwordPolicy',
              count: ret.daysToExpire,
            }))
          }
        }
        router.replace('/dashboard')
      }
      catch (error: any) {
        console.error(error)
        if (error.code && error.code === 401 && error.message)
          toast.warning(error.message)
      }
    },
  })

  return (
    <div className='mx-auto w-[420px] space-y-4'>
      <div className="flex flex-col space-y-2 text-center">
        <h1 className="text-2xl font-semibold tracking-tight">
          {t('form.title', { ns: 'login' })}
        </h1>
      </div>
      {enableEmailPasswordLogin && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            Form.handleSubmit()
          }}
          className="w-full space-y-2"
        >
          <FieldGroup>
            <Form.Field name='email' children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return <Field data-invalid={isInvalid}>
                <FieldContent>
                  <FieldLabel className='text-zinc-950'>{t('form.email', { ns: 'login' })}</FieldLabel>
                  <Input
                    type="email"
                    autoComplete='off'
                    placeholder={t('form.emailPlaceholder', { ns: 'login' }) as string}
                    disabled={isPending || isCheckingPasswordStatus}
                    value={field.state.value}
                    onChange={e => field.handleChange(e.target.value)}
                  />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </FieldContent>
              </Field>
            }} />
            <Form.Field name='password' children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return <Field data-invalid={isInvalid}>
                <FieldContent>
                  <FieldLabel className='text-zinc-950'>{t('form.password', { ns: 'login' })}</FieldLabel>
                  <Input
                    type="password"
                    autoComplete='off'
                    placeholder={t('form.passwordPlaceholder', { ns: 'login' }) as string}
                    disabled={isPending || isCheckingPasswordStatus}
                    value={field.state.value}
                    onChange={e => field.handleChange(e.target.value)}
                  />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </FieldContent>
              </Field>
            }} />
            <Form.Subscribe selector={s => s.isSubmitting} children={(isSubmitting) => {
              return <Field data-invalid={isSubmitting}>
                <FieldContent>
                  <Button disabled={isSubmitting} loading={isSubmitting} className="ml-auto w-full" type="submit">
                    {t('form.submit', { ns: 'login' })}
                  </Button>
                </FieldContent>
              </Field>
            }} />
          </FieldGroup>
        </form>
      )}
      {ssoEnforcedSignin && <>
        {enableEmailPasswordLogin && (
          <div className='flex items-center'>
            <Separator className='flex-1' />
            <div className='flex h-9 w-9 shrink-0 items-center justify-center bg-white text-sm text-muted-foreground'>OR</div>
            <Separator className='flex-1' />
          </div>
        )}
        <LoginWithSSO />
      </>}
    </div>
  )
}
