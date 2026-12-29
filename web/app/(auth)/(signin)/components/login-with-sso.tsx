'use client'
import { Button } from '@/components/ui/button'
import { useGlobalPublicStore } from '@/context/global-public-context'
import { useLoginWithSSO } from '@/services/auth'
import { SSOProtocolType } from '@/types/system-settings'
import { LockKeyholeIcon } from 'lucide-react'
import { memo, useCallback } from 'react'
import { useTranslation } from 'react-i18next'

const LoginWithSSO = () => {
  const { t } = useTranslation()
  const { isPending, mutateAsync: login } = useLoginWithSSO()
  const ssoProtocol = useGlobalPublicStore(s => s.ssoEnforcedForSigninProtocol)
  const handleLoginWithSSO = useCallback(async () => {
    if (!ssoProtocol)
      return
    const { url, state } = await login(ssoProtocol)
    if (ssoProtocol === SSOProtocolType.OIDC)
      document.cookie = `user-oidc-state=${state};Path=/`

    if (ssoProtocol === SSOProtocolType.OAUTH2)
      document.cookie = `user-oauth2-state=${state};Path=/`

    window.open(new URL(url!), '_self')
  }, [login, ssoProtocol])
  return (<div className='mx-auto w-[420px]'>
    <Button className='w-full' variant='secondary' loading={isPending} onClick={handleLoginWithSSO}>
      <LockKeyholeIcon className="mr-2 h-4 w-4" />
      {t('loginWithSSOBtn', { ns: 'loginSettings' })}
    </Button>
  </div>
  )
}

export default memo(LoginWithSSO)
