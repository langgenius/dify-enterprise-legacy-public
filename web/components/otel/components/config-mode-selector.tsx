'use client'

import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { ConfigMode } from './types'

type ConfigModeSelectorProps = {
  value: ConfigMode
  onChange: (mode: ConfigMode) => void
}

export default function ConfigModeSelector({ value, onChange }: ConfigModeSelectorProps) {
  const { t } = useTranslation()

  return (
    <div>
      <label className='mb-2 block text-sm font-medium'>
        {t('parameterConfig.configMode', { ns: 'otel' })}
      </label>
      <div className='flex gap-3'>
        <button
          type='button'
          onClick={() => onChange('unified')}
          className={cn(
            'flex flex-1 flex-col gap-1 rounded-lg border p-3 text-left transition-colors',
            value === 'unified'
              ? 'border-primary bg-primary/5'
              : 'border-input hover:border-primary/50',
          )}
        >
          <span className='text-sm font-medium'>
            {t('parameterConfig.unifiedMode', { ns: 'otel' })}
          </span>
          <span className='text-xs text-muted-foreground'>
            {t('parameterConfig.unifiedModeDesc', { ns: 'otel' })}
          </span>
        </button>
        <button
          type='button'
          onClick={() => onChange('separate')}
          className={cn(
            'flex flex-1 flex-col gap-1 rounded-lg border p-3 text-left transition-colors',
            value === 'separate'
              ? 'border-primary bg-primary/5'
              : 'border-input hover:border-primary/50',
          )}
        >
          <span className='text-sm font-medium'>
            {t('parameterConfig.separateMode', { ns: 'otel' })}
          </span>
          <span className='text-xs text-muted-foreground'>
            {t('parameterConfig.separateModeDesc', { ns: 'otel' })}
          </span>
        </button>
      </div>
    </div>
  )
}
