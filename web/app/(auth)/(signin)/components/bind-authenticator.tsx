'use client'
import BindAuthenticator from '@/components/bind-authenticator/bind-authenticator'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'

export default function BindAuthenticatorPage() {
  const { t } = useTranslation()
  const router = useRouter()
  return (
    <div className='flex flex-col space-y-4'>
      <h1 className='font-semibold'>{t('authenticator.bindPage.title', { ns: 'accountSecurity' })}</h1>
      <p className='system-sm text-muted-foreground'>{t('authenticator.bindPage.description', { ns: 'accountSecurity' })}</p>
      <BindAuthenticator isFromLogin onSuccess={() => {
        router.replace('/dashboard')
      }} />
    </div>
  )
}
