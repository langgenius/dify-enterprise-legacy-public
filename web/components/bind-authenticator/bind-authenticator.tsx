'use client'
import Loading from '@/components/loading'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useGetMFAEnrollInfo, useGetMFAInfo, useMFAEnroll, useMFAModify } from '@/services/mfa'
import { useForm } from '@tanstack/react-form'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import Image from 'next/image'
import { z } from 'zod'
import { Label } from '@/components/ui/label'
import CopyToClipboard from '@/components/copy-to-clipboard'
import { InputOTP, InputOTPGroup, InputOTPSlot } from '@/components/ui/input-otp'
import { Button } from '@/components/ui/button'
import { useManualCheckPasswordStatus } from '@/services/auth'

type BindAuthenticatorProps = {
  onSuccess?: () => void
  isFromLogin?: boolean
}

export default function BindAuthenticator(props: BindAuthenticatorProps) {
  const { onSuccess, isFromLogin } = props
  const router = useRouter()
  const { t } = useTranslation()
  const { isLoading: isGettingMFAInfo, data: mfaInfo } = useGetMFAInfo()
  const { isPending, data: mfaEnrollInfo } = useGetMFAEnrollInfo()
  const { mutateAsync: mfaEnroll } = useMFAEnroll()
  const { mutateAsync: mfaModify } = useMFAModify()
  const { isPending: isCheckingPasswordStatus, mutateAsync: checkPasswordStatus } = useManualCheckPasswordStatus()
  const codeSchema = z.string().trim().nonempty(t('rules.codeRequired', { ns: 'accountSecurity' })).regex(/\d{6}/ig, t('rules.codeLengthLimit', { ns: 'accountSecurity' }))
  const form = useForm({
    defaultValues: {
      code: '',
    },
    onSubmit: async ({ value }) => {
      if (mfaInfo!.userSetup)
        await mfaModify({ code: value.code })

      else
        await mfaEnroll({ code: value.code })
      const ret = await checkPasswordStatus()
      if (ret.daysToExpire && ret.daysToExpire > 0 && ret.daysToExpire <= 7) {
        toast.warning(t('passwordExpireTip', {
          ns: 'passwordPolicy',
          count: ret.daysToExpire,
        }))
      }
      onSuccess?.()
      if (!isFromLogin) {
        toast.success(t('success'))
        router.back()
      }
    },
  })
  if (isGettingMFAInfo || isCheckingPasswordStatus)
    return <div className='flex size-36 items-center justify-center'><Loading /></div>
  return (
    <div className='flex flex-col space-y-8'>
      <h4 className='font-semibold'>{t('authenticator.configPage.scanQrCode', { ns: 'accountSecurity' })}</h4>
      <p className='system-sm text-muted-foreground'>{t('authenticator.configPage.scanQrCodeDescription', { ns: 'accountSecurity' })}</p>
      {
        isPending
          ? <div className='flex size-36 items-center justify-center'><Loading /></div>
          : <Image width={144} height={144} src={mfaEnrollInfo?.qrCode ?? 'data:'} className='size-36' alt='qr code' />
      }
      <div className='flex items-center space-x-2 system-sm text-muted-foreground'>
        <p>{t('authenticator.configPage.cannotScanTipStart', { ns: 'accountSecurity' })}</p>
        <Tooltip>
          <TooltipTrigger asChild>
            <span className='text-primary'>{t('authenticator.configPage.secretKey', { ns: 'accountSecurity' })}</span>
          </TooltipTrigger>
          <TooltipContent aria-label={`${t('authenticator.configPage.secretKeyTip', { ns: 'accountSecurity' })} ${mfaEnrollInfo?.secret ?? ''}`} className='p-4'>
            <Label>{t('authenticator.configPage.secretKeyTip', { ns: 'accountSecurity' })}</Label>
            <div className='flex items-center'>
              <span>{mfaEnrollInfo?.secret}</span>
              <CopyToClipboard value={mfaEnrollInfo?.secret} />
            </div>
          </TooltipContent>
        </Tooltip>
        <p>{t('authenticator.configPage.cannotScanTipEnd', { ns: 'accountSecurity' })}</p>
      </div>
      <form className='space-y-8' onSubmit={(e) => {
        e.preventDefault()
        e.stopPropagation()
      }}>
        <Label>{t('authenticator.configPage.codeLabel', { ns: 'accountSecurity' })}</Label>
        <form.Field name='code' validators={{ onChange: codeSchema }} children={(field) => {
          return <InputOTP name={field.name} value={field.state.value} onChange={(v) => {
            field.handleChange(v)
            if (codeSchema.safeParse(v).success)
              form.handleSubmit()
          }} maxLength={6} pattern='[0-9]*'>
            <InputOTPGroup>
              <InputOTPSlot index={0} />
              <InputOTPSlot index={1} />
              <InputOTPSlot index={2} />
              <InputOTPSlot index={3} />
              <InputOTPSlot index={4} />
              <InputOTPSlot index={5} />
            </InputOTPGroup>
          </InputOTP>
        }} />
        <form.Subscribe children={(s) => {
          return <div className='flex items-center space-x-4'>
            {!isFromLogin && <Button variant='secondary' onClick={() => {
              router.back()
            }}>{t('cancel', { ns: 'common' })}</Button>}
            <Button disabled={!s.canSubmit || s.isSubmitting || !form.getFieldValue('code')} type='button' onClick={() => form.handleSubmit()}>{t('confirm', { ns: 'common' })}</Button>
          </div>
        }} />
      </form>
    </div>
  )
}
