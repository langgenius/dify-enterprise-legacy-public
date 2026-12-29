'use client'

import { Copy, ExternalLink } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { ImProvider } from '@/components/contacts/types'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { callbackSetups, getPlatformGuideUrl } from './provider-setup'

export default function PlatformCallback({ provider, callbackUrl, onBack, onFinish }: {
  provider: ImProvider
  callbackUrl: string
  onBack: () => void
  onFinish: () => void
}) {
  const { t, i18n } = useTranslation('contacts')
  const fieldId = useId()
  const setup = callbackSetups[provider]

  return <div className="space-y-6">
    <div className="space-y-2">
      <Label htmlFor={fieldId}>{t('platform.feishu.callbackUrl')}</Label>
      <div className="flex items-center rounded-md bg-muted pr-1">
        <Input id={fieldId} readOnly value={callbackUrl} className="border-0 shadow-none" onFocus={event => event.target.select()} />
        <Button variant="ghost" size="icon-sm" aria-label={t('platform.feishu.copy')} onClick={async () => {
          try {
            await navigator.clipboard.writeText(callbackUrl)
            toast.success(t('platform.feishu.copied'))
          }
          catch { toast.error(t('platform.feishu.copyFailed')) }
        }}><Copy /></Button>
      </div>
      {setup && <div className="rounded-md bg-muted/50 p-3 text-sm text-muted-foreground">
        {t('platform.feishu.callbackHint')}{' '}
        <a href={setup.consoleUrl} target="_blank" rel="noreferrer" className="text-primary hover:underline">{t('platform.feishu.console', { provider: t(`channel.${provider}`) })}</a>
        <p className="mt-1">{t(`platform.callbackPath.${setup.path}`)}</p>
      </div>}
    </div>
    <DialogFooter className="items-center sm:justify-between">
      <a href={getPlatformGuideUrl(i18n.language, provider)} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-sm text-primary hover:underline">
        {t('platform.feishu.guide')}<ExternalLink className="size-3" aria-hidden="true" />
      </a>
      <div className="flex gap-2">
        <Button variant="outline" size="sm" onClick={onBack}>{t('platform.feishu.back')}</Button>
        <Button size="sm" onClick={onFinish}>{t('platform.feishu.finish')}</Button>
      </div>
    </DialogFooter>
  </div>
}
