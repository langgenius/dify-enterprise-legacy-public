import Image from 'next/image'
import { useTranslation } from 'react-i18next'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { ContactChannel } from './types'

export default function ChannelIcon({ channel }: { channel: ContactChannel }) {
  const { t } = useTranslation('contacts')
  const label = t(`channel.${channel}`)

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-sm border border-border/50 bg-background shadow-xs focus-visible:outline-2 focus-visible:outline-ring" tabIndex={0}>
          <Image src={`/contacts/${channel}.svg`} alt={label} width={16} height={16} className="size-4" />
        </span>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}
