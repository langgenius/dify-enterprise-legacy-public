'use client'
import { Badge } from '@/components/ui/badge'
import { useTranslation } from 'react-i18next'
import type { ModelTypeEnum } from '../add-models-plugin-credential'
import { MODEL_TYPE_TEXT } from '../add-models-plugin-credential'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'

export default function ModelNameCell({ model, type }: {
  model?: string | null,
  type?: string | null
}) {
  const { t } = useTranslation()
  if (!model)
    return <span>{t('table.officialModel', { ns: 'credentials' })}</span>
  return <div className=''>
    <div className='flex items-center justify-start gap-x-1'>
      <HoverCard>
        <HoverCardTrigger asChild>
          <div className='w-40 truncate'>{model}</div>
        </HoverCardTrigger>
        <HoverCardContent className='w-80 wrap-break-word break-all'>
          {model}
        </HoverCardContent>
      </HoverCard>
      <Badge variant="secondary" className='h-5 shrink-0 px-1 text-xs uppercase'>{MODEL_TYPE_TEXT[type as ModelTypeEnum]}</Badge>
    </div>
  </div>
}
