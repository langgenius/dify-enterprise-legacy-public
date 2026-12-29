'use client'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useForm } from '@tanstack/react-form'
import { z } from 'zod'
import { useMFAVerify } from '@/services/mfa'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'

export default function BackupCodeAuthForm() {
  const router = useRouter()
  const { t } = useTranslation()
  const { mutateAsync: mfaVerify } = useMFAVerify()
  const codeValidate = z.string().trim().nonempty(t('backupCode.form.placeholder', { ns: 'login' })).regex(/\d{8}/ig, t('backupCode.form.lengthLimit', { ns: 'login' }))
  const form = useForm({
    defaultValues: {
      code: '',
    },
    onSubmit: async ({ value }) => {
      const res = await mfaVerify({
        code: value.code,
        codeType: 'BACKUP_CODE',
      })

      router.replace('/dashboard/account-security/two-step')
    },
  })
  return <div className='mx-auto w-[420px] space-y-4'>
    <div className="flex flex-col space-y-2 text-center">
      <h1 className="text-2xl font-semibold tracking-tight">
        {t('backupCode.title', { ns: 'login' })}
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
            <Label htmlFor={field.name}>{t('backupCode.form.label', { ns: 'login' })}</Label>
            <Input autoFocus name={field.name} value={field.state.value} placeholder={t('backupCode.form.placeholder', { ns: 'login' })} onChange={(e) => {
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
      <AlertDescription>{t('backupCode.form.needHelp', { ns: 'login' })}</AlertDescription>
    </Alert>
  </div>
}
