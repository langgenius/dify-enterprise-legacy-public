'use client'

import { useEffect, useMemo } from 'react'
import { useForm } from '@tanstack/react-form'
import { Info } from 'lucide-react'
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
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import type { Environment } from '@/services/environments'
import { countsTowardCpuQuota, useUpdateEnvironment } from '@/services/environments'
import { useLicense } from '@/services/license'
import { CpuQuotaField } from './cpu-quota-field'
import { formatMillicores, parseCpuInput, requireCpuInput, requireMillicores } from './cpu'
import { MaxMemoryField } from './max-memory-field'
import { checkMemoryFloor, maxMemoryMibPatch } from './runner-memory'

type EditEnvironmentDialogProps = {
  environment: Environment
  open: boolean
  onOpenChange: (open: boolean) => void
}

type FormValues = {
  displayName: string
  description: string
  cpuPool: string
  maxMemoryMib: string
}

export function EditEnvironmentDialog({ environment, open, onOpenChange }: EditEnvironmentDialogProps) {
  const { t } = useTranslation('environment')
  const licenseQuery = useLicense(open)
  const updateEnvironment = useUpdateEnvironment()
  const quota = licenseQuery.data?.license?.limits?.environmentCpuQuota
  const used = quota?.usedMillicores
  const limit = quota?.limitMillicores
  const currentCpu = requireMillicores(environment.cpuPoolMillicores, 'environment.cpuPoolMillicores', 100)
  const countedInQuota = countsTowardCpuQuota(environment)
  const usedByOtherEnvironments = used === undefined
    ? undefined
    : Math.max(0, used - (countedInQuota ? currentCpu : 0))
  const maxAllocation = limit === undefined || usedByOtherEnvironments === undefined
    ? undefined
    : Math.max(currentCpu, limit - usedByOtherEnvironments)
  const cpuQuota = quota === undefined || limit === undefined || usedByOtherEnvironments === undefined || maxAllocation === undefined
    ? undefined
    : {
      limit,
      usedByOtherEnvironments,
      maxAllocation,
    }
  const sizesOwnRunner = environment.mode === 'ENVIRONMENT_MODE_SHARED'
  // An isolated pool is divided among its apps, so it cannot shrink below what
  // they already hold. The server refuses such a save; this stops it being made.
  const heldByApps = environment.mode === 'ENVIRONMENT_MODE_ISOLATED'
    ? requireMillicores(environment.usage?.occupiedCpuMillicores, 'environment.usage.occupiedCpuMillicores')
    : 0
  const storedMaxMemory = environment.memory?.maxMib === undefined ? '' : String(environment.memory.maxMib)

  const schema = useMemo(() => z.object({
    displayName: z.string().trim().min(2, { message: t('validation.name') }),
    description: z.string(),
    cpuPool: z.string(),
    maxMemoryMib: z.string(),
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
    if (maxAllocation === undefined || cpuMillicores > maxAllocation) {
      ctx.addIssue({
        code: 'custom',
        path: ['cpuPool'],
        message: t('validation.cpuQuota', { available: maxAllocation === undefined ? '—' : formatMillicores(maxAllocation) }),
      })
    }
    if (cpuMillicores < heldByApps) {
      ctx.addIssue({
        code: 'custom',
        path: ['cpuPool'],
        message: t('validation.cpuBelowHeld', { held: formatMillicores(heldByApps) }),
      })
    }
    if (sizesOwnRunner)
      checkMemoryFloor(ctx, value.maxMemoryMib, cpuMillicores, t)
  }), [heldByApps, maxAllocation, sizesOwnRunner, t])

  const form = useForm({
    defaultValues: {
      displayName: environment.displayName ?? '',
      description: environment.description ?? '',
      cpuPool: formatMillicores(currentCpu),
      maxMemoryMib: storedMaxMemory,
    } satisfies FormValues,
    validators: { onChange: schema },
    onSubmit: async ({ value }) => {
      if (!environment.id)
        return
      // Only a shared environment owns a runner to size; elsewhere the field is
      // not rendered and saying nothing is the whole of what this edit means.
      const maxMemoryMib = sizesOwnRunner ? maxMemoryMibPatch(value.maxMemoryMib) : undefined
      try {
        await updateEnvironment.mutateAsync({
          environmentId: environment.id,
          displayName: value.displayName.trim(),
          description: value.description.trim(),
          cpuPoolMillicores: requireCpuInput(value.cpuPool),
          maxMemoryMib,
        })
        toast.success(t('toast.updated'))
        onOpenChange(false)
      }
      catch {
        toast.error(t('toast.updateFailed'))
      }
    },
  })

  useEffect(() => {
    if (!open)
      return
    form.reset({
      displayName: environment.displayName ?? '',
      description: environment.description ?? '',
      cpuPool: formatMillicores(currentCpu),
      maxMemoryMib: storedMaxMemory,
    })
  }, [currentCpu, environment.description, environment.displayName, form, open, storedMaxMemory])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[760px]">
        <DialogHeader>
          <DialogTitle>{t('edit.title')}</DialogTitle>
          <DialogDescription>{t('edit.description')}</DialogDescription>
        </DialogHeader>

        {licenseQuery.isLoading
          ? <div className="flex min-h-40 items-center justify-center"><Loading /></div>
          : cpuQuota === undefined
            ? (
              <Alert variant="destructive">
                <AlertTitle>{t('quota.unavailableTitle')}</AlertTitle>
                <AlertDescription>{t('quota.unavailableDescription')}</AlertDescription>
              </Alert>
            )
            : (
              <form
                className="space-y-6"
                onSubmit={(event) => {
                  event.preventDefault()
                  form.handleSubmit()
                }}
              >
                <FieldGroup>
                  <form.Field name="displayName" children={(field) => {
                    const invalid = field.state.meta.isTouched && !field.state.meta.isValid
                    return (
                      <Field data-invalid={invalid}>
                        <FieldContent>
                          <FieldLabel>{t('form.name')}</FieldLabel>
                          <Input
                            value={field.state.value}
                            onBlur={field.handleBlur}
                            onChange={event => field.handleChange(event.target.value)}
                          />
                          {invalid ? <FieldError errors={field.state.meta.errors} /> : null}
                        </FieldContent>
                      </Field>
                    )
                  }} />

                  <form.Field name="description" children={field => (
                    <Field>
                      <FieldContent>
                        <FieldLabel>{t('form.description')}</FieldLabel>
                        <Textarea
                          value={field.state.value}
                          onChange={event => field.handleChange(event.target.value)}
                        />
                      </FieldContent>
                    </Field>
                  )} />

                  <div className="space-y-3">
                    <div className="flex items-baseline gap-3">
                      <h3 className="font-semibold">{t('resources.sectionTitle')}</h3>
                      <span className="text-sm text-muted-foreground">
                        {t('resources.sharedEnvironmentDescription')}
                      </span>
                    </div>
                    <div className="grid gap-6 sm:grid-cols-2">
                      <form.Field name="cpuPool" children={(field) => {
                        const invalid = field.state.meta.isTouched && !field.state.meta.isValid
                        return (
                          <CpuQuotaField
                            value={field.state.value}
                            onChange={field.handleChange}
                            usedByOtherEnvironmentsMillicores={cpuQuota.usedByOtherEnvironments}
                            limitMillicores={cpuQuota.limit}
                            heldByAppsMillicores={heldByApps}
                            maxMillicores={cpuQuota.maxAllocation}
                            errors={invalid ? field.state.meta.errors : undefined}
                          />
                        )
                      }} />

                      {sizesOwnRunner
                        ? (
                          <form.Subscribe selector={state => state.values.cpuPool} children={cpuPool => (
                            <form.Field name="maxMemoryMib" children={field => (
                              <MaxMemoryField value={field.state.value} cpuMillicores={parseCpuInput(cpuPool)} onChange={field.handleChange} />
                            )} />
                          )} />
                        )
                        : (
                          <div className="flex items-start gap-3 rounded-xl bg-muted/40 p-4 text-sm">
                            <Info className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                            <span>{t('form.memoryIsolatedNote')}</span>
                          </div>
                        )}
                    </div>
                  </div>
                </FieldGroup>

                <DialogFooter>
                  <Button type="button" variant="secondary" onClick={() => onOpenChange(false)}>
                    {t('cancel', { ns: 'common' })}
                  </Button>
                  <form.Subscribe selector={state => [state.canSubmit, state.isSubmitting]} children={([canSubmit, isSubmitting]) => (
                    <Button type="submit" disabled={!canSubmit || isSubmitting} loading={isSubmitting}>
                      {t('save', { ns: 'common' })}
                    </Button>
                  )} />
                </DialogFooter>
              </form>
            )}
      </DialogContent>
    </Dialog>
  )
}
