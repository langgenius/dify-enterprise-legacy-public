'use client'

import * as React from 'react'
import { cn } from '@/lib/utils'

type PredictiveInputProps = {
  options: string[];
  value: string;
  onChange: (value: string) => void;
} & Omit<React.InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'>

export function PredictiveInput({
  options,
  value,
  onChange,
  className,
  ...props
}: PredictiveInputProps) {
  const [suggestion, setSuggestion] = React.useState('')
  const inputRef = React.useRef<HTMLInputElement>(null)

  React.useEffect(() => {
    const matchingOption = options.find(option =>
      option.startsWith(value),
    )
    if (matchingOption && value.length > 0 && value !== matchingOption)
      setSuggestion(matchingOption.substring(value.length))
    else
      setSuggestion('')
  }, [value, options])

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Tab') {
      if (suggestion) {
        e.preventDefault()
        onChange(value + suggestion)
        setSuggestion('')
      }
    }
  }

  return (
    <div
      className={cn(
        'relative flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-base shadow-xs transition-colors file:border-0 file:bg-transparent file:system-sm file:font-medium file:text-foreground placeholder:text-muted-foreground focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-hidden disabled:cursor-not-allowed disabled:opacity-50 md:system-sm',
        className,
      )}
      onClick={() => inputRef.current?.focus()}
    >
      <div className='pointer-events-none absolute top-0 right-0 bottom-0 left-0 flex h-full w-full items-center px-3 py-1'>
        <span className="whitespace-pre">
          <span className='opacity-0'>{value}</span>
          <span className="ml-px text-muted-foreground opacity-50">{suggestion}</span>
        </span>
      </div>
      <input
        ref={inputRef}
        type="text"
        className="h-full w-full bg-transparent px-0 py-0 focus:outline-hidden"
        value={value}
        onChange={e => onChange(e.target.value)}
        onBlur={() => setSuggestion('')}
        onKeyDown={handleKeyDown}
        {...props}
      />
    </div>
  )
}
