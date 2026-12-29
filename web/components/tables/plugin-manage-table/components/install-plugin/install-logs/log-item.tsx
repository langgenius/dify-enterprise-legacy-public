import Loading from '@/components/loading'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useGetPluginInstallTaskLogs } from '@/services/plugin-manage'
import type { FC } from 'react'
import { useTranslation } from 'react-i18next'

type LogItemProps = {
  taskId: string
  open: boolean
  message?: string
}
const LogItem: FC<LogItemProps> = ({ taskId, open, message }) => {
  const { t } = useTranslation()
  const { isLoading, data } = useGetPluginInstallTaskLogs({
    taskId,
    enabled: open,
  })
  if (!taskId || !open)
    return null
  if (isLoading)
    return <Loading />
  if (!data || !data.logs) {
    return <div className='rounded-b-md bg-zinc-800 text-white'>
      <p className="p-4 text-center text-sm">{message || t('installTask.logs.noLogs', { ns: 'pluginManage' })}</p>
    </div>
  }
  return <ScrollArea className='h-96'>
    <div className='rounded-b-md bg-zinc-800 text-white'>
      <p className="p-4 text-sm whitespace-pre-wrap">
        {data.logs}
      </p>
    </div>
  </ScrollArea>
}

export default LogItem
