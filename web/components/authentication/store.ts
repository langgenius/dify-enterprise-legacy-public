import type { AuthSettingsReply, SSOSettings } from '@/server/api/enterprise'
import { create } from 'zustand'

type AuthenticationStore = {
  ssoType: 'web' | 'user' | 'dashboard'
  ssoSettings: SSOSettings | undefined
  samlAcsUrl: string
  oidcCallbackUrl: string
  oauth2CallbackUrl: string
  memberSamlAcsUrl: string
  memberOidcCallbackUrl: string
  memberOauth2CallbackUrl: string
  dashboardSsoOauth2CallbackUrl: string
  dashboardSsoOidcCallbackUrl: string
  dashboardSsoSamlAcsUrl: string
  updateSsoType: (ssoType: 'web' | 'user' | 'dashboard') => void
  _authentication: AuthSettingsReply
  updateAuthentication: (authentication: AuthSettingsReply) => void
}

export const useAuthenticationStore = create<AuthenticationStore>((set, get) => ({
  ssoType: 'web',
  ssoSettings: undefined,
  samlAcsUrl: '',
  oidcCallbackUrl: '',
  oauth2CallbackUrl: '',
  memberSamlAcsUrl: '',
  memberOidcCallbackUrl: '',
  memberOauth2CallbackUrl: '',
  dashboardSsoOauth2CallbackUrl: '',
  dashboardSsoOidcCallbackUrl: '',
  dashboardSsoSamlAcsUrl: '',

  _authentication: {
    userSsoOauth2CallbackUrl: '',
    userSsoOidcCallbackUrl: '',
    userSsoSamlAcsUrl: '',
    userSsoSettings: undefined,
    webSsoOauth2CallbackUrl: '',
    webSsoOidcCallbackUrl: '',
    webSsoSamlAcsUrl: '',
    webSsoSettings: undefined,
    webSsoMembersOauth2CallbackUrl: '',
    webSsoMembersOidcCallbackUrl: '',
    webSsoMembersSamlAcsUrl: '',
    dashboardSsoSettings: undefined,
    dashboardSsoOauth2CallbackUrl: '',
    dashboardSsoOidcCallbackUrl: '',
    dashboardSsoSamlAcsUrl: '',
  },
  updateAuthentication: (authentication) => {
    set({ _authentication: authentication })
    const updateSsoType = get().updateSsoType
    const ssoType = get().ssoType
    updateSsoType(ssoType)
  },
  updateSsoType: (ssoType) => {
    if (ssoType === 'web') {
      set(state => ({
        ssoType,
        ssoSettings: state._authentication.webSsoSettings,
        samlAcsUrl: state._authentication.webSsoSamlAcsUrl,
        oidcCallbackUrl: state._authentication.webSsoOidcCallbackUrl,
        oauth2CallbackUrl: state._authentication.webSsoOauth2CallbackUrl,
        memberSamlAcsUrl: '',
        memberOidcCallbackUrl: '',
        memberOauth2CallbackUrl: '',
        dashboardSsoOauth2CallbackUrl: '',
        dashboardSsoOidcCallbackUrl: '',
        dashboardSsoSamlAcsUrl: '',
      }))
    }
    else if (ssoType === 'user') {
      set(state => ({
        ssoType,
        ssoSettings: state._authentication.userSsoSettings,
        samlAcsUrl: state._authentication.userSsoSamlAcsUrl,
        oidcCallbackUrl: state._authentication.userSsoOidcCallbackUrl,
        oauth2CallbackUrl: state._authentication.userSsoOauth2CallbackUrl,
        memberSamlAcsUrl: state._authentication.webSsoMembersSamlAcsUrl,
        memberOidcCallbackUrl: state._authentication.webSsoMembersOidcCallbackUrl,
        memberOauth2CallbackUrl: state._authentication.webSsoMembersOauth2CallbackUrl,
        dashboardSsoOauth2CallbackUrl: '',
        dashboardSsoOidcCallbackUrl: '',
        dashboardSsoSamlAcsUrl: '',
      }))
    }
    else if (ssoType === 'dashboard') {
      set(state => ({
        ssoType,
        ssoSettings: state._authentication.dashboardSsoSettings,
        dashboardSsoOauth2CallbackUrl: state._authentication.dashboardSsoOauth2CallbackUrl,
        dashboardSsoOidcCallbackUrl: state._authentication.dashboardSsoOidcCallbackUrl,
        dashboardSsoSamlAcsUrl: state._authentication.dashboardSsoSamlAcsUrl,
      }))
    }
  },
}))
