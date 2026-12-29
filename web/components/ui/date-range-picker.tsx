'use client'

import { Calendar as CalendarIcon } from 'lucide-react'
import { memo } from 'react'
import type { DateRange } from 'react-day-picker'
import { useDayjs } from '@/hooks/use-dayjs'
import { cn } from '@/lib/utils'
import { Calendar } from '@/components/ui/calendar'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

type DateRangePickerProps = React.ComponentProps<typeof Calendar> & {
  value: DateRange | undefined
  onChange: (value: DateRange | undefined) => void
  className?: string
  placeholder?: string
}

function DateRangePicker({ value, className, placeholder, onChange, ...props }: DateRangePickerProps) {
  const dayjs = useDayjs()
  const formattedDateRange = value?.from && value.to
    ? `${dayjs(value.from).format('YYYY-MM-DD')} - ${dayjs(value.to).format('YYYY-MM-DD')}`
    : ''

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={cn('flex h-9 items-center justify-start space-x-2 rounded-md border p-2 system-sm', className)}
        >
          <CalendarIcon className="size-4 text-muted-foreground" />
          {formattedDateRange
            ? <span>{formattedDateRange}</span>
            : <span className="text-muted-foreground">{placeholder}</span>}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-auto p-0">
        <Calendar
          {...props}
          mode="range"
          numberOfMonths={2}
          selected={value}
          onSelect={onChange}
          className="rounded-lg border shadow-xs"
        />
      </PopoverContent>
    </Popover>
  )
}

export default memo(DateRangePicker)
