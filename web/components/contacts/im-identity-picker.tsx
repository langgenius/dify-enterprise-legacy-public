'use client'

import { useInfiniteQuery } from '@tanstack/react-query'
import { useDebounce } from 'ahooks'
import { Check, ChevronDown } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useImManagement } from '@/components/im-platform/im-management'
import type { ImPlatform } from '@/components/im-platform/types'
import Loading from '@/components/loading'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { identityDirectoryOptions } from './im-identity-directory'
import type { ImIdentity } from './types'

type ImIdentityPickerProps = {
  platform: ImPlatform
  value: ImIdentity | null
  onChange: (identity: ImIdentity) => void
  layout?: 'compact' | 'wide'
  label?: string
  displayName?: boolean
  currentIdentityId?: string
  disabled?: boolean
}

const avatarColors = ['bg-orange-500', 'bg-violet-500', 'bg-teal-600', 'bg-pink-500']

function IdentityAvatar({ name }: { name: string }) {
  const initial = name.charAt(0).toUpperCase()
  return (
    <Avatar aria-hidden="true" className="size-6">
      <AvatarFallback className={cn('text-xs font-medium text-white', avatarColors[(initial.charCodeAt(0) || 0) % avatarColors.length])}>{initial}</AvatarFallback>
    </Avatar>
  )
}

export default function ImIdentityPicker({ platform, value, onChange, layout = 'compact', label, displayName = false, currentIdentityId, disabled = false }: ImIdentityPickerProps) {
  const { t } = useTranslation('contacts')
  const { queryScope } = useImManagement()
  const wide = layout === 'wide'
  const searchHint = t('identity.search', { provider: t(`channel.${platform.provider}`) })
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const keyword = useDebounce(search.trim(), { wait: 300 })
  const changingKeyword = keyword !== search.trim()
  const directory = useInfiniteQuery({
    ...identityDirectoryOptions(queryScope, platform, keyword),
    enabled: open && !changingKeyword,
    subscribed: open,
    gcTime: 0,
  })
  const results = directory.data?.pages.flatMap(page => page.data) ?? []
  const loading = changingKeyword || directory.isPending
  const loadError = !changingKeyword && directory.isError && !directory.isFetchNextPageError
  const selectedInUse = value && (results.find(identity => identity.id === value.id)?.bound ?? value.bound) && value.id !== currentIdentityId
  const selectedLabel = displayName ? value?.name || value?.providerUserId || value?.id : value?.id

  function changeOpen(nextOpen: boolean) {
    setOpen(nextOpen)
    if (!nextOpen)
      setSearch('')
  }

  return (
    <Popover modal open={open} onOpenChange={changeOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          disabled={disabled}
          aria-label={`${label ?? t('add.identity')}: ${selectedLabel ?? t('identity.placeholder')}`}
          className="h-8 w-full min-w-0 justify-between bg-muted px-2 font-normal"
        >
          {value
            ? (
              <span className="flex min-w-0 items-center gap-1.5">
                <IdentityAvatar name={value.name || value.providerUserId || value.id} />
                <span className="truncate" title={selectedLabel}>{selectedLabel}</span>
                {selectedInUse && <span className="shrink-0 text-xs text-muted-foreground" role="status">{t('identity.inUse')}</span>}
              </span>
            )
            : <span className="truncate text-muted-foreground">{t('identity.placeholder')}</span>}
          <ChevronDown aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        collisionPadding={8}
        className={cn(
          'flex max-h-(--radix-popover-content-available-height) max-w-[min(var(--radix-popover-trigger-width),var(--radix-popover-content-available-width))] flex-col overflow-hidden p-1',
          wide ? 'w-[432px]' : 'w-[320px]',
        )}
      >
        <Command label={searchHint} shouldFilter={false} className="min-h-0 [&_[data-slot=command-input-wrapper]]:h-8 [&_[data-slot=command-input-wrapper]]:shrink-0 [&_[data-slot=command-input-wrapper]]:rounded-sm [&_[data-slot=command-input-wrapper]]:border-0 [&_[data-slot=command-input-wrapper]]:bg-muted [&_[data-slot=command-input-wrapper]]:px-2">
          <CommandInput
            ref={inputRef}
            value={search}
            onValueChange={setSearch}
            aria-label={searchHint}
            placeholder={displayName ? t('identity.searchPlaceholder') : searchHint}
          />
          <CommandList className={cn('min-h-0', wide ? 'max-h-[202px]' : 'max-h-[130px]')}>
            {loading && <div role="status" aria-label={t('common:loading')} className="py-4"><Loading /></div>}
            {!loading && !loadError && results.length === 0 && <CommandEmpty>{t(keyword ? 'identity.noResults' : 'identity.empty')}</CommandEmpty>}
            {!loading && !loadError && <CommandGroup className="px-0 py-0.5">
              {results.map((identity) => {
                const inUse = identity.bound === true && identity.id !== currentIdentityId
                const name = identity.name || identity.providerUserId || identity.id
                return (
                  <CommandItem
                    key={identity.id}
                    value={identity.id}
                    disabled={inUse}
                    className={cn('py-0', wide ? 'h-[33px]' : 'h-[42px]')}
                    onSelect={() => {
                      if (inUse)
                        return
                      onChange(identity)
                      changeOpen(false)
                    }}
                  >
                    <IdentityAvatar name={name} />
                    <span className={cn('flex min-w-0 flex-1', wide ? 'items-center justify-between gap-2' : 'flex-col')}>
                      <span className="truncate font-medium" title={name}>{name}</span>
                      <span className={cn('truncate text-xs text-muted-foreground', wide && 'text-right')} title={identity.email}>{identity.email}</span>
                    </span>
                    {inUse && <span className="shrink-0 text-xs text-muted-foreground">{t('identity.inUse')}</span>}
                    {value?.id === identity.id && <Check aria-hidden="true" className="size-4" />}
                  </CommandItem>
                )
              })}
            </CommandGroup>}
          </CommandList>
        </Command>
        {!loading && (loadError || directory.isFetchNextPageError) && <p role="alert" className="p-2 text-center text-sm text-destructive">{t('identity.loadError')}</p>}
        {!loading && (loadError || directory.hasNextPage) && <Button
          type="button" variant="ghost" size="sm" disabled={directory.isFetching} loading={directory.isFetchingNextPage}
          onClick={async () => {
            if (loadError)
              await directory.refetch()
            else
              await directory.fetchNextPage()
            inputRef.current?.focus()
          }}
        >
          {t(directory.isError ? 'common:refresh' : 'common:loadMore')}
        </Button>}
      </PopoverContent>
    </Popover>
  )
}
