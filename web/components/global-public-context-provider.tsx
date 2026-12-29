'use client'
import Loading from '@/components/loading'
import { useGlobalPublicStore } from '@/context/global-public-context'
import useSystemPublicSettings from '@/services/public'
import type { SSOProtocolType } from '@/types/system-settings'
import { type FC, type PropsWithChildren, useEffect } from 'react'

const GlobalPublicStoreProvider: FC<PropsWithChildren> = (props) => {
  const { isLoading, data: systemUserSettings } = useSystemPublicSettings()
  const updateSSOEnforcedForSignin = useGlobalPublicStore(s => s.updateSSOEnforcedForSignin)
  const updateSSOEnforcedForSigninProtocol = useGlobalPublicStore(s => s.updateSSOEnforcedForSigninProtocol)
  const updateEnableEmailPasswordLogin = useGlobalPublicStore(s => s.updateEnableEmailPasswordLogin)
  useEffect(() => {
    if (systemUserSettings) {
      updateSSOEnforcedForSignin(systemUserSettings.ssoEnforcedForSignin ?? false)
      updateSSOEnforcedForSigninProtocol((systemUserSettings.ssoEnforcedForSigninProtocol ?? undefined) as SSOProtocolType)
      updateEnableEmailPasswordLogin(systemUserSettings.enableEmailPasswordLogin ?? true)
    }
  }, [systemUserSettings, updateSSOEnforcedForSignin, updateSSOEnforcedForSigninProtocol, updateEnableEmailPasswordLogin])

  if (isLoading) {
    return <div className="fixed inset-0 top-0 right-0 bottom-0 left-0 z-30 flex items-center justify-center bg-white">
      <Loading />
    </div>
  }
  return props.children
}
export default GlobalPublicStoreProvider
