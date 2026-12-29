'use client'
import Loading from '@/components/loading'
import { Accordion, AccordionContent, AccordionItem } from '@/components/ui/accordion'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useCleanUpPluginInstallTasks, useListPluginInstallTasks } from '@/services/plugin-manage'
import { useDebounceFn } from 'ahooks'
import type { FC } from 'react'
import { useCallback, useEffect, useRef, useState } from 'react'
import LogItem from './log-item'
import PluginAvatar from '@/components/base/plugin-avatar'
import { useGetLanguage } from '@/context/i18n'
import { Badge } from '@/components/ui/badge'
import { TaskStatus } from '@/types/common'
import { cn } from '@/lib/utils'
import { ChevronDownIcon } from 'lucide-react'
import * as AccordionPrimitive from '@radix-ui/react-accordion'
import { useTranslation } from 'react-i18next'
import { useDayjs } from '@/hooks/use-dayjs'
import type { ListInstallTasksItem } from '@/server/api/plugin_manager'
import { usePluginManageStore } from '../../../store'

type PluginInstallLogsProps = {
  open?: boolean
  onOpenChange?: (open: boolean) => void
}

const PluginInstallLogs: FC<PluginInstallLogsProps> = ({ open, onOpenChange }) => {
  const { t } = useTranslation()
  const { data, isFetchingNextPage, fetchNextPage, isLoading, isSuccess } = useListPluginInstallTasks({ enabled: open })
  const observerRef = useRef<IntersectionObserver | null>(null)
  const scrollAreaRef = useRef<HTMLDivElement>(null)
  const anchorRef = useRef<HTMLDivElement>(null)
  const features = usePluginManageStore(s => s.features)
  const isRunInDocker = features.serverless?.enabled === false
  const isAnimationEndedRef = useRef(false)
  const { mutateAsync: cleanUpPluginInstallTasks, isPending: isCleaningUpPluginInstallTasks } = useCleanUpPluginInstallTasks()
  const { run: fetchNextPageDebounced } = useDebounceFn(() => {
    fetchNextPage()
  }, { wait: 500 })

  const [openedAccordion, setOpenedAccordion] = useState<string>()

  const listenScroll = useCallback(() => {
    if (!open) return
    if (anchorRef.current && scrollAreaRef.current) {
      if (observerRef.current)
        observerRef.current.disconnect()

      observerRef.current = new IntersectionObserver((entries) => {
        const lastPage = data?.pages[data.pages.length - 1]
        const currentPage = lastPage?.pagination?.currentPage
        const totalPages = lastPage?.pagination?.totalPages
        const hasMore = currentPage && totalPages ? currentPage < totalPages : false
        if (entries[0].isIntersecting && !isFetchingNextPage && hasMore)
          fetchNextPageDebounced()
      }, {
        rootMargin: '2px',
        root: scrollAreaRef.current,
      })
      observerRef.current.observe(anchorRef.current)
    }
  }, [anchorRef, scrollAreaRef, data, isFetchingNextPage, fetchNextPageDebounced, open])

  useEffect(() => {
    if (isAnimationEndedRef.current && isSuccess && !isLoading && open)
      listenScroll()
  }, [isSuccess, isLoading, open, listenScroll])

  useEffect(() => {
    if (!open) {
      isAnimationEndedRef.current = false
      observerRef.current?.disconnect()
    }
  }, [open])

  const hasData = data && data.pages && data.pages[0].data && data.pages[0].data.length > 0

  return <Dialog modal={true} open={open} onOpenChange={(v) => {
    onOpenChange?.(v)
  }}>
    <DialogContent className='w-[780px] px-0 sm:max-w-[780px] lg:w-[960px] lg:max-w-[960px]' onAnimationEnd={() => {
      isAnimationEndedRef.current = true
      if (isSuccess && !isLoading && open)
        listenScroll()
    }}>
      <DialogHeader className='px-6'>
        <DialogTitle>{t('installTask.logs.title', { ns: 'pluginManage' })}</DialogTitle>
        <DialogDescription className='flex items-center justify-between'>
          <span>{t('installTask.logs.description', { ns: 'pluginManage' })}</span>
          <Button variant='ghost' className='h-6 p-1 text-primary' size='sm' onClick={() => {
            cleanUpPluginInstallTasks()
          }} disabled={isCleaningUpPluginInstallTasks} loading={isCleaningUpPluginInstallTasks}>
            {t('installTask.logs.clearAll', { ns: 'pluginManage' })}
          </Button>
        </DialogDescription>
      </DialogHeader>
      <ScrollArea ref={scrollAreaRef} className="h-128 px-6">
        {hasData
          && <Accordion type="single" collapsible onValueChange={v => setOpenedAccordion(v)} value={openedAccordion}>
            {data?.pages.map((page) => {
              return page.data?.map((task) => {
                if (isRunInDocker)
                  return <AccordionItemForDocker key={task.id} task={task} openedAccordion={openedAccordion} setOpenedAccordion={setOpenedAccordion} />
                return <AccordionItemForK8s key={task.id} task={task} openedAccordion={openedAccordion} setOpenedAccordion={setOpenedAccordion} />
              })
            })}
          </Accordion>}
        {!hasData && !isLoading && !isFetchingNextPage
          && <div className='flex h-96 w-full items-center justify-center'>
            <span className='text-sm text-gray-500'>{t('installTask.logs.noLogs', { ns: 'pluginManage' })}</span>
          </div>
        }
        <div ref={anchorRef} className='mb-2 h-0'></div>
        {(isLoading || isFetchingNextPage) && <div className='flex w-full justify-center'><Loading /></div>}
      </ScrollArea>
    </DialogContent>
  </Dialog>
}

type AccordionItemProps = {
  task: ListInstallTasksItem
  openedAccordion: string | undefined
  setOpenedAccordion: (v: string) => void
}

function AccordionItemForDocker(props: AccordionItemProps) {
  const dayjs = useDayjs()
  const lang = useGetLanguage()
  const { t } = useTranslation()
  const { task, openedAccordion, setOpenedAccordion } = props
  const plugin = task.plugins?.[0]
  return <AccordionItem className='mb-4 rounded-md border p-4' key={task.id} value={task.id!.toString()} onClick={() => {
    setOpenedAccordion(openedAccordion === task.id!.toString() ? '' : task.id!.toString())
  }}>
    <AccordionPrimitive.Header className="flex">
      <AccordionPrimitive.Trigger
        className={cn(
          'flex flex-1 items-center justify-between text-left system-sm font-normal transition-all [&[data-state=open]>svg]:rotate-0',
        )}
      >
        <div className='flex w-full cursor-pointer items-center gap-x-4'>
          <PluginAvatar className='h-9 w-9 rounded-md' plugin={{
            name: plugin?.pluginId,
            icon: plugin?.icon,
          }} />
          <div className='flex grow flex-col gap-y-2'>
            <div className='flex items-center gap-x-4'>
              <span>{plugin?.labels?.[lang] ?? plugin?.labels?.en_US}</span>
              <Badge variant='outline' className='text-xs font-normal text-muted-foreground'>{plugin?.version ?? '-'}</Badge>
            </div>
            <span className='text-muted-foreground'>{plugin?.pluginId}</span>
          </div>
          <div className='flex shrink-0 flex-col justify-between gap-y-1'>
            <div className='flex items-center justify-between gap-x-1'>
              <div className='flex items-center gap-x-1'>
                <div className={cn('h-2 w-2 shrink-0 rounded-[2px] shadow-xs', plugin?.status === TaskStatus.failed ? 'bg-destructive shadow-destructive' : 'bg-primary shadow-primary')} />
                <span className={cn(plugin?.status === TaskStatus.failed ? 'text-destructive' : 'text-primary')}>{t(`installTask.logs.installStatus.${plugin?.status}`, { ns: 'pluginManage' })}</span>
              </div>
            </div>
            <span className='text-muted-foreground'>{dayjs(task?.createdAt).fromNow()}</span>
          </div>
        </div>
      </AccordionPrimitive.Trigger>
    </AccordionPrimitive.Header>
    <AccordionContent className='mt-4 p-0'>
      {openedAccordion === task.id!.toString() && <div className='rounded-b-md bg-zinc-800 text-white'>
        <p className="p-4 text-sm whitespace-pre-wrap">{task.plugins?.[0]?.message || t('installTask.logs.noLogs', { ns: 'pluginManage' })}</p>
      </div>}
    </AccordionContent>
  </AccordionItem>
}

function AccordionItemForK8s(props: AccordionItemProps) {
  const dayjs = useDayjs()
  const lang = useGetLanguage()
  const { t } = useTranslation()
  const { task, openedAccordion, setOpenedAccordion } = props
  const plugin = task.plugins?.[0]
  return <AccordionItem className='mb-4 rounded-md border p-4' key={task.id} value={task.id!.toString()}
    onClick={() => {
      setOpenedAccordion(openedAccordion === task.id!.toString() ? '' : task.id!.toString())
    }}>
    <AccordionPrimitive.Header className="flex">
      <AccordionPrimitive.Trigger
        className={cn(
          'flex flex-1 items-center justify-between text-left system-sm font-normal transition-all [&[data-state=open]>svg]:rotate-0',
        )}
      >
        <div className='flex w-full cursor-pointer items-center gap-x-4'>
          <PluginAvatar className='h-9 w-9 rounded-md' plugin={{
            name: plugin?.pluginId,
            icon: plugin?.icon,
          }} />
          <div className='flex grow flex-col gap-y-2'>
            <div className='flex items-center gap-x-4'>
              <span>{plugin?.labels?.[lang] ?? plugin?.labels?.en_US}</span>
              <Badge variant='outline' className='text-xs font-normal text-muted-foreground'>{plugin?.version ?? '-'}</Badge>
            </div>
            <span className='text-muted-foreground'>{plugin?.pluginId}</span>
          </div>
          <div className='flex shrink-0 flex-col justify-between gap-y-1'>
            <div className='flex items-center justify-between gap-x-1'>
              <div className='flex items-center gap-x-1'>
                <div className={cn('h-2 w-2 shrink-0 rounded-[2px] shadow-xs', plugin?.status === TaskStatus.failed ? 'bg-destructive shadow-destructive' : 'bg-primary shadow-primary')} />
                <span className={cn(plugin?.status === TaskStatus.failed ? 'text-destructive' : 'text-primary')}>{t(`installTask.logs.installStatus.${plugin?.status}`, { ns: 'pluginManage' })}</span>
              </div>
              <ChevronDownIcon className={cn('h-4 w-4 shrink-0 -rotate-90 text-muted-foreground transition-transform duration-200', openedAccordion === task.id && 'rotate-0')} />
            </div>
            <span className='text-muted-foreground'>{dayjs(task?.createdAt).fromNow()}</span>
          </div>
        </div>
      </AccordionPrimitive.Trigger>
    </AccordionPrimitive.Header>
    <AccordionContent className='mt-4 p-0'>
      {openedAccordion === task.id!.toString() && <LogItem taskId={task.id!.toString()} message={task.plugins?.[0]?.message} open={openedAccordion === task.id!.toString()} />}
    </AccordionContent>
  </AccordionItem>
}

export default PluginInstallLogs
