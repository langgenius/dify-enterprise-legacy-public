import type { SSOProtocolType } from '@/types/system-settings'
import { create } from 'zustand'

type GlobalPublicStoreProps = {
  ssoEnforcedForSignin: boolean,
  ssoEnforcedForSigninProtocol?: SSOProtocolType,
  enableEmailPasswordLogin: boolean,
  updateSSOEnforcedForSignin: (ssoEnforcedForSignin: boolean) => void,
  updateSSOEnforcedForSigninProtocol: (ssoEnforcedForSigninProtocol?: SSOProtocolType) => void,
  updateEnableEmailPasswordLogin: (enableEmailPasswordLogin: boolean) => void,
}

const GlobalPublicStore = create<GlobalPublicStoreProps>(set => ({
  ssoEnforcedForSignin: false,
  ssoEnforcedForSigninProtocol: undefined,
  enableEmailPasswordLogin: true,
  updateSSOEnforcedForSignin: (ssoEnforcedForSignin: boolean) => set(() => ({ ssoEnforcedForSignin })),
  updateSSOEnforcedForSigninProtocol: (ssoEnforcedForSigninProtocol?: SSOProtocolType) => set(() => ({ ssoEnforcedForSigninProtocol })),
  updateEnableEmailPasswordLogin: (enableEmailPasswordLogin: boolean) => set(() => ({ enableEmailPasswordLogin })),
}))
export const useGlobalPublicStore = GlobalPublicStore
