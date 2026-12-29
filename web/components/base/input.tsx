import type { VariantProps } from 'class-variance-authority'
import type { CSSProperties, ChangeEventHandler, FocusEventHandler } from 'react'
import { AlertCircle, Search, XCircle } from 'lucide-react'
import { cva } from 'class-variance-authority'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

const inputVariants = cva(
  '',
  {
    variants: {
      size: {
        regular: 'rounded-md px-3 system-sm',
        large: 'rounded-lg px-4 text-sm',
      },
    },
    defaultVariants: {
      size: 'regular',
    },
  },
)

export type InputProps = {
  showLeftIcon?: boolean
  showClearIcon?: boolean
  showCopyIcon?: boolean
  onClear?: () => void
  disabled?: boolean
  destructive?: boolean
  wrapperClassName?: string
  styleCss?: CSSProperties
  unit?: string
} & Omit<React.InputHTMLAttributes<HTMLInputElement>, 'size'> & VariantProps<typeof inputVariants>

const removeLeadingZeros = (value: string) => value.replace(/^(-?)0+(?=\d)/, '$1')

const Input = React.forwardRef<HTMLInputElement, InputProps>(({
  size,
  disabled,
  destructive,
  showLeftIcon,
  showClearIcon,
  showCopyIcon,
  onClear,
  wrapperClassName,
  className,
  styleCss,
  value,
  placeholder,
  onChange = () => { },
  onBlur = () => { },
  unit,
  ...props
}, ref) => {
  const { t } = useTranslation()
  const handleNumberChange: ChangeEventHandler<HTMLInputElement> = (e) => {
    if (value === 0) {
      // remove leading zeros
      const formattedValue = removeLeadingZeros(e.target.value)
      if (e.target.value !== formattedValue)
        e.target.value = formattedValue
    }
    onChange(e)
  }
  const handleNumberBlur: FocusEventHandler<HTMLInputElement> = (e) => {
    // remove leading zeros
    const formattedValue = removeLeadingZeros(e.target.value)
    if (e.target.value !== formattedValue) {
      e.target.value = formattedValue
      onChange({
        ...e,
        type: 'change',
        target: {
          ...e.target,
          value: formattedValue,
        },
      })
    }
    onBlur(e)
  }
  return (
    <div className={cn('relative w-full', wrapperClassName)}>
      {showLeftIcon && <Search className={cn('absolute top-1/2 left-2 h-4 w-4 -translate-y-1/2')} />}
      <input
        ref={ref}
        style={styleCss}
        className={cn(
          'w-full appearance-none rounded-md border border-border py-[4px] outline-hidden focus:shadow-2xs',
          inputVariants({ size }),
          showLeftIcon && 'pl-[26px]',
          showLeftIcon && size === 'large' && 'pl-7',
          showClearIcon && value && 'pr-[26px]',
          showClearIcon && value && size === 'large' && 'pr-7',
          (destructive || showCopyIcon) && 'pr-[26px]',
          (destructive || showCopyIcon) && size === 'large' && 'pr-7',
          disabled && 'cursor-not-allowed',
          destructive && 'border-destructive hover:border-destructive focus:border-destructive',
          className,
        )}
        placeholder={placeholder ?? (showLeftIcon
          ? t('operation.search', { ns: 'common' })
          : t('placeholder.input', { ns: 'common' }))}
        value={value}
        onChange={props.type === 'number' ? handleNumberChange : onChange}
        onBlur={props.type === 'number' ? handleNumberBlur : onBlur}
        disabled={disabled}
        {...props}
      />
      {showClearIcon && value && !disabled && !destructive && (
        <div
          className={cn('group absolute top-1/2 right-2 -translate-y-1/2 cursor-pointer p-px')}
          onClick={onClear}
          data-testid="input-clear"
        >
          <XCircle className="h-3.5 w-3.5 cursor-pointer text-muted-foreground group-hover:text-foreground" />
        </div>
      )}
      {destructive && (
        <AlertCircle className="absolute top-1/2 right-2 h-4 w-4 -translate-y-1/2 text-destructive" />
      )}
      {
        unit && (
          <div className="absolute top-1/2 right-2 -translate-y-1/2 system-sm text-muted-foreground">
            {unit}
          </div>
        )
      }
    </div>
  )
})

Input.displayName = 'Input'

export default Input
