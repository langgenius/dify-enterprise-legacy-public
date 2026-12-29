'use client'

import { Minus, Plus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

type ResourceStepperProps = {
  value: string
  unit: string
  minimum: number
  maximum?: number
  step: number
  precision: number
  onChange: (value: string) => void
  format: (value: number) => string
  decreaseLabel: string
  increaseLabel: string
  placeholder?: string
  allowEmpty?: boolean
  disabled?: boolean
}

function parseValue(value: string, precision: number): number | undefined {
  const pattern = precision === 0
    ? /^\d+$/
    : new RegExp(`^\\d+(?:\\.\\d{0,${precision}})?$`)
  if (!pattern.test(value))
    return undefined
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : undefined
}

export function ResourceStepper({
  value,
  unit,
  minimum,
  maximum,
  step,
  precision,
  onChange,
  format,
  decreaseLabel,
  increaseLabel,
  placeholder,
  allowEmpty,
  disabled,
}: ResourceStepperProps) {
  const [draft, setDraft] = useState(value)
  const parsed = parseValue(value, precision)
  const validRange = maximum === undefined || maximum >= minimum

  useEffect(() => {
    setDraft(value)
  }, [value])

  const commit = (next: number) => {
    const bounded = Math.min(maximum ?? next, Math.max(minimum, next))
    const formatted = format(bounded)
    setDraft(formatted)
    onChange(formatted)
  }

  const handleInput = (next: string) => {
    const pattern = precision === 0
      ? /^\d*$/
      : new RegExp(`^\\d*(?:\\.\\d{0,${precision}})?$`)
    if (!pattern.test(next))
      return

    if (next === '') {
      setDraft(next)
      if (allowEmpty)
        onChange(next)
      return
    }

    const numeric = Number(next)
    if (!Number.isFinite(numeric) || (maximum !== undefined && numeric > maximum))
      return

    setDraft(next)
    if (numeric >= minimum)
      onChange(next)
  }

  const restoreValidValue = () => {
    const numeric = parseValue(draft, precision)
    if (draft === '' && allowEmpty)
      return
    if (numeric === undefined || numeric < minimum || (maximum !== undefined && numeric > maximum))
      setDraft(value)
    else
      commit(numeric)
  }

  const controlsDisabled = disabled || !validRange
  const canDecrease = parsed !== undefined && parsed > minimum
  const canIncrease = maximum === undefined || parsed === undefined || parsed < maximum

  return (
    <div className="flex h-12 overflow-hidden rounded-lg border bg-background shadow-xs">
      <Button
        type="button"
        variant="ghost"
        className="h-full rounded-none px-5 text-muted-foreground"
        aria-label={decreaseLabel}
        disabled={controlsDisabled || !canDecrease}
        onClick={() => commit((parsed ?? minimum) - step)}
      >
        <Minus />
      </Button>
      <div className="relative min-w-0 flex-1">
        <Input
          type="text"
          inputMode={precision === 0 ? 'numeric' : 'decimal'}
          value={draft}
          placeholder={placeholder}
          disabled={controlsDisabled}
          className="h-full rounded-none border-0 pr-16 text-center text-base font-medium shadow-none focus-visible:ring-0"
          onBlur={restoreValidValue}
          onChange={event => handleInput(event.target.value)}
        />
        <span className="pointer-events-none absolute top-1/2 right-4 -translate-y-1/2 text-sm text-muted-foreground">{unit}</span>
      </div>
      <Button
        type="button"
        variant="ghost"
        className="h-full rounded-none px-5 text-muted-foreground"
        aria-label={increaseLabel}
        disabled={controlsDisabled || !canIncrease}
        onClick={() => commit((parsed ?? minimum - step) + step)}
      >
        <Plus />
      </Button>
    </div>
  )
}
