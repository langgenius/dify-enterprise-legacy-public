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
import { Textarea } from '@/components/ui/textarea'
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

type SAMLProviderDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

const SAMLProviderDialog: FC<SAMLProviderDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { mutateAsync: saveAuthSettings } = useUpdateAuthSettings()
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)
  const ssoType = useAuthenticationStore(s => s.ssoType)
  const samlAcsUrl = useAuthenticationStore(s => s.samlAcsUrl)
  const membersSamlAcsUrl = useAuthenticationStore(s => s.memberSamlAcsUrl)
  const dashboardSsoSamlAcsUrl = useAuthenticationStore(s => s.dashboardSsoSamlAcsUrl)
  const formSchema = z.object({
    idpSsoUrl: z
      .url(t('SAMLDialog.urlRequired', { ns: 'authentication' }))
      .trim(),
    idpCert: z
      .string()
      .min(1, {
        message: t('SAMLDialog.certificateRequired', { ns: 'authentication' }),
      })
      .trim(),
  })

  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      idpSsoUrl: ssoSettings?.ssoIdpProvider?.samlConfig?.idpSsoUrl,
      idpCert: ssoSettings?.ssoIdpProvider?.samlConfig?.certificate,
    },
    onSubmit: async ({ value }) => {
      const isCertificateUpdated
        = shouldUseHiddenValue(
          value.idpCert || '',
          ssoSettings!.ssoIdpProvider!.samlConfig!.certificate!,
        ) !== '[__HIDDEN__]'

      if (
        isCertificateUpdated
        && !(value.idpCert || '').includes('-----BEGIN CERTIFICATE-----')
      ) {
        toast.error(t('SAMLDialog.invalidX509Format', { ns: 'authentication' }))
        return
      }

      const newSSOSettings = {
        ...ssoSettings,
      } as Required<SSOSettings>

      newSSOSettings.ssoIdpProvider!.protocol = 'saml'
      newSSOSettings.ssoIdpProvider!.provider = 'custom'
      newSSOSettings.ssoIdpProvider!.samlConfig!.idpSsoUrl = value.idpSsoUrl
      newSSOSettings.ssoIdpProvider!.samlConfig!.certificate
        = shouldUseHiddenValue(
          value.idpCert || '',
          ssoSettings!.ssoIdpProvider!.samlConfig!.certificate!,
        )
      await saveAuthSettings({
        ssoType,
        ssoSettings: newSSOSettings,
      })
      setOpen(false)
      toast.success(t('SAMLDialog.updated', { ns: 'authentication' }))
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
            <DialogTitle>{t('SAMLDialog.title', { ns: 'authentication' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <form onSubmit={(e) => {
            e.preventDefault()
            Form.handleSubmit()
          }} className="space-y-8">
            <FieldGroup>
              <Form.Field
                name="idpSsoUrl"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('SAMLDialog.ssoUrl', { ns: 'authentication' })}</FieldLabel>
                      <Input value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                        placeholder={t('SAMLDialog.ssoUrlPlaceholder', { ns: 'authentication' },
                        )} />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="idpCert"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('SAMLDialog.X509Title', { ns: 'authentication' })}</FieldLabel>
                      <FieldDescription>{t('SAMLDialog.X509Description', { ns: 'authentication' })}</FieldDescription>
                      <Textarea value={field.state.value} onChange={e => field.handleChange(e.target.value)} className="h-64 resize-none" placeholder="-----BEGIN CERTIFICATE-----" />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />

              <FieldLabel>
                {t('SAMLDialog.ACSURL', { ns: 'authentication' })}
              </FieldLabel>
              {
                ssoType === 'web' && <>
                  <FieldDescription>
                    {t('SAMLDialog.webAppACSURL', { ns: 'authentication' })}
                  </FieldDescription>
                  <FieldDescription>{samlAcsUrl}</FieldDescription>
                </>
              }
              {ssoType === 'user' && <>
                <FieldDescription>
                  {t('SAMLDialog.workspaceACSURL', { ns: 'authentication' })}
                </FieldDescription>
                <FieldDescription>{samlAcsUrl}</FieldDescription>
                <FieldDescription>
                  {t('SAMLDialog.webAppACSURL', { ns: 'authentication' })}
                </FieldDescription>
                <FieldDescription>{membersSamlAcsUrl}</FieldDescription>
              </>}
              {
                ssoType === 'dashboard' && <>
                  <FieldDescription>
                    {t('SAMLDialog.dashboardACSURL', { ns: 'loginSettings' })}
                  </FieldDescription>
                  <FieldDescription>{dashboardSsoSamlAcsUrl}</FieldDescription>
                </>
              }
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

export default React.memo(SAMLProviderDialog)
