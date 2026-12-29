'use client'
import { Card, CardContent } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { SSOSettings } from '@/server/api/enterprise'
import { useSystemUserSettings, useUpdateAuthSettings, useUpdateSystemUserSettings } from '@/services/authentication'
import React, { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import EditIdentityProvider from './edit-identity-provider'
import NewIdentityProvider from './new-identity-provider'
import { useAuthenticationStore } from './store'
import Loading from '../loading'
import Link from 'next/link'
import { LinkIcon } from 'lucide-react'

function markProviderTokenAsHidden(provider: SSOSettings) {
  const { clientId: client_id, clientSecret: client_secret } = provider.ssoIdpProvider!.oidcConfig!
  const { clientId: client_id2, clientSecret: client_secret2 }
    = provider.ssoIdpProvider!.oauth2Config!
  const { certificate } = provider.ssoIdpProvider!.samlConfig!
  if (client_id)
    provider.ssoIdpProvider!.oidcConfig!.clientId = '[__HIDDEN__]'
  if (client_secret)
    provider.ssoIdpProvider!.oidcConfig!.clientSecret = '[__HIDDEN__]'
  if (client_id2)
    provider.ssoIdpProvider!.oauth2Config!.clientId = '[__HIDDEN__]'
  if (client_secret2)
    provider.ssoIdpProvider!.oauth2Config!.clientSecret = '[__HIDDEN__]'
  if (certificate)
    provider.ssoIdpProvider!.samlConfig!.certificate = '[__HIDDEN__]'
  return provider
}

const SystemSingleSignOn = () => {
  const { t } = useTranslation()
  const updateSsoType = useAuthenticationStore(s => s.updateSsoType)
  useEffect(() => {
    updateSsoType('dashboard')
  }, [updateSsoType])
  const { isPending: isUpdatingAuth, mutateAsync: saveAuthentication } = useUpdateAuthSettings()
  const { isFetching: isGettingSystemUserSettings, data: systemUserSettings } = useSystemUserSettings()
  const { isPending: isUpdatingSystemUserSettings, mutateAsync: updateSystemUserSettings } = useUpdateSystemUserSettings()

  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)

  // ensure at least one login method is enabled
  const validateLoginMethods = (ssoEnabled: boolean, emailPasswordEnabled: boolean) => {
    if (!ssoEnabled && !emailPasswordEnabled) {
      toast.error(t('atLeastOneLoginMethodRequired', { ns: 'loginSettings' }))
      return false
    }
    return true
  }

  const handleSignOnSwitch = (checked: boolean) => {
    if (isUpdatingAuth) return

    if (ssoSettings?.ssoIdpProvider!.protocol === '') {
      toast.error(t('noIdentityProvider', { ns: 'loginSettings' }))
      return
    }

    if (!validateLoginMethods(checked, systemUserSettings?.enableEmailPasswordLogin || false))
      return

    const newSSOSettings = {
      ...markProviderTokenAsHidden(ssoSettings!),
      ssoEnforced: checked,
    }

    saveAuthentication({
      ssoType: 'dashboard',
      ssoSettings: newSSOSettings,
    }).then(() => {
      toast.success(t('ssoUpdateSuccess', { ns: 'loginSettings' }))
    })
  }

  const handleRegisterSwitch = (checked: boolean) => {
    if (isGettingSystemUserSettings || isUpdatingSystemUserSettings)
      return
    updateSystemUserSettings({
      isAllowRegister: checked,
      enableEmailPasswordLogin: systemUserSettings?.enableEmailPasswordLogin,
    }).then(() => {
      toast.success(t('allowRegister.updateSuccess', { ns: 'loginSettings' }))
    }).catch(() => {
      toast.error(t('allowRegister.updateError', { ns: 'loginSettings' }))
    })
  }

  const handleEmailPasswordSwitch = (checked: boolean) => {
    if (isGettingSystemUserSettings || isUpdatingSystemUserSettings)
      return

    if (!validateLoginMethods(ssoSettings?.ssoEnforced || false, checked))
      return

    updateSystemUserSettings({
      isAllowRegister: systemUserSettings?.isAllowRegister,
      enableEmailPasswordLogin: checked,
    }).then(() => {
      toast.success(t('emailPasswordLogin.updateSuccess', { ns: 'loginSettings' }))
    }).catch(() => {
      toast.error(t('emailPasswordLogin.updateError', { ns: 'loginSettings' }))
    })
  }

  return (
    <Card className="w-full">
      <CardContent>
        <div className="mt-6 grid w-full items-center gap-4">
          <div className="flex items-center justify-between">
            <div>
              <Label className='mb-2'>{t('emailPasswordLogin.title', { ns: 'loginSettings' })}</Label>
              <p className="text-sm text-muted-foreground">
                {t('emailPasswordLogin.description', { ns: 'loginSettings' })}
              </p>
              <Link href={'/dashboard/password-policy'} className='flex items-center gap-1 text-sm font-normal text-primary' target='_self'>
                <LinkIcon className='h-3 w-3' />
                {t('passwordStrategy', { ns: 'loginSettings' })}
              </Link>
            </div>
            {(isGettingSystemUserSettings || isUpdatingSystemUserSettings)
              ? <div className='flex h-3 w-3 items-center justify-center'><Loading /></div>
              : <Switch
                disabled={isGettingSystemUserSettings || isUpdatingSystemUserSettings}
                checked={systemUserSettings?.enableEmailPasswordLogin ?? false}
                onCheckedChange={handleEmailPasswordSwitch}
              />}

          </div>
          <div className="flex items-center justify-between">
            <div>
              <Label className='mb-2'>{t('SSOEnforcement', { ns: 'loginSettings' })}</Label>
              <p className="text-sm text-muted-foreground">
                {t('SSOEnforcementDescription', { ns: 'loginSettings' })}
              </p>
            </div>
            {(isUpdatingAuth)
              ? <div className='flex h-3 w-3 items-center justify-center'><Loading /></div>
              : <Switch
                disabled={isUpdatingAuth}
                checked={ssoSettings?.ssoEnforced ?? false}
                onCheckedChange={handleSignOnSwitch}
              />}
          </div>
          <div>
            <div className="mt-1 grid gap-4 pl-6">
              <div className="flex flex-col space-y-1.5">
                <Label htmlFor="name" className='mb-2'>
                  {t('SSOIdentityProvider', { ns: 'authentication' })}
                </Label>
                <div className="flex w-full items-center">
                  {ssoSettings?.ssoIdpProvider?.protocol === '' && (
                    <NewIdentityProvider />
                  )}
                  {ssoSettings?.ssoIdpProvider?.protocol !== '' && (
                    <EditIdentityProvider />
                  )}
                </div>
              </div>
            </div>
            <div className="mt-3 grid gap-4 pl-6">
              <div className="flex items-center justify-between">
                <div>
                  <Label className='mb-2'>{t('allowRegister.title', { ns: 'loginSettings' })}</Label>
                  <p className="text-sm text-muted-foreground">
                    {t('allowRegister.description', { ns: 'loginSettings' })}
                  </p>
                </div>
                {(isGettingSystemUserSettings || isUpdatingSystemUserSettings)
                  ? <div className='flex h-3 w-3 items-center justify-center'><Loading /></div>
                  : <Switch
                    disabled={isGettingSystemUserSettings || isUpdatingSystemUserSettings}
                    checked={systemUserSettings?.isAllowRegister ?? false}
                    onCheckedChange={handleRegisterSwitch}
                  />}
              </div>
            </div>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

export default React.memo(SystemSingleSignOn)
