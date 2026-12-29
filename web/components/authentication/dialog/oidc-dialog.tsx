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

type OIDCProviderDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const OIDCProviderDialog: FC<OIDCProviderDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { isPending: loading, mutateAsync: updateAuthSettings } = useUpdateAuthSettings()
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)
  const ssoType = useAuthenticationStore(s => s.ssoType)
  const oidcCallbackUrl = useAuthenticationStore(s => s.oidcCallbackUrl)
  const membersOidcCallbackUrl = useAuthenticationStore(s => s.memberOidcCallbackUrl)
  const dashboardSsoOidcCallbackUrl = useAuthenticationStore(s => s.dashboardSsoOidcCallbackUrl)
  const formSchema = z.object({
    issuerUrl: z
      .url(t('OIDCDialog.issuerURLRequired', { ns: 'authentication' }))
      .trim(),
    clientId: z
      .string()
      .min(1, {
        message: t('OIDCDialog.clientIDRequired', { ns: 'authentication' }),
      })
      .trim(),
    clientSecret: z
      .string()
      .min(1, {
        message: t('OIDCDialog.clientSecretRequired', { ns: 'authentication' }),
      })
      .trim(),
    enablePkce: z.boolean(),
  })
  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      issuerUrl: ssoSettings?.ssoIdpProvider?.oidcConfig?.issuerUrl,
      clientId: ssoSettings?.ssoIdpProvider?.oidcConfig?.clientId,
      clientSecret: ssoSettings?.ssoIdpProvider?.oidcConfig?.clientSecret,
      enablePkce: ssoSettings?.ssoIdpProvider?.oidcConfig?.enablePkce || false,
    },
    onSubmit: async ({ value }) => {
      const newSSOSettings = {
        ...ssoSettings,
      } as Required<SSOSettings>

      newSSOSettings.ssoIdpProvider!.protocol = 'oidc'
      newSSOSettings.ssoIdpProvider!.provider = 'custom'
      newSSOSettings.ssoIdpProvider!.oidcConfig!.issuerUrl = value.issuerUrl
      newSSOSettings.ssoIdpProvider!.oidcConfig!.clientId
        = shouldUseHiddenValue(
          value.clientId || '',
          ssoSettings!.ssoIdpProvider!.oidcConfig!.clientId!,
        )
      newSSOSettings.ssoIdpProvider!.oidcConfig!.clientSecret
        = shouldUseHiddenValue(
          value.clientSecret || '',
          ssoSettings!.ssoIdpProvider!.oidcConfig!.clientSecret!,
        )
      newSSOSettings.ssoIdpProvider!.oidcConfig!.enablePkce = value.enablePkce

      await updateAuthSettings({
        ssoType,
        ssoSettings: newSSOSettings,
      })
      setOpen(false)
      toast.success(t('OIDCDialog.updated', { ns: 'authentication' }))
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
        <DialogContent className="sm:max-w-[640px]">
          <DialogHeader>
            <DialogTitle>{t('OIDCDialog.title', { ns: 'authentication' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <form onSubmit={(e) => {
            e.preventDefault()
            Form.handleSubmit()
          }} className="space-y-8">
            <FieldGroup>
              <Form.Field
                name="issuerUrl"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('OIDCDialog.issuerURL', { ns: 'authentication' })}</FieldLabel>
                      <FieldDescription>{t('OIDCDialog.issuerURLDescription', { ns: 'authentication' })}</FieldDescription>
                      <Input value={field.state.value} onChange={e => field.handleChange(e.target.value)} placeholder="https://id.mydomain.com" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="clientId"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('OIDCDialog.clientID', { ns: 'authentication' })}</FieldLabel>
                      <FieldDescription>{t('OIDCDialog.clientDescription', { ns: 'authentication' })}</FieldDescription>
                      <Input value={field.state.value} onChange={e => field.handleChange(e.target.value)} placeholder={t('OIDCDialog.clientIDPlaceholder', { ns: 'authentication' })} />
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
                      <FieldLabel>{t('OIDCDialog.clientSecret', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value} onChange={e => field.handleChange(e.target.value)} placeholder={t('OIDCDialog.clientSecretPlaceholder', { ns: 'authentication' })} />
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
                      <FieldLabel>{t('OIDCDialog.enablePkce', { ns: 'authentication' })}</FieldLabel>
                      <div className="flex items-center justify-between gap-2">
                        <FieldDescription>{t('OIDCDialog.enablePkceDescription', { ns: 'authentication' })}</FieldDescription>
                        <Switch checked={field.state.value} onCheckedChange={v => field.handleChange(v)} />
                      </div>
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Field>
                <FieldLabel>
                  {t('OIDCDialog.callbackURL', { ns: 'authentication' })}
                </FieldLabel>
                {
                  ssoType === 'web' && <>
                    <FieldDescription>
                      {t('OIDCDialog.webAppCallbackURL', { ns: 'authentication' })}
                    </FieldDescription>
                    <FieldDescription>{oidcCallbackUrl}</FieldDescription>
                  </>
                }
                {ssoType === 'user' && <>
                  <FieldDescription>
                    {t('OIDCDialog.workspaceCallbackURL', { ns: 'authentication' })}
                  </FieldDescription>
                  <FieldDescription>{oidcCallbackUrl}</FieldDescription>
                  <FieldDescription>
                    {t('OIDCDialog.webAppCallbackURL', { ns: 'authentication' })}
                  </FieldDescription>
                  <FieldDescription>{membersOidcCallbackUrl}</FieldDescription>
                </>}
                {ssoType === 'dashboard' && <>
                  <FieldDescription>
                    {t('OIDCDialog.dashboardCallbackURL', { ns: 'loginSettings' })}
                  </FieldDescription>
                  <FieldDescription>{dashboardSsoOidcCallbackUrl}</FieldDescription>
                </>
                }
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

export default React.memo(OIDCProviderDialog)
