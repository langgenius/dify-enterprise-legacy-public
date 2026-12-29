'use client'

import { useTranslation } from 'react-i18next'
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { belowMemoryFloor, defaultMaxMemoryMib, minMemoryMib } from './runner-memory'
import { ResourceStepper } from './resource-stepper'

type MaxMemoryFieldProps = {
  value: string
  cpuMillicores: number | undefined
  onChange: (value: string) => void
}

// One field, not a request/limit pair: a runner's memory request is derived
// from its CPU and is not an operator's to set. What they choose is the
// ceiling, and it may not fall below the floor that CPU implies.
export function MaxMemoryField({ value, cpuMillicores, onChange }: MaxMemoryFieldProps) {
  const { t } = useTranslation('environment')
  const floor = cpuMillicores === undefined ? undefined : minMemoryMib(cpuMillicores)
  const derived = cpuMillicores === undefined ? undefined : defaultMaxMemoryMib(cpuMillicores)
  const invalid = belowMemoryFloor(value, cpuMillicores)

  return (
    <Field data-invalid={invalid}>
      <FieldContent>
        <FieldLabel>{t('form.memory')}</FieldLabel>
        <ResourceStepper
          value={value}
          unit="MiB"
          minimum={floor ?? 0}
          step={64}
          precision={0}
          format={String}
          placeholder={derived === undefined ? undefined : String(derived)}
          allowEmpty
          disabled={floor === undefined}
          decreaseLabel={t('resources.decreaseMemory')}
          increaseLabel={t('resources.increaseMemory')}
          onChange={onChange}
        />
        <FieldDescription>
          {floor === undefined || derived === undefined
            ? t('validation.cpuPositive')
            : t('resources.memoryMinimum', { min: floor })}
        </FieldDescription>
        {invalid && floor !== undefined ? <FieldError errors={[{ message: t('validation.memoryMin', { min: floor }) }]} /> : null}
      </FieldContent>
    </Field>
  )
}
