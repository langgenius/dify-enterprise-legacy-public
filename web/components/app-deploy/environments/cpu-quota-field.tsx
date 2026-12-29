'use client'

import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { CpuStepper } from './cpu-stepper'
import { MIN_CPU_MILLICORES, formatMillicores } from './cpu'

type CpuQuotaFieldProps = {
  value: string
  onChange: (value: string) => void
  usedByOtherEnvironmentsMillicores: number
  limitMillicores: number
  // heldByApps is what this environment's own deployments are already drawing.
  // A pool cannot shrink below it, so the stepper stops there rather than
  // letting the server refuse the save.
  heldByAppsMillicores?: number
  maxMillicores?: number
  disabled?: boolean
  errors?: ComponentProps<typeof FieldError>['errors']
}

export function CpuQuotaField({ value, onChange, usedByOtherEnvironmentsMillicores, limitMillicores, heldByAppsMillicores, maxMillicores, disabled, errors }: CpuQuotaFieldProps) {
  const { t } = useTranslation('environment')
  const available = Math.max(0, limitMillicores - usedByOtherEnvironmentsMillicores)
  const minimum = Math.max(MIN_CPU_MILLICORES, heldByAppsMillicores ?? MIN_CPU_MILLICORES)
  return (
    <Field data-invalid={Boolean(errors?.length)}>
      <FieldContent>
        <div className="flex items-baseline justify-between gap-2">
          <FieldLabel className="shrink-0">{t('form.cpu')}</FieldLabel>
          <span className="text-sm whitespace-nowrap text-muted-foreground">
            {t('quota.available')} <strong className="font-medium text-foreground">{formatMillicores(available)} / {formatMillicores(limitMillicores)} vCPU</strong>
          </span>
        </div>
        <CpuStepper value={value} minMillicores={minimum} maxMillicores={maxMillicores} onChange={onChange} disabled={disabled} />
        <FieldDescription>{t('resources.cpuMinimum', { min: formatMillicores(minimum) })}</FieldDescription>
        {errors?.length ? <FieldError errors={errors} /> : null}
      </FieldContent>
    </Field>
  )
}
