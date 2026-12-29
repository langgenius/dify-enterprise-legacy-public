'use client'
import { cn } from '@/lib/utils'
import { Check, ChevronsUpDown } from 'lucide-react'
import { Popover, PopoverContent, PopoverTrigger } from '../ui/popover'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '../ui/command'
import { useEffect, useState } from 'react'
import { Button } from '../ui/button'
import Loading from '../loading'

type ComboboxProps = {
  options: {
    value: string;
    label: string
  }[];
  value: string;
  placeholder?: string;
  searchPlaceholder?: string;
  noResultText?: string;
  closeAfterSelect?: boolean;
  searchValue?: string;
  loading?: boolean;
  loadingMore?: boolean;
  hasMore?: boolean;
  onSearchChange?: (value: string) => void;
  onLoadMore?: () => void;
  onChange: (value: string) => void;
}

export default function Combobox(props: ComboboxProps) {
  const {
    options,
    value,
    placeholder,
    searchPlaceholder,
    noResultText,
    closeAfterSelect,
    searchValue,
    loading = false,
    loadingMore = false,
    hasMore = false,
    onSearchChange,
    onLoadMore,
    onChange,
  } = props
  const [open, setOpen] = useState(false)
  const [lastSelectedLabel, setLastSelectedLabel] = useState('')
  const [loadMoreAnchor, setLoadMoreAnchor] = useState<HTMLDivElement | null>(null)
  const label = options.find(option => option.value === value)?.label || lastSelectedLabel

  useEffect(() => {
    if (!open || !hasMore || !onLoadMore || !loadMoreAnchor)
      return
    const observer = new IntersectionObserver((entries) => {
      if (entries[0]?.isIntersecting && !loadingMore)
        onLoadMore()
    }, { rootMargin: '8px' })
    observer.observe(loadMoreAnchor)
    return () => observer.disconnect()
  }, [hasMore, loadingMore, onLoadMore, open, loadMoreAnchor])
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      <Button
        variant="outline"
        role="combobox"
        className="w-[200px] min-w-0 justify-between overflow-hidden"
      >
        {value
          ? <span className="min-w-0 flex-1 truncate text-left font-normal" title={label || undefined}>{label}</span>
          : <span className="min-w-0 flex-1 truncate text-left font-normal text-muted-foreground">{placeholder}</span>}
        <ChevronsUpDown className="ml-2 size-4 shrink-0 opacity-50" />
      </Button>
    </PopoverTrigger>
    <PopoverContent className="w-[200px] p-0">
      <Command shouldFilter={!onSearchChange}>
        <CommandInput
          value={searchValue}
          onValueChange={onSearchChange}
          placeholder={searchPlaceholder ?? placeholder}
          className="h-9"
        />
        <CommandList>
          <CommandEmpty>{loading ? <Loading /> : noResultText}</CommandEmpty>
          <CommandGroup>
            {options.map(item => (
              <CommandItem
                key={item.value}
                value={item.value}
                keywords={[item.label]}
                onSelect={() => {
                  setLastSelectedLabel(item.value === value ? '' : item.label)
                  onChange(item.value === value ? '' : item.value)
                  closeAfterSelect && setOpen(false)
                }}
              >
                <span className="min-w-0 flex-1 truncate" title={item.label}>{item.label}</span>
                <Check
                  className={cn(
                    'ml-auto size-4 shrink-0',
                    value === item.value ? 'opacity-100' : 'opacity-0',
                  )}
                />
              </CommandItem>
            ))}
          </CommandGroup>
          <div ref={setLoadMoreAnchor} className="h-px" />
          {loadingMore ? <Loading /> : null}
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
}
