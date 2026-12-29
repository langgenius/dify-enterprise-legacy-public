'use client'

import type { LucideIcon } from 'lucide-react'
import { Box, Check, Info, Share2 } from 'lucide-react'
import { useEffect, useMemo } from 'react'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import Loading from '@/components/loading'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { useLicense } from '@/services/license'
import type { EnvironmentMode } from '@/services/environments'
import {
  useCreateEnvironment,
  useEnvironmentCapabilities,
} from '@/services/environments'
import { CpuQuotaField } from './cpu-quota-field'
import { formatMillicores, parseCpuInput, requireCpuInput } from './cpu'
import { MaxMemoryField } from './max-memory-field'
import { checkMemoryFloor, parseMaxMemoryMib } from './runner-memory'

type CreateEnvironmentDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

type FormValues = {
  displayName: string
  description: string
  mode: EnvironmentMode
  cpuPool: string
  maxMemoryMib: string
  namespace: string
}

export function CreateEnvironmentDialog({ open, onOpenChange }: CreateEnvironmentDialogProps) {
  const { t } = useTranslation('environment')
  const capabilitiesQuery = useEnvironmentCapabilities(open)
  const licenseQuery = useLicense(open)
  const createEnvironment = useCreateEnvironment()
  const capabilities = capabilitiesQuery.data
  const quota = licenseQuery.data?.license?.limits?.environmentCpuQuota
  const supportedModes = useMemo(() => capabilities?.supportedModes ?? [], [capabilities?.supportedModes])
  const used = quota?.usedMillicores
  const limit = quota?.limitMillicores
  const available = used === undefined || limit === undefined ? undefined : Math.max(0, limit - used)
  const cpuQuota = quota === undefined || used === undefined || limit === undefined || available === undefined
    ? undefined
    : {
      used,
      limit,
      available,
    }
  const loading = capabilitiesQuery.isLoading || licenseQuery.isLoading

  const schema = useMemo(() => z.object({
    displayName: z.string().trim().min(2, t('validation.name')),
    description: z.string(),
    mode: z.custom<EnvironmentMode>(mode => supportedModes.includes(mode as EnvironmentMode), t('validation.mode')),
    cpuPool: z.string(),
    maxMemoryMib: z.string(),
    namespace: z.string(),
  }).superRefine((value, ctx) => {
    const cpuMillicores = parseCpuInput(value.cpuPool)
    if (cpuMillicores === undefined) {
      ctx.addIssue({
        code: 'custom',
        path: ['cpuPool'],
        message: t('validation.cpuPositive'),
      })
      return
    }
    if (available === undefined || cpuMillicores > available) {
      ctx.addIssue({
        code: 'custom',
        path: ['cpuPool'],
        message: t('validation.cpuQuota', { available: available === undefined ? '—' : formatMillicores(available) }),
      })
    }
    // The field is only rendered in shared mode, so validating it in isolated
    // mode would block a form on an error nobody can see.
    if (value.mode === 'ENVIRONMENT_MODE_SHARED')
      checkMemoryFloor(ctx, value.maxMemoryMib, cpuMillicores, t)
  }), [available, supportedModes, t])

  const form = useForm({
    defaultValues: {
      displayName: '',
      description: '',
      mode: 'ENVIRONMENT_MODE_UNSPECIFIED' as EnvironmentMode,
      cpuPool: '2',
      maxMemoryMib: '',
      namespace: '',
    } satisfies FormValues,
    validators: { onChange: schema },
    onSubmit: async ({ value }) => {
      try {
        await createEnvironment.mutateAsync({
          displayName: value.displayName.trim(),
          description: value.description.trim(),
          mode: value.mode,
          cpuPoolMillicores: requireCpuInput(value.cpuPool),
          maxMemoryMib: value.mode === 'ENVIRONMENT_MODE_SHARED' ? parseMaxMemoryMib(value.maxMemoryMib) : undefined,
          namespace: value.namespace.trim() || undefined,
        })
        toast.success(t('toast.created'))
        form.reset()
        onOpenChange(false)
      }
      catch {
        toast.error(t('toast.createFailed'))
      }
    },
  })

  useEffect(() => {
    if (!open)
      return
    const firstMode = supportedModes[0]
    if (firstMode)
      form.setFieldValue('mode', firstMode)
  }, [form, open, supportedModes])

  const unavailable = !loading
    && (!capabilities?.backend || supportedModes.length === 0 || cpuQuota === undefined)

  const closeDialog = () => {
    form.reset()
    onOpenChange(false)
  }

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen)
      closeDialog()
    else
      onOpenChange(true)
  }

  function renderContent() {
    if (loading)
      return <div className="flex min-h-96 items-center justify-center"><Loading /></div>

    if (unavailable || cpuQuota === undefined) {
      return (
        <Alert variant="destructive">
          <AlertTitle>{t('create.unavailableTitle')}</AlertTitle>
          <AlertDescription>{t('create.unavailableDescription')}</AlertDescription>
        </Alert>
      )
    }

    return (
      <form
        className="space-y-8"
        onSubmit={(event) => {
          event.preventDefault()
          form.handleSubmit()
        }}
      >
        <section className="space-y-4">
          <h3 className="text-sm font-semibold">{t('create.basicInfo')}</h3>
          <div className="grid gap-4 sm:grid-cols-2">
            <form.Field name="displayName" children={(field) => {
              const invalid = field.state.meta.isTouched && !field.state.meta.isValid
              return (
                <Field data-invalid={invalid}>
                  <FieldContent>
                    <FieldLabel>{t('form.name')} *</FieldLabel>
                    <Input value={field.state.value} placeholder={t('form.namePlaceholder')} onBlur={field.handleBlur} onChange={event => field.handleChange(event.target.value)} />
                    {invalid ? <FieldError errors={field.state.meta.errors} /> : null}
                  </FieldContent>
                </Field>
              )
            }} />
            <form.Field name="description" children={field => (
              <Field>
                <FieldContent>
                  <FieldLabel>{t('form.description')}</FieldLabel>
                  <Input value={field.state.value} placeholder={t('form.descriptionPlaceholder')} onChange={event => field.handleChange(event.target.value)} />
                </FieldContent>
              </Field>
            )} />
          </div>
        </section>

        <section className="space-y-3">
          <SectionTitle title={t('form.mode')} description={t('create.modeDescription')} />
          <form.Field name="mode" children={field => (
            <div className="grid gap-4 sm:grid-cols-2">
              <ChoiceCard
                selected={field.state.value === 'ENVIRONMENT_MODE_SHARED'}
                disabled={!supportedModes.includes('ENVIRONMENT_MODE_SHARED')}
                onClick={() => field.handleChange('ENVIRONMENT_MODE_SHARED')}
                icon={Share2}
                title={t('mode.ENVIRONMENT_MODE_SHARED')}
                description={t('create.sharedDescription')}
              />
              <ChoiceCard
                selected={field.state.value === 'ENVIRONMENT_MODE_ISOLATED'}
                disabled={!supportedModes.includes('ENVIRONMENT_MODE_ISOLATED')}
                onClick={() => field.handleChange('ENVIRONMENT_MODE_ISOLATED')}
                icon={Box}
                title={t('mode.ENVIRONMENT_MODE_ISOLATED')}
                description={t('create.isolatedDescription')}
                disabledLabel={capabilities?.backend === 'ENVIRONMENT_BACKEND_EXTERNAL' ? t('create.kubernetesOnly') : undefined}
              />
            </div>
          )} />
        </section>

        <section className="space-y-3">
          <SectionTitle
            title={t('resources.sectionTitle')}
            description={t('resources.sharedEnvironmentDescription')}
          />
          <div className="grid gap-6 sm:grid-cols-2">
            <form.Field name="cpuPool" children={(field) => {
              const invalid = field.state.meta.isTouched && !field.state.meta.isValid
              return (
                <CpuQuotaField
                  value={field.state.value}
                  onChange={field.handleChange}
                  usedByOtherEnvironmentsMillicores={cpuQuota.used}
                  limitMillicores={cpuQuota.limit}
                  maxMillicores={cpuQuota.available}
                  errors={invalid ? field.state.meta.errors : undefined}
                />
              )
            }} />
            <form.Subscribe selector={state => [state.values.mode, state.values.cpuPool] as const} children={([mode, cpuPool]) => (
              mode === 'ENVIRONMENT_MODE_SHARED'
                ? (
                  <form.Field name="maxMemoryMib" children={field => (
                    <MaxMemoryField value={field.state.value} cpuMillicores={parseCpuInput(cpuPool)} onChange={field.handleChange} />
                  )} />
                )
                : (
                  <div className="flex items-start gap-3 rounded-xl bg-muted/40 p-4 text-sm">
                    <Info className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                    <span>{t('form.memoryIsolatedNote')}</span>
                  </div>
                )
            )} />
          </div>
        </section>

        {capabilities?.backend === 'ENVIRONMENT_BACKEND_KUBERNETES'
          ? (
            <section className="space-y-3">
              <h3 className="text-sm font-semibold">{t('create.deployment')}</h3>
              <form.Field name="namespace" children={field => (
                <Field>
                  <FieldContent>
                    <FieldLabel>{t('form.namespace')} <span className="font-normal text-muted-foreground">{t('form.optional')}</span></FieldLabel>
                    <Input className="font-mono" value={field.state.value} placeholder={t('form.namespacePlaceholder')} onChange={event => field.handleChange(event.target.value)} />
                    <FieldDescription>{t('create.namespaceDescription')}</FieldDescription>
                  </FieldContent>
                </Field>
              )} />
            </section>
          )
          : null}

        <DialogFooter className="-mx-7 -mb-6 border-t bg-muted/20 px-7 py-4">
          <Button type="button" variant="outline" onClick={closeDialog}>{t('cancel', { ns: 'common' })}</Button>
          <form.Subscribe selector={state => [state.canSubmit, state.isSubmitting]} children={([canSubmit, isSubmitting]) => (
            <Button type="submit" disabled={!canSubmit || isSubmitting || cpuQuota.available === 0} loading={isSubmitting}>
              {t('create.submit')}
            </Button>
          )} />
        </DialogFooter>
      </form>
    )
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="max-h-[92vh] w-full max-w-[760px] gap-0 overflow-hidden rounded-2xl border-0 p-0 shadow-[0_24px_60px_-12px_rgba(16,24,40,.28)] sm:max-w-[760px]">
        <DialogHeader className="border-b px-7 pt-6 pb-5">
          <DialogTitle className="text-[19px] font-bold tracking-tight">{t('create.title')}</DialogTitle>
          <DialogDescription className="text-[13.5px]">{t('create.description')}</DialogDescription>
        </DialogHeader>

        <div className="max-h-[calc(92vh-108px)] overflow-y-auto px-7 py-6">{renderContent()}</div>
      </DialogContent>
    </Dialog>
  )
}

function SectionTitle({ title, description }: {
  title: string,
  description: string
}) {
  return <div className="flex items-baseline gap-3"><h3 className="font-semibold">{title}</h3><span className="text-sm text-muted-foreground">{description}</span></div>
}

function ChoiceCard({ title, description, icon: Icon, selected, disabled, disabledLabel, onClick }: {
  title: string
  description: string
  icon: LucideIcon
  selected: boolean
  disabled: boolean
  disabledLabel?: string
  onClick?: () => void
}) {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'relative flex min-h-24 items-start gap-3 rounded-xl border p-4 text-left transition-colors',
        selected ? 'border-primary bg-primary/5 ring-1 ring-primary' : 'hover:border-foreground/20',
        disabled && !selected && 'cursor-not-allowed opacity-45',
      )}
    >
      <span className={cn(
        'flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground',
        selected && 'bg-primary text-primary-foreground',
      )}
      >
        <Icon className="size-[18px]" />
      </span>
      <span>
        <span className="block text-[15px] font-semibold">{title}</span>
        <span className="mt-1 block pr-5 text-[12.5px] leading-[19px] text-muted-foreground">{description}</span>
      </span>
      {selected
        ? (
          <span className="absolute top-4 right-4 flex size-5 items-center justify-center rounded-full bg-primary text-primary-foreground">
            <Check className="size-3" />
          </span>
        )
        : null}
      {disabled && disabledLabel
        ? <span className="absolute top-3 right-3 rounded-full border bg-background px-2 py-0.5 text-[11px] font-medium text-muted-foreground">{disabledLabel}</span>
        : null}
    </button>
  )
}
