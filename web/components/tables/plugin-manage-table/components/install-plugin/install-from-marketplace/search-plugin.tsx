'use client'
import Loading from '@/components/loading'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { getPluginIconUrlFromMarketplace, useGetPluginFromMarketplace } from '@/services/plugin-manage'
import type { PluginFromMarketplace } from '@/types/common'
import { useDebounce } from 'ahooks'
import type { FC, PropsWithChildren } from 'react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

type SearchPluginFromMarketplaceProps = {
  onSelect: (value: PluginFromMarketplace) => void
}

const SearchPluginFromMarketplace: FC<PropsWithChildren<SearchPluginFromMarketplaceProps>> = ({ children, onSelect }) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const debouncedKeyword = useDebounce(keyword, { wait: 500 })

  const { data, isFetchingNextPage, fetchNextPage, isLoading } = useGetPluginFromMarketplace({
    key: debouncedKeyword,
    pageSize: 20,
  }, open)
  const anchorRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const currentTotalCount = data?.pages.reduce((acc, data) => {
      if (data.plugins)
        return acc + data.plugins.length
      return acc
    }, 0) ?? 0
    const hasMore = currentTotalCount < (data?.pages[0].total ?? 0)
    let observer: IntersectionObserver | undefined
    if (anchorRef.current) {
      observer = new IntersectionObserver((entries) => {
        if (entries[0].isIntersecting && !isFetchingNextPage && hasMore)
          fetchNextPage()
      }, { rootMargin: '4px' })
      observer.observe(anchorRef.current)
    }
    return () => observer?.disconnect()
  }, [isFetchingNextPage, fetchNextPage, anchorRef, data, open])

  return <Popover modal={true} open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>{children}</PopoverTrigger>
    <PopoverContent className='w-80 p-0' align='start'>
      <Command shouldFilter={false}>
        <CommandInput value={keyword} onValueChange={setKeyword} placeholder={t('installPlugin.installFromMarketplace.searchPlugin', { ns: 'pluginManage' })} />
        <CommandList>
          <CommandEmpty>{isLoading ? <Loading /> : t('noResult', { ns: 'common' })}</CommandEmpty>
          <CommandGroup>
            {data?.pages?.map(page =>
              page.plugins?.map(plugin => (
                <CommandItem key={plugin.plugin_id} value={plugin.plugin_id} onSelect={() => {
                  onSelect(plugin)
                  setOpen(false)
                }}>
                  <div className='flex items-center gap-x-4' >
                    <Avatar className="h-6 w-6 shrink-0 rounded-md">
                      <AvatarImage src={getPluginIconUrlFromMarketplace(plugin.plugin_id)} alt="plugin icon" />
                      <AvatarFallback className="text-xs uppercase">{plugin.name?.[0]}</AvatarFallback>
                    </Avatar>
                    <span>{plugin.name ?? '-'}</span>
                    <Badge variant='secondary' className='ml-auto px-1 text-xs text-muted-foreground uppercase'>{plugin.category}</Badge>
                  </div>
                </CommandItem>
              )),
            )}
          </CommandGroup>
          <div ref={anchorRef} className='mb-2 h-0'></div>
          {isFetchingNextPage && <Loading />}
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
}

export default SearchPluginFromMarketplace
