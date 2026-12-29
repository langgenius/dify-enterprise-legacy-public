'use client'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Textarea } from '@/components/ui/textarea'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { useClusterInfo, useUpdateLicense, useUpdateOfflineCode } from '@/services/license'
import { toast } from 'sonner'
import { LicenseVerifyModeEnum } from '@/types/license'
import { useForm } from '@tanstack/react-form'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Label } from '@/components/ui/label'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'
import CopyToClipboard from '@/components/copy-to-clipboard'

type ActiveLicenseFormProps = {
  onSubmit: () => void
  onCancel: () => void
}

type FormValues = {
  type: LicenseVerifyModeEnum
  code: string
}

const ActiveLicenseForm = ({ onSubmit, onCancel }: ActiveLicenseFormProps) => {
  const { t } = useTranslation()

  const { isPending: onlineUpdateLoading, mutateAsync: onlineUpdate } = useUpdateLicense()
  const { isPending: offlineUpdateLoading, mutateAsync: offlineUpdate } = useUpdateOfflineCode()
  const { data: clusterInfo } = useClusterInfo()

  const activate = async (value: FormValues) => {
    if (value.type === LicenseVerifyModeEnum.OFFLINE)
      await offlineUpdate({ offlineCode: value.code })
    else
      await onlineUpdate({ licenseId: value.code })
  }

  const formSchema = z.object({
    type: z.enum(LicenseVerifyModeEnum),
    code: z.string().trim().min(1, t('add.licenseIdRequired', { ns: 'license' }) as string),
  })

  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      type: LicenseVerifyModeEnum.ONLINE,
      code: '',
    },
    onSubmit: async ({ value }) => {
      try {
        await activate(value)
        toast.success(t('add.success', { ns: 'license' }))
        Form.reset()
        onSubmit()
      }
      catch {
        // Errors are surfaced as a toast by the shared fetch layer.
      }
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        Form.handleSubmit()
      }} className='space-y-8'>
      <FieldGroup>
        <Form.Field
          name="type"
          children={(field) => {
            const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
            return <Field data-invalid={isInvalid}>
              <FieldLabel>{t('add.activeType', { ns: 'license' })}</FieldLabel>
              <FieldContent>
                <RadioGroup className='flex items-center space-x-3'
                  value={field.state.value}
                  onValueChange={(v) => {
                    Form.resetField('code')
                    field.handleChange(v as LicenseVerifyModeEnum)
                  }}>
                  <div className="flex items-center space-y-0 space-x-3">
                    <RadioGroupItem value={LicenseVerifyModeEnum.ONLINE} id="online" />
                    <Label htmlFor="online" className="font-normal">
                      {t('add.online', { ns: 'license' })}
                    </Label>
                  </div>
                  <div className="flex items-center space-y-0 space-x-3">
                    <RadioGroupItem value={LicenseVerifyModeEnum.OFFLINE} id="offline" />
                    <Label htmlFor="offline" className="font-normal">
                      {t('add.offline', { ns: 'license' })}
                    </Label>
                  </div>
                </RadioGroup>
              </FieldContent>
            </Field>
          }}
        />
        <Form.Subscribe selector={s => [s.values.type]} children={([type]) => {
          if (type === LicenseVerifyModeEnum.ONLINE) {
            return <Form.Field name="code" children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return <Field data-invalid={isInvalid}>
                <FieldLabel>{t('add.licenseId', { ns: 'license' })}</FieldLabel>
                <FieldContent>
                  <Input
                    placeholder={t('add.licenseIdPlaceholder', { ns: 'license' }) as string}
                    value={field.state.value}
                    onChange={(e) => {
                      field.handleChange(e.target.value)
                    }}
                  />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </FieldContent>
              </Field>
            }}
            />
          }
          return <>
            <Field>
              <FieldLabel>{t('add.clusterId', { ns: 'license' })}</FieldLabel>
              <FieldContent>
                <div className='flex items-center gap-2'>
                  <HoverCard>
                    <HoverCardTrigger asChild>
                      <p className='inline-block w-[360px] overflow-hidden break-all text-ellipsis whitespace-nowrap text-muted-foreground'>{clusterInfo?.clusterId ?? '-'}</p>
                    </HoverCardTrigger>
                    <HoverCardContent className='w-auto'>{clusterInfo?.clusterId ?? '-'}</HoverCardContent>
                  </HoverCard>
                  <CopyToClipboard value={clusterInfo?.clusterId} />
                </div>
              </FieldContent>
            </Field>
            <Form.Field name="code" children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return <Field data-invalid={isInvalid}>
                <FieldLabel>{t('add.offlineCode', { ns: 'license' })}</FieldLabel>
                <FieldContent>
                  <Textarea className='max-h-36' rows={4} placeholder={t('add.offlineCodePlaceholder', { ns: 'license' }) as string}
                    value={field.state.value}
                    onChange={(e) => {
                      field.handleChange(e.target.value)
                    }} />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </FieldContent>
              </Field>
            }}
            />
          </>
        }} />
      </FieldGroup>
      <DialogFooter>
        <Button type='reset' variant='secondary' onClick={() => {
          Form.reset()
          onCancel()
        }}>{t('cancel', { ns: 'common' })}</Button>
        <Button disabled={onlineUpdateLoading || offlineUpdateLoading} loading={onlineUpdateLoading || offlineUpdateLoading} type='submit'>{t('activate', { ns: 'common' })}</Button>
      </DialogFooter>
    </form>
  )
}

export default ActiveLicenseForm
