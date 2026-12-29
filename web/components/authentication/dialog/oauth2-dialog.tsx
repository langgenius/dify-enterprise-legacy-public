'use client'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { shouldUseHiddenValue } from '@/lib/utils'
import type { SSOSettings } from '@/server/api/enterprise'
import { useUpdateAuthSettings } from '@/services/authentication'
import type { FC } from 'react'
import React from 'react'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { useAuthenticationStore } from '../store'
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'

type OAuth2ProviderDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const OAuth2ProviderDialog: FC<OAuth2ProviderDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()

  const { isPending: loading, mutateAsync: updateAuthSettings } = useUpdateAuthSettings()
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)
  const ssoType = useAuthenticationStore(s => s.ssoType)
  const oauth2CallbackUrl = useAuthenticationStore(s => s.oauth2CallbackUrl)
  const membersOauth2CallbackUrl = useAuthenticationStore(s => s.memberOauth2CallbackUrl)
  const dashboardSsoOauth2CallbackUrl = useAuthenticationStore(s => s.dashboardSsoOauth2CallbackUrl)

  const formSchema = z.object({
    clientId: z
      .string()
      .min(1, {
        message: t('oauthDialog.clientIDRequired', { ns: 'authentication' }),
      })
      .trim(),
    clientSecret: z
      .string()
      .min(1, {
        message: t('oauthDialog.clientSecretRequired', { ns: 'authentication' }),
      })
      .trim(),
    authUrl: z
      .url(t('oauthDialog.authURLRequired', { ns: 'authentication' }))
      .trim(),
    tokenUrl: z
      .url(t('oauthDialog.tokenURLRequired', { ns: 'authentication' }))
      .trim(),
    userinfoUrl: z
      .url(t('oauthDialog.userInfoURLRequired', { ns: 'authentication' }))
      .trim(),
    scopes: z
      .string()
      .trim()
      .min(1, {
        message: t('oauthDialog.scopesRequired', { ns: 'authentication' }),
      }),
    enablePkce: z.boolean(),
  })

  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      clientId: ssoSettings?.ssoIdpProvider?.oauth2Config?.clientId,
      clientSecret: ssoSettings?.ssoIdpProvider?.oauth2Config?.clientSecret,
      authUrl: ssoSettings?.ssoIdpProvider?.oauth2Config?.authUrl,
      tokenUrl: ssoSettings?.ssoIdpProvider?.oauth2Config?.tokenUrl,
      userinfoUrl: ssoSettings?.ssoIdpProvider?.oauth2Config?.userinfoUrl,
      scopes:
        ssoSettings?.ssoIdpProvider?.oauth2Config?.scopes
        || 'openid,profile,email',
      enablePkce: ssoSettings?.ssoIdpProvider?.oauth2Config?.enablePkce || false,
    },
    onSubmit: async ({ value }) => {
      const newSSOSettings = {
        ...ssoSettings,
      } as Required<SSOSettings>

      newSSOSettings.ssoIdpProvider!.protocol = 'oauth2'
      newSSOSettings.ssoIdpProvider!.provider = 'custom'
      newSSOSettings.ssoIdpProvider!.oauth2Config!.clientId
        = shouldUseHiddenValue(
          value.clientId || '',
          ssoSettings!.ssoIdpProvider!.oauth2Config!.clientId!,
        )
      newSSOSettings!.ssoIdpProvider!.oauth2Config!.clientSecret
        = shouldUseHiddenValue(
          value.clientSecret || '',
          ssoSettings!.ssoIdpProvider!.oauth2Config!.clientSecret!,
        )
      newSSOSettings.ssoIdpProvider!.oauth2Config!.authUrl = value.authUrl
      newSSOSettings.ssoIdpProvider!.oauth2Config!.tokenUrl = value.tokenUrl
      newSSOSettings.ssoIdpProvider!.oauth2Config!.userinfoUrl
        = value.userinfoUrl
      newSSOSettings.ssoIdpProvider!.oauth2Config!.scopes = value.scopes
      newSSOSettings.ssoIdpProvider!.oauth2Config!.enablePkce = value.enablePkce

      await updateAuthSettings({
        ssoType,
        ssoSettings: newSSOSettings,
      })
      setOpen(false)
      toast.success(t('oauthDialog.updated', { ns: 'authentication' }))
    },
  })

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          setOpen(isOpen)
        }}
      >
        <DialogContent className="max-h-[80vh] overflow-y-auto sm:max-w-[640px]">
          <DialogHeader>
            <DialogTitle>{t('oauthDialog.title', { ns: 'authentication' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <form onSubmit={(e) => {
            e.preventDefault()
            Form.handleSubmit()
          }} className="space-y-8">
            <FieldGroup>
              <Form.Field
                name="clientId"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.clientID', { ns: 'authentication' })}</FieldLabel>
                      <FieldDescription>{t('oauthDialog.clientDescription', { ns: 'authentication' })}</FieldDescription>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder={t('oauthDialog.clientIDPlaceholder', { ns: 'authentication' })} />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="clientSecret"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.clientSecret', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder={t('oauthDialog.clientSecretPlaceholder', { ns: 'authentication' })} />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="authUrl"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.authURL', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder="https://xxx/oauth2/v2.0/authorize" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="tokenUrl"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.tokenURL', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder="https://xxx/oauth2/v2.0/token" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="userinfoUrl"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.userInfoURL', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder="https:/xxx/oauth2/v2.0/userInfo" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="scopes"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.scopes', { ns: 'authentication' })}</FieldLabel>
                      <FieldDescription>{t('oauthDialog.scopesDescription', { ns: 'authentication' })}</FieldDescription>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder="openid,profile,email" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="enablePkce"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('oauthDialog.enablePkce', { ns: 'authentication' })}</FieldLabel>
                      <div className="flex items-center justify-between gap-2">
                        <FieldDescription>{t('oauthDialog.enablePkceDescription', { ns: 'authentication' })}</FieldDescription>
                        <Switch checked={field.state.value} onCheckedChange={v => field.handleChange(v)} />
                      </div>
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Field>
                <FieldContent>
                  <FieldLabel>{t('oauthDialog.callbackURL', { ns: 'authentication' })}</FieldLabel>
                  {
                    ssoType === 'web' && <>
                      <FieldDescription>
                        {t('oauthDialog.webAppCallbackURL', { ns: 'authentication' })}
                      </FieldDescription>
                      <FieldDescription>{oauth2CallbackUrl}</FieldDescription>
                    </>
                  }
                  {ssoType === 'user' && <>
                    <FieldDescription>
                      {t('oauthDialog.workspaceCallbackURL', { ns: 'authentication' })}
                    </FieldDescription>
                    <FieldDescription>{oauth2CallbackUrl}</FieldDescription>
                    <FieldDescription>
                      {t('oauthDialog.webAppCallbackURL', { ns: 'authentication' })}
                    </FieldDescription>
                    <FieldDescription>{membersOauth2CallbackUrl}</FieldDescription>
                  </>}
                  {ssoType === 'dashboard' && <>
                    <FieldDescription>
                      {t('oauthDialog.dashboardCallbackURL', { ns: 'loginSettings' })}
                    </FieldDescription>
                    <FieldDescription>{dashboardSsoOauth2CallbackUrl}</FieldDescription>
                  </>}
                </FieldContent>
              </Field>
              <DialogFooter>
                <DialogClose asChild>
                  <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
                </DialogClose>
                <Form.Subscribe
                  selector={s => [s.canSubmit, s.isSubmitting]}
                  children={([canSubmit, isSubmitting]) => (
                    <Button disabled={!canSubmit || isSubmitting} loading={isSubmitting} type="submit">
                      {t('save', { ns: 'common' })}
                    </Button>
                  )} />
              </DialogFooter>
            </FieldGroup>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(OAuth2ProviderDialog)
