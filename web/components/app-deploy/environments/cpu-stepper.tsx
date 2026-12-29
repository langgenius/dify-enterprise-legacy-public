'use client'

import { useTranslation } from 'react-i18next'
import { CPU_BUTTON_STEP_MILLICORES, MIN_CPU_MILLICORES, formatMillicores } from './cpu'
import { ResourceStepper } from './resource-stepper'

type CpuStepperProps = {
  value: string
  minMillicores?: number
  maxMillicores?: number
  onChange: (value: string) => void
  disabled?: boolean
}

export function CpuStepper({ value, minMillicores, maxMillicores, onChange, disabled }: CpuStepperProps) {
  const { t } = useTranslation('environment')
  const floor = Math.max(MIN_CPU_MILLICORES, minMillicores ?? MIN_CPU_MILLICORES)

  return (
    <ResourceStepper
      value={value}
      unit="vCPU"
      minimum={floor / 1000}
      maximum={maxMillicores === undefined ? undefined : maxMillicores / 1000}
      step={CPU_BUTTON_STEP_MILLICORES / 1000}
      precision={3}
      format={next => formatMillicores(Math.round(next * 1000))}
      decreaseLabel={t('resources.decreaseCpu')}
      increaseLabel={t('resources.increaseCpu')}
      onChange={onChange}
      disabled={disabled}
    />
  )
}
