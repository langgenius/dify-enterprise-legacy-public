import Loading from '@/components/loading'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { useGetCredentialWorkspaceList } from '@/services/credentials'
import { useDebounce } from 'ahooks'
import { PlusCircleIcon } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useCredentialStore } from '../credential-store'
import { useTranslation } from 'react-i18next'

const WorkspaceSelector = () => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const debouncedKeyword = useDebounce(keyword, { wait: 500 })

  const { data, isFetchingNextPage, fetchNextPage, isLoading } = useGetCredentialWorkspaceList({
    name: debouncedKeyword,
    resultsPerPage: 10,
    status: 'normal',
  }, open)
  const anchorRef = useRef<HTMLDivElement>(null)

  const [contentShowed, setContentShowed] = useState(false)
  useEffect(() => {
    if (!open) return
    const hasMore = (data?.pages[0].pagination?.currentPage ?? 0) < (data?.pages[0].pagination?.totalPages ?? 0)
    let observer: IntersectionObserver | undefined
    if (contentShowed && anchorRef.current) {
      observer = new IntersectionObserver((entries) => {
        if (entries[0].isIntersecting && !isFetchingNextPage && hasMore)
          fetchNextPage()
      }, { rootMargin: '4px' })
      observer.observe(anchorRef.current)
    }
    return () => observer?.disconnect()
  }, [isFetchingNextPage, fetchNextPage, anchorRef, data, open, contentShowed])

  const selectedWorkspaces = useCredentialStore(s => s.credentialSelectedWorkspace)
  const setCredentialPolicySelectedWorkspace = useCredentialStore(s => s.setCredentialSelectedWorkspace)

  return <Popover modal open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      <Button size='sm' className='rounded-full bg-primary'><PlusCircleIcon className='h-3 w-3' /><span>{t('add', { ns: 'common' })}</span></Button>
    </PopoverTrigger>
    <PopoverContent onCloseAutoFocus={() => {
      setContentShowed(false)
    }} onOpenAutoFocus={() => setContentShowed(true)} className='w-80 p-0' align='start'>
      <Command shouldFilter={false}>
        <CommandInput value={keyword} onValueChange={setKeyword} placeholder={t('workspaceSelector.searchWorkspace', { ns: 'credentials' })} />
        <CommandList>
          <CommandEmpty>{isLoading ? <Loading /> : t('noResult', { ns: 'common' })}</CommandEmpty>
          <CommandGroup>
            {data?.pages?.map(page =>
              page.data?.map(workspace => (
                <CommandItem asChild key={workspace.id} value={workspace.id} onSelect={() => {
                  const isExists = selectedWorkspaces.some(item => item.id === workspace.id)
                  if (isExists)
                    setCredentialPolicySelectedWorkspace(selectedWorkspaces.filter(item => item.id !== workspace.id))
                  else
                    setCredentialPolicySelectedWorkspace([...selectedWorkspaces, workspace])
                }}>
                  <div className='flex items-center gap-x-2'>
                    <Checkbox checked={selectedWorkspaces.some(item => item.id === workspace.id)} onCheckedChange={() => {
                      const isExists = selectedWorkspaces.some(item => item.id === workspace.id)
                      if (isExists)
                        setCredentialPolicySelectedWorkspace(selectedWorkspaces.filter(item => item.id !== workspace.id))
                      else
                        setCredentialPolicySelectedWorkspace([...selectedWorkspaces, workspace])
                    }} />
                    <Avatar className="h-6 w-6 shrink-0 bg-primary">
                      <AvatarFallback className="text-xs uppercase">{workspace.name?.[0]}</AvatarFallback>
                    </Avatar>
                    <span>{workspace.name ?? '-'}</span>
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

export default WorkspaceSelector
