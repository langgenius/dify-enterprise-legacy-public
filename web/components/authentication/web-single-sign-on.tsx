'use client'
import React, { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'
import { useDebounceFn } from 'ahooks'
import { HelpCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '../ui/tooltip'
import NewIdentityProvider from './new-identity-provider'
import EditIdentityProvider from './edit-identity-provider'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import type { SSOSettings } from '@/server/api/enterprise'
import { useUpdateAuthSettings } from '@/services/authentication'
import { useAuthenticationStore } from './store'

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

const WebSingleSignOn = () => {
  const { t } = useTranslation()
  const updateSsoType = useAuthenticationStore(s => s.updateSsoType)
  useEffect(() => {
    updateSsoType('web')
  }, [updateSsoType])
  const { mutateAsync: saveAuthentication } = useUpdateAuthSettings()

  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)
  const [timeoutDraft, setTimeoutDraft] = useState<string>()
  const timeoutValue = timeoutDraft ?? String(ssoSettings?.sessionTimeout ?? 0)

  const webSignOnSwitch = (checked: boolean) => {
    if (ssoSettings?.ssoIdpProvider!.protocol === '') {
      toast.error(t('noIdentityProvider', { ns: 'authentication' }))
      return
    }
    const newSSOSettings = {
      ...markProviderTokenAsHidden(ssoSettings!),
      ssoEnforced: checked,
    }

    saveAuthentication({
      ssoType: 'web',
      ssoSettings: newSSOSettings,
    }).then(() => {
      toast.success(t('application.updateSuccess', { ns: 'authentication' }))
    })
  }

  const { run: webSessionTimeoutChange } = useDebounceFn(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      if (ssoSettings?.ssoIdpProvider!.protocol === '') {
        toast.error(t('noIdentityProvider', { ns: 'authentication' }))
        return
      }

      const sessionTimeout = Number.parseInt(e.target.value)

      if (sessionTimeout < 1 || Number.isNaN(sessionTimeout)) {
        toast.error(t('sessionTimeoutMustGreaterThanZero', { ns: 'authentication' }))
        return
      }

      const newSSOSettings = {
        ...markProviderTokenAsHidden(ssoSettings!),
        sessionTimeout,
      }

      saveAuthentication({
        ssoType: 'web',
        ssoSettings: newSSOSettings,
      }).then(() => {
        setTimeoutDraft(undefined)
        toast.success(t('application.updateSuccess', { ns: 'authentication' }))
      })
    },
    { wait: 1000 },
  )

  const handleTimeoutChange = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
    setTimeoutDraft(e.target.value)
    webSessionTimeoutChange(e)
  }, [webSessionTimeoutChange])

  return (
    <Card className="w-full">
      <CardHeader>
        <CardTitle>{t('application.title', { ns: 'authentication' })}</CardTitle>
      </CardHeader>
      <CardContent>
        <div>
          <div className="flex items-center justify-between">
            <div>
              <Label className='mb-2'>{t('application.enterpriseSSO', { ns: 'authentication' })}</Label>
              <p className="text-sm text-muted-foreground">
                {t('application.enterpriseSSOTip', { ns: 'authentication' })}
              </p>
            </div>
          </div>
          <div className="mt-6 grid w-full items-center gap-4 pl-6">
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
            <div className="flex flex-col space-y-1.5">
              <Label htmlFor="framework" className='mb-2'>
                {t('SSOEnforcement', { ns: 'authentication' })}
              </Label>
              <div
                className="flex items-center px-4"
              >
                <div className="flex h-9 flex-1 items-center">
                  <div className="flex items-center space-x-2">
                    <span className="text-sm text-muted-foreground">
                      {t('application.enforcementDescription', { ns: 'authentication' },
                      )}
                    </span>
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <div className="flex h-6 w-6 items-center justify-center">
                          <HelpCircle className="h-4 w-4 text-muted-foreground" />
                        </div>
                      </TooltipTrigger>
                      <TooltipContent>
                        <Card>
                          <CardHeader>
                            <CardTitle>
                              {t('application.tooltip.title', { ns: 'authentication' },
                              )}
                            </CardTitle>
                          </CardHeader>
                          <CardContent>
                            <span
                              dangerouslySetInnerHTML={{
                                __html: t('application.tooltip.message', { ns: 'authentication' },
                                ) as string,
                              }}
                            ></span>
                          </CardContent>
                        </Card>
                      </TooltipContent>
                    </Tooltip>
                  </div>
                </div>
                <div className="ml-4 flex shrink-0 items-center">
                  <Switch
                    checked={ssoSettings?.ssoEnforced ?? false}
                    onCheckedChange={webSignOnSwitch}
                  />
                </div>
              </div>
            </div>
            <div className="flex flex-col space-y-1.5">
              <Label htmlFor="framework" className='mb-2'>
                {t('sessionTimeout', { ns: 'authentication' })}
              </Label>
              <div className="flex space-x-1.5">
                <Input
                  type="number"
                  value={timeoutValue}
                  onChange={handleTimeoutChange}
                />
              </div>
            </div>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

export default React.memo(WebSingleSignOn)
