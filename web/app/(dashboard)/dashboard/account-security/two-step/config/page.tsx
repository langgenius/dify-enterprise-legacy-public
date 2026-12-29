'use client'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import BindAuthenticator from '@/components/bind-authenticator/bind-authenticator'
import { useGlobalStore } from '@/context/global-context'

export default function ConfigAuthenticatorPage() {
  const { t } = useTranslation()
  const mfaInfo = useGlobalStore(s => s.mfa)
  return (<div className="flex-1 space-y-4 p-4 pt-6 md:p-8">
    <div className="flex items-start justify-between">
      {mfaInfo.userSetup ? <Heading
        title={t('authenticator.configPage.editTitle', { ns: 'accountSecurity' })}
        description={t('authenticator.configPage.editDescription', { ns: 'accountSecurity' })}
      /> : <Heading
        title={t('authenticator.configPage.title', { ns: 'accountSecurity' })}
        description={t('authenticator.configPage.description', { ns: 'accountSecurity' })}
      />}
    </div>
    <Separator />
    <BindAuthenticator />
  </div>
  )
}
