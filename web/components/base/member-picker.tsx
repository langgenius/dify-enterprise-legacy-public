'use client'
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDebounce } from 'ahooks'
import { CheckIcon, ChevronsUpDownIcon } from 'lucide-react'
import Loading from '@/components/loading'
import MemberIdentity from './member-identity'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useInfiniteScrollAnchor } from '@/hooks/use-infinite-scroll-anchor'
import { useInfiniteMemberOptions } from '@/services/members'

export type PickedMember = {
  id: string
  name: string
  email: string
}

type MemberPickerProps = {
  workspaceId?: string
  excludeMemberId?: string
  value: PickedMember | null
  onChange: (member: PickedMember) => void
  placeholder?: string
  searchPlaceholder?: string
}

const PAGE_SIZE = 20

const MemberPicker: React.FC<MemberPickerProps> = ({
  workspaceId,
  excludeMemberId,
  value,
  onChange,
  placeholder,
  searchPlaceholder,
}) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const debouncedKeyword = useDebounce(keyword, { wait: 500 })

  const {
    data,
    isLoading,
    isFetchingNextPage,
    hasNextPage,
    fetchNextPage,
  } = useInfiniteMemberOptions({
    workspaceId,
    status: 'active',
    resultsPerPage: PAGE_SIZE,
    email: debouncedKeyword || undefined,
  }, open)

  const members: PickedMember[] = (data?.pages ?? [])
    .flatMap(page => page.data ?? [])
    .flatMap((account) => {
      if (!account?.id || account.id === excludeMemberId)
        return []
      return [{
        id: account.id,
        name: account.name ?? '',
        email: account.email ?? '',
      }]
    })

  const { rootRef, anchorRef } = useInfiniteScrollAnchor({
    hasMore: !!hasNextPage,
    isLoading: isFetchingNextPage,
    onLoadMore: fetchNextPage,
    enabled: open,
  })

  return (
    <Popover
      modal
      open={open}
      onOpenChange={(isOpen) => {
        if (!isOpen)
          setKeyword('')

        setOpen(isOpen)
      }}
    >
      <PopoverTrigger asChild>
        <Button variant='outline' className='w-full justify-between font-normal'>
          <span className={value ? '' : 'text-muted-foreground'}>
            {value ? (value.name || value.email) : placeholder}
          </span>
          <ChevronsUpDownIcon className='h-4 w-4 opacity-50' />
        </Button>
      </PopoverTrigger>
      <PopoverContent className='w-(--radix-popover-trigger-width) p-0' align='start'>
        <Command shouldFilter={false}>
          <CommandInput
            value={keyword}
            onValueChange={setKeyword}
            placeholder={searchPlaceholder}
          />
          <CommandList ref={rootRef} className='max-h-72'>
            <CommandEmpty>
              {isLoading ? <Loading /> : t('noResult', { ns: 'common' })}
            </CommandEmpty>
            <CommandGroup>
              {members.map(member => (
                <CommandItem
                  key={member.id}
                  value={member.id}
                  onSelect={() => {
                    onChange(member)
                    setOpen(false)
                  }}
                >
                  <MemberIdentity name={member.name} email={member.email} className='grow' />
                  <CheckIcon
                    className={`h-4 w-4 shrink-0 ${value?.id === member.id ? 'opacity-100' : 'opacity-0'}`}
                  />
                </CommandItem>
              ))}
            </CommandGroup>
            <div ref={anchorRef} className='h-0' />
            {isFetchingNextPage && <Loading />}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}

export default React.memo(MemberPicker)
