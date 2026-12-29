import { ChevronDown, ChevronUp } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

class NumberPickerProps {
  onChange?: (value: number) => void
  onIncrease?: () => void
  onDecrease?: () => void
  value?: number
  max?: number
  min?: number
  disabled?: boolean
}

export const NumberPicker = ({
  onChange = () => { },
  onIncrease = () => { },
  onDecrease = () => { },
  value: propValue = 0,
  max = 100,
  min = 0,
  disabled = false,
}: NumberPickerProps) => {
  const { t } = useTranslation()
  const [value, setValue] = useState(propValue)

  const handleIncrement = () => {
    if (value >= max) return
    setValue(value + 1)
    onIncrease()
    onChange(value + 1)
  }
  const handleDecrement = () => {
    if (value <= min) return
    setValue(value - 1)
    onDecrease()
    onChange(value - 1)
  }
  const renderControl = () => {
    return (
      <div className='flex flex-col'>
        <button type='button' aria-label={t('numberPicker.increaseValue', { ns: 'common' })} disabled={disabled || value >= max} className={cn('cursor-pointer', disabled || value >= max ? 'cursor-not-allowed text-gray-400' : '')} onClick={handleIncrement}>
          <ChevronUp aria-hidden='true' size={12} />
        </button>
        <button type='button' aria-label={t('numberPicker.decreaseValue', { ns: 'common' })} disabled={disabled || value <= min} className={cn('cursor-pointer', disabled || value <= min ? 'cursor-not-allowed text-gray-400' : '')} onClick={handleDecrement}>
          <ChevronDown aria-hidden='true' size={12} />
        </button>
      </div>
    )
  }
  return (
    <>
      <p className='text-sm'>
        {value}
      </p>
      {renderControl()}
    </>
  )
}
