'use client'
import React, { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import NewIdentityProvider from './new-identity-provider'
import EditIdentityProvider from './edit-identity-provider'
import { Switch } from '@/components/ui/switch'
import {
  useLoginTypes,
  useUpdateAuthSettings,
  useUpdateLoginTypes,
} from '@/services/authentication'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Input } from '@/components/ui/input'
import type { SSOSettings } from '@/server/api/enterprise'
import { useGlobalStore } from '@/context/global-context'
import { useAuthenticationStore } from './store'
import { Tooltip, TooltipContent, TooltipTrigger } from '../ui/tooltip'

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

const UserSingleSignOn = () => {
  const { t } = useTranslation()
  const updateSsoType = useAuthenticationStore(s => s.updateSsoType)
  useEffect(() => {
    updateSsoType('user')
  }, [updateSsoType])
  const { data: authMethods } = useLoginTypes()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const { mutateAsync: updateLoginTypes } = useUpdateLoginTypes()
  const { mutateAsync: updateAuthSettings } = useUpdateAuthSettings()
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)
  const [timeoutDraft, setTimeoutDraft] = useState<string>()
  const timeoutValue = timeoutDraft ?? String(ssoSettings?.sessionTimeout ?? 0)

  const emailAndPasswordSwitch = (checked: boolean) => {
    updateLoginTypes({
      ...authMethods,
      enableEmailPasswordLogin: checked,
    }).then(() => {
      toast.success(t('workspace.updateSuccess', {
        ns: 'authentication',
      }))
    })
  }
  const emailAndVerificationCodeSwitch = (checked: boolean) => {
    updateLoginTypes({
      ...authMethods,
      enabledEmailCodeLogin: checked,
    }).then(() => {
      toast.success(t('workspace.updateSuccess', {
        ns: 'authentication',
      }))
    })
  }
  const allowRegisterSwitch = (checked: boolean) => {
    updateLoginTypes({
      ...authMethods,
      isAllowRegister: checked,
    }).then(() => {
      toast.success(t('workspace.updateSuccess', {
        ns: 'authentication',
      }))
    })
  }
  const allowCreateWorkspaceSwitch = (checked: boolean) => {
    updateLoginTypes({
      ...authMethods,
      isAllowCreateWorkspace: checked,
    }).then(() => {
      toast.success(t('workspace.updateSuccess', {
        ns: 'authentication',
      }))
    })
  }

  const userSignOnSwitch = (checked: boolean) => {
    if (ssoSettings?.ssoIdpProvider?.protocol === '') {
      toast.error(t('noIdentityProvider', { ns: 'authentication' }))
      return
    }

    const newSSOSettings = {
      ...markProviderTokenAsHidden(ssoSettings!),
      ssoEnforced: checked,
    }

    updateAuthSettings({
      ssoType: 'user',
      ssoSettings: newSSOSettings,
    }).then(() => {
      toast.success(t('workspace.updateSuccess', {
        ns: 'authentication',
      }))
    })
  }

  const { run: userSessionTimeoutChange } = useDebounceFn(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      if (ssoSettings?.ssoIdpProvider?.protocol === '') {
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

      updateAuthSettings({
        ssoType: 'user',
        ssoSettings: newSSOSettings,
      }).then(() => {
        setTimeoutDraft(undefined)
        toast.success(t('workspace.updateSuccess', {
          ns: 'authentication',
        }))
      })
    },
    { wait: 1000 },
  )

  const handleTimeoutChange = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
    setTimeoutDraft(e.target.value)
    userSessionTimeoutChange(e)
  }, [userSessionTimeoutChange])

  return (
    <>
      <Card className="w-full">
        <CardHeader>
          <CardTitle>{t('methodsTitle', { ns: 'authentication' })}</CardTitle>
        </CardHeader>
        <CardContent>
          <div>
            <div className="grid w-full items-center gap-4">
              <div className="flex items-center justify-between">
                <div>
                  <Label className='mb-2'>{t('workspace.emailAndPassword', {
                    ns: 'authentication',
                  })}</Label>
                  <p className="text-sm text-muted-foreground">
                    {t('workspace.emailAndPasswordTip', {
                      ns: 'authentication',
                    })}
                  </p>
                </div>
                <Switch
                  checked={authMethods?.enableEmailPasswordLogin ?? false}
                  onCheckedChange={emailAndPasswordSwitch}
                />
              </div>
              <div className="flex items-center justify-between">
                <div>
                  <Label className='mb-2'>
                    {t('workspace.emailAndVerificationCode', {
                      ns: 'authentication',
                    })}
                  </Label>
                  <p className="text-sm text-muted-foreground">
                    {t('workspace.emailAndVerificationCodeTip', {
                      ns: 'authentication',
                    })}
                  </p>
                </div>
                <Switch
                  checked={authMethods?.enabledEmailCodeLogin ?? false}
                  onCheckedChange={emailAndVerificationCodeSwitch}
                />
              </div>
              <div>
                <div className="flex items-center justify-between">
                  <div>
                    <Label className='mb-2'>{t('workspace.enterpriseSSO', {
                      ns: 'authentication',
                    })}</Label>
                    <p className="text-sm text-muted-foreground">
                      {t('workspace.enterpriseSSOTip', {
                        ns: 'authentication',
                      })}
                    </p>
                  </div>
                </div>
                <div className="mt-6 grid gap-4 pl-6">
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
                    <ul
                      role="list"
                      className="divide-y divide-gray-100 rounded-md border border-gray-200"
                    >
                      <li className="flex h-9 items-center justify-between pr-5 pl-4">
                        <div className="flex grow items-center">
                          <p className="text-sm text-muted-foreground">
                            {t('workspace.enforcementDescription', { ns: 'authentication' },
                            )}
                          </p>
                        </div>
                        <div className="ml-4 flex shrink-0 items-center">
                          <Switch
                            checked={ssoSettings?.ssoEnforced ?? false}
                            onCheckedChange={userSignOnSwitch}
                          />
                        </div>
                      </li>
                    </ul>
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
            </div>
          </div>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('workspace.title', {
            ns: 'authentication',
          })}</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="mb-4 flex items-center justify-between">
            <div>
              <Label className='mb-2'>{t('workspace.allowRegister', {
                ns: 'authentication',
              })}</Label>
              <p className="text-sm text-muted-foreground">
                {t('workspace.allowRegisterTip', {
                  ns: 'authentication',
                })}
              </p>
            </div>
            {scimSettings.enabled && <Tooltip>
              <TooltipTrigger asChild>
                <div>
                  <Switch disabled checked={false} />
                </div>
              </TooltipTrigger>
              <TooltipContent>{t('workspace.notAllowRegisterTip', {
                ns: 'authentication',
              })}</TooltipContent>
            </Tooltip>}
            {!scimSettings.enabled && <Switch disabled={scimSettings?.enabled}
              checked={authMethods?.isAllowRegister ?? false}
              onCheckedChange={allowRegisterSwitch}
            />}
          </div>
          <div className="flex items-center justify-between">
            <div>
              <Label className='mb-2'>
                {t('workspace.allowCreateWorkspace', {
                  ns: 'authentication',
                })}
              </Label>
              <p className="text-sm text-muted-foreground">
                {t('workspace.allowCreateWorkspaceTip', {
                  ns: 'authentication',
                })}
              </p>
            </div>
            <Switch
              checked={authMethods?.isAllowCreateWorkspace ?? false}
              onCheckedChange={allowCreateWorkspaceSwitch}
            />
          </div>
        </CardContent>
      </Card>
    </>
  )
}

export default React.memo(UserSingleSignOn)
