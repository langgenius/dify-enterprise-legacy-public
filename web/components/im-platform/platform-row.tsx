import Image from 'next/image'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { ImProvider } from '@/components/contacts/types'

export default function PlatformRow({ provider, description, children }: {
  provider: ImProvider
  description?: string
  children: ReactNode
}) {
  const { t } = useTranslation('contacts')
  return (
    <li className="flex min-h-16 flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border bg-muted/30 px-3 py-2">
      <span className="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-background">
        <Image src={`/contacts/${provider}.svg`} width={24} height={24} alt="" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="text-sm font-semibold">{t(`channel.${provider}`)}</div>
        <div className="text-xs break-words text-muted-foreground">{description ?? t(`platform.description.${provider}`)}</div>
      </div>
      <div className="ml-auto flex items-center gap-1">{children}</div>
    </li>
  )
}
