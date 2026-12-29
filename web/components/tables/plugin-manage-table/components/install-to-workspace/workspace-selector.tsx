import Loading from '@/components/loading'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { ScrollArea } from '@/components/ui/scroll-area'
import type { Workspace } from '@/server/api/plugin_manager'
import { useGetCredentialWorkspaceList } from '@/services/credentials'
import { useDebounce, useDebounceFn } from 'ahooks'
import { Loader2, PlusCircleIcon } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

type WorkspaceSelectorProps = {
  value?: Workspace[]
  disabled?: boolean
  disabledReason?: string
  renderInstalledVersion?: (workspace: Workspace) => React.ReactNode
  onChange?: (selectedWorkspaces: Workspace[]) => void
}

const WorkspaceSelector = ({ renderInstalledVersion, onChange, value, disabled, disabledReason }: WorkspaceSelectorProps) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const mappedValue = useMemo(() => value?.map(ws => ({
    id: ws.id,
    name: ws.name,
    owner: ws.owner,
    status: ws.status,
    createdAt: ws.createdAt,
  })) ?? [], [value])
  const initialValueRef = useRef<Workspace[]>(mappedValue)
  const [selectedWorkspaces, setSelectedWorkspaces] = useState<Workspace[]>(mappedValue)
  const [animationEnded, setAnimationEnded] = useState(false)
  const debouncedKeyword = useDebounce(keyword, { wait: 500 })

  const [prevValue, setPrevValue] = useState(value)
  const isInternalUpdateRef = useRef(false)
  if (value !== prevValue && !isInternalUpdateRef.current) {
    setPrevValue(value)
    setSelectedWorkspaces(mappedValue)
  }
  isInternalUpdateRef.current = false

  const [isSelectingAll, setIsSelectingAll] = useState(false)
  const [hasSelectedAll, setHasSelectedAll] = useState(false)
  const { data, isFetchingNextPage, fetchNextPage, isLoading, hasNextPage } = useGetCredentialWorkspaceList({
    name: debouncedKeyword,
    resultsPerPage: 20,
    status: 'normal',
  }, open)
  const { run: fetchDebounced } = useDebounceFn(() => {
    fetchNextPage()
  }, { wait: 200 })
  const scrollRef = useRef<HTMLDivElement>(null)
  const anchorRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open)
      return
    if (!data)
      return
    let observer: IntersectionObserver | undefined
    if (scrollRef.current && anchorRef.current) {
      observer = new IntersectionObserver((entries) => {
        const hasMore = (data?.pages[0].pagination?.currentPage ?? 0) < (data?.pages[0].pagination?.totalPages ?? 0)
        if (entries[0].isIntersecting && !isFetchingNextPage && hasMore)
          fetchDebounced()
      }, {
        rootMargin: '4px',
        root: scrollRef.current,
      })
      observer.observe(anchorRef.current)
    }
    return () => observer?.disconnect()
  }, [animationEnded, data, fetchDebounced, isFetchingNextPage, open])

  const handleSelectAll = useCallback(async () => {
    setIsSelectingAll(true)
    try {
      let allData = data
      if (hasNextPage) {
        let result = await fetchNextPage()
        while (result.hasNextPage)
          result = await fetchNextPage()
        allData = result.data
      }
      const allWorkspaces = allData?.pages?.flatMap(page => page.data ?? []) ?? []
      isInternalUpdateRef.current = true
      setSelectedWorkspaces(allWorkspaces)
      onChange?.(allWorkspaces)
      setHasSelectedAll(true)
    }
    finally {
      setIsSelectingAll(false)
    }
  }, [data, hasNextPage, fetchNextPage, onChange])

  return <Popover modal open={open} onOpenChange={(v) => {
    setOpen(v)
    if (v)
      initialValueRef.current = mappedValue
    else
      setKeyword('')
  }}>
    <PopoverTrigger asChild>
      <Button size='sm' variant='default' disabled={disabled} title={disabled ? disabledReason : undefined} className='rounded-full bg-primary/10 text-primary hover:bg-primary/20'>
        <PlusCircleIcon className='h-3 w-3' />
        <span>{t('installManage.addWorkspaceBtn', { ns: 'pluginManage' })}</span>
      </Button>
    </PopoverTrigger>
    <PopoverContent onAnimationEnd={() => {
      setAnimationEnded(true)
    }} className='w-80 p-0' align='start'>
      <Command shouldFilter={false}>
        <CommandInput value={keyword} onValueChange={setKeyword} placeholder={t('workspaceSelector.searchWorkspace', { ns: 'credentials' })} />
        <div className="flex items-center justify-between border-b px-3 py-2">
          <span className="text-sm text-gray-500">
            {selectedWorkspaces.length > 0
              ? t('distribute.selectedWorkspaces', {
                ns: 'credentials',
                count: selectedWorkspaces.length,
              })
              : t('noSelection', { ns: 'common' })
            }
          </span>
          <Button
            variant="ghost"
            size="sm"
            className="h-7 bg-blue-500 text-xs text-white hover:bg-blue-600 disabled:opacity-50"
            disabled={isSelectingAll || isLoading}
            onClick={() => {
              if (hasSelectedAll) {
                isInternalUpdateRef.current = true
                setSelectedWorkspaces(initialValueRef.current)
                onChange?.(initialValueRef.current)
                setHasSelectedAll(false)
              }
              else {
                handleSelectAll()
              }
            }}
          >
            {isSelectingAll && <Loader2 className="h-3 w-3 animate-spin" />}
            {hasSelectedAll ? t('deselectAll', { ns: 'common' }) : t('selectAll', { ns: 'common' })}
          </Button>
        </div>
        <ScrollArea className='h-96' ref={scrollRef}>
          <CommandList className='max-h-none overflow-auto'>
            <CommandEmpty>{isLoading ? <Loading /> : t('noResult', { ns: 'common' })}</CommandEmpty>
            <CommandGroup>
              {data?.pages?.map(page =>
                page.data?.map(workspace => (
                  <CommandItem key={workspace.id} value={workspace.id}>
                    <div className='flex w-full items-center gap-x-2'>
                      <Checkbox
                        checked={selectedWorkspaces.findIndex(ws => ws.id === workspace.id) !== -1}
                        onCheckedChange={(checked) => {
                          isInternalUpdateRef.current = true
                          const workspaces = checked
                            ? [...selectedWorkspaces, workspace]
                            : selectedWorkspaces.filter(ws => ws.id !== workspace.id)
                          setSelectedWorkspaces(workspaces)
                          onChange?.(workspaces)
                          setHasSelectedAll(false)
                        }}
                      />
                      <Avatar className="h-6 w-6 shrink-0 bg-primary">
                        <AvatarFallback className="bg-primary text-xs text-primary-foreground uppercase">{workspace.name?.[0]}</AvatarFallback>
                      </Avatar>
                      <span>{workspace.name ?? '-'}</span>
                      {renderInstalledVersion?.(workspace)}
                    </div>
                  </CommandItem>
                )),
              )}
            </CommandGroup>
            <div ref={anchorRef} className='mb-2 h-0'></div>
            {isFetchingNextPage && <Loading />}
          </CommandList>
        </ScrollArea>
      </Command>
    </PopoverContent>
  </Popover >
}

export default WorkspaceSelector
