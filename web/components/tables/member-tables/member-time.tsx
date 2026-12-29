import type { Dayjs } from 'dayjs'
import type { PropsWithChildren } from 'react'
import { createContext, memo, useContext, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import dayjs from '@/hooks/use-dayjs'

const MemberTableMinute = createContext(0)

export function MemberTableClock({ children }: PropsWithChildren) {
  const [minute, setMinute] = useState(0)
  useEffect(() => {
    const timer = window.setInterval(() => setMinute(minute => minute + 1), 60_000)
    return () => window.clearInterval(timer)
  }, [])

  return <MemberTableMinute value={minute}>{children}</MemberTableMinute>
}

function RelativeTime({ time }: { time: Dayjs }) {
  useContext(MemberTableMinute)
  const { i18n } = useTranslation()
  const language = i18n.language ?? 'en'
  const locale = language.startsWith('zh') ? 'zh-cn' : language.startsWith('ja') ? 'ja' : 'en'
  return time.locale(locale).fromNow()
}

export const MemberTime = memo(({ timestamp, relative }: {
  timestamp: string | undefined
  relative?: boolean
}) => {
  if (!timestamp)
    return '-'

  const time = dayjs(timestamp)
  if (!time.isValid())
    return '-'

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <time
          dateTime={timestamp}
          tabIndex={0}
          className="block truncate rounded-sm tabular-nums focus-visible:outline-2 focus-visible:outline-primary/60"
        >
          {relative ? <RelativeTime time={time} /> : time.format('YYYY-MM-DD')}
        </time>
      </TooltipTrigger>
      <TooltipContent sideOffset={4} className="whitespace-nowrap tabular-nums">
        {time.format('YYYY-MM-DD HH:mm:ss')}
      </TooltipContent>
    </Tooltip>
  )
})
