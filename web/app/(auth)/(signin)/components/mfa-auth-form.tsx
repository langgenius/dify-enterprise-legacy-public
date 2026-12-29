'use client'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useForm } from '@tanstack/react-form'
import { z } from 'zod'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import { useMFAVerify } from '@/services/mfa'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { useManualCheckPasswordStatus } from '@/services/auth'
import { toast } from 'sonner'

export default function MFAAuthForm() {
  const router = useRouter()
  const { t } = useTranslation()
  const setFormType = useLoginStore(s => s.setFormType)
  const { mutateAsync: mfaVerify } = useMFAVerify()
  const { mutateAsync: checkPasswordStatus } = useManualCheckPasswordStatus()
  const codeValidate = z.string().trim().nonempty(t('mfa.form.codePlaceholder', { ns: 'login' })).regex(/\d{6}/ig, t('mfa.form.lengthLimit', { ns: 'login' }))
  const form = useForm({
    defaultValues: {
      code: '',
    },
    onSubmit: async ({ value }) => {
      await mfaVerify({
        code: value.code,
        codeType: 'TOTP_CODE',
      })

      const ret = await checkPasswordStatus()
      if (ret.daysToExpire && ret.daysToExpire > 0 && ret.daysToExpire <= 7) {
        toast.warning(t('passwordExpireTip', {
          ns: 'passwordPolicy',
          count: ret.daysToExpire,
        }))
      }

      router.replace('/dashboard')
    },
  })
  return <div className='mx-auto w-[420px] space-y-4'>
    <div className="flex flex-col space-y-2 text-center">
      <h1 className="text-2xl font-semibold tracking-tight">
        {t('mfa.title', { ns: 'login' })}
      </h1>
    </div>
    <form className='space-y-4' onSubmit={(e) => {
      e.preventDefault()
      e.stopPropagation()
      form.handleSubmit()
    }}>
      <form.Field name='code'
        validators={{
          onChange: codeValidate,
        }}
        children={(field) => {
          return <div className='space-y-2'>
            <Label htmlFor={field.name}>{t('mfa.form.label', { ns: 'login' })}</Label>
            <Input autoFocus name={field.name} value={field.state.value} placeholder={t('mfa.form.codePlaceholder', { ns: 'login' })} onChange={(e) => {
              field.handleChange(e.target.value)
              if (codeValidate.safeParse(e.target.value).success)
                form.handleSubmit()
            }} />
            {field.state.meta.errors.map((error, index) => {
              return <p className='text-destructive' key={index}>{error?.message}</p>
            })}
          </div>
        }} />
      <form.Subscribe children={(s) => {
        return <Button className='w-full' type='submit' disabled={!s.canSubmit || s.isSubmitting}>{t('submit', { ns: 'common' })}</Button>
      }} />
    </form>
    <Alert>
      <AlertTitle>{t('mfa.form.needHelp', { ns: 'login' })}</AlertTitle>
      <AlertDescription className='cursor-pointer text-primary' onClick={() => {
        setFormType(LoginFormType.BACKUP_CODE)
      }}>{t('mfa.form.useBackupCode', { ns: 'login' })}</AlertDescription>
    </Alert>
  </div>
}
