'use client'
import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { useGetInstalledModelList } from '@/services/credentials'
import type { ListInstalledPluginItem } from '@/server/api/plugin_manager'
import type { SelectProps } from '@radix-ui/react-select'
import { useDebounce } from 'ahooks'
import { CheckIcon, ChevronDownIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { type FC, memo, useCallback, useEffect, useRef, useState } from 'react'
import PluginAvatar from '../../../base/plugin-avatar'
import { useTranslation } from 'react-i18next'

type ModelSelectorProps = Omit<SelectProps, 'value' | 'onValueChange'> & {
  value?: string | string[] | null
  selectedPlugin?: ListInstalledPluginItem | ListInstalledPluginItem[] | null
  footer?: ReactNode
  trigger?: ReactNode
  closeOnSelect?: boolean
  onValueChange?: (value: string, item: ListInstalledPluginItem) => void
}

const ModelSelector: FC<ModelSelectorProps> = (props) => {
  const { t } = useTranslation()
  const closeOnSelect = props.closeOnSelect ?? true
  const selectedPlugin = props.selectedPlugin
  const [open, setOpen] = useState(false)

  const [keyword, setKeyword] = useState('')
  const debouncedKeyword = useDebounce(keyword, { wait: 500 })
  const anchorRef = useRef<HTMLDivElement>(null)

  const { data, isFetchingNextPage, isLoading, fetchNextPage } = useGetInstalledModelList({
    resultsPerPage: 10,
    keyword: debouncedKeyword,
  })
  const [contentShowed, setContentShowed] = useState(false)
  useEffect(() => {
    if (!open) return
    const hasMore = (data?.pages[0].pagination?.currentPage ?? 0) < (data?.pages[0].pagination?.totalPages ?? 0)
    let observer: IntersectionObserver | undefined
    if (contentShowed && anchorRef.current) {
      observer = new IntersectionObserver((entries) => {
        if (entries[0].isIntersecting && !isLoading && hasMore)
          fetchNextPage()
      }, { rootMargin: '4px' })
      observer.observe(anchorRef.current)
    }
    return () => observer?.disconnect()
  }, [isLoading, fetchNextPage, anchorRef, data, contentShowed, open])

  const handleSelect = (value: string, item: ListInstalledPluginItem) => {
    props.onValueChange?.(value, item)
    closeOnSelect && setOpen(false)
  }
  const renderSelectedPluginCount = useCallback(() => {
    if (selectedPlugin) {
      if (Array.isArray(selectedPlugin)) {
        return <div className='flex items-center gap-x-1'>
          <span>{selectedPlugin[0]?.name}</span>
          <span className='h-8 w-8 bg-muted'>+ {selectedPlugin.length - 1}</span>
        </div>
      }
      else {
        return <span>{selectedPlugin.name}</span>
      }
    }
    else if (props.value) {
      let plugin: ListInstalledPluginItem | null = null
      data?.pages.forEach((page) => {
        const found = page.data?.find(item => item.pluginId === props.value)
        if (found)
          plugin = found
      })
      if (plugin !== null)
        return <span>{(plugin as ListInstalledPluginItem).name}</span>
      else
        return <span>{props.value}</span>
    }
    else {
      return t('modelSelector.selectModel', { ns: 'credentials' })
    }
  }, [data?.pages, props.value, selectedPlugin, t])
  return <Popover modal open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      {
        props.trigger ? props.trigger
          : <Button disabled={props.disabled} variant="outline" className="w-full justify-between px-3">
            <span className='font-normal'>{renderSelectedPluginCount()}</span>
            <ChevronDownIcon className="h-3 w-3 text-muted-foreground" />
          </Button>
      }
    </PopoverTrigger>
    <PopoverContent onCloseAutoFocus={() => {
      setContentShowed(false)
    }} onOpenAutoFocus={() => setContentShowed(true)} className="w-80 p-0">
      <div className="flex flex-col">
        <div className='p-2'>
          <Label>{t('modelSelector.selectFromInstalledModels', { ns: 'credentials' })}</Label>
        </div>
        <Command shouldFilter={false} className='pb-1'>
          <CommandInput placeholder={t('modelSelector.searchModel', { ns: 'credentials' })} onValueChange={v => setKeyword(v)} />
          <CommandList>
            <CommandEmpty>{isLoading ? <Loading /> : t('noResult', { ns: 'common' })}</CommandEmpty>
            <CommandGroup>
              {
                data?.pages.map((page) => {
                  return page.data?.map((model, i) => {
                    return <CommandItem asChild key={`${model.pluginId}_${i}`} value={model.pluginId} onSelect={(v) => {
                      handleSelect(v, model)
                    }}>
                      <div className='flex items-center justify-between'>
                        <div className='flex items-center gap-x-2'>
                          <PluginAvatar plugin={model} />
                          <span>{model.name}</span>
                        </div>
                        <div className='flex items-center gap-x-1'>
                          <span className='system-sm text-muted-foreground'>{model.author}</span>
                          <ShowCheckIcon value={model.pluginId!} selectedPlugin={selectedPlugin} />
                        </div>
                      </div>
                    </CommandItem>
                  })
                })
              }
            </CommandGroup>
            <div ref={anchorRef} className='mb-1 h-0'></div>
            {isFetchingNextPage && <Loading />}
          </CommandList>
        </Command>
        {props.footer && <>
          <Separator />
          {props.footer}
        </>
        }
      </div>
    </PopoverContent>
  </Popover>
}

function ShowCheckIcon({ value, selectedPlugin }: {
  value: string;
  selectedPlugin?: ListInstalledPluginItem | ListInstalledPluginItem[] | null
}) {
  let showIcon = false
  if (!selectedPlugin) showIcon = false
  else if (Array.isArray(selectedPlugin))
    showIcon = selectedPlugin.some(plugin => plugin.pluginId === value)
  else
    showIcon = selectedPlugin.pluginId === value
  return <CheckIcon className={`h-4 w-4 ${showIcon ? 'text-primary' : 'invisible'}`} />
}

export default memo(ModelSelector)
