'use client'

import Link from 'next/link'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { ImPlatform } from '@/components/im-platform/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import ImIdentityPicker from './im-identity-picker'
import type { Contact, ImBinding, ImIdentity } from './types'

type ChangeIdentityDialogProps = {
  contact: Contact
  platform?: ImPlatform
  onClose: () => void
  onCloseAutoFocus: (event: Event) => void
  onSave: (binding: ImBinding | null) => Promise<boolean>
}

export default function ChangeIdentityDialog({ contact, platform, onClose, onCloseAutoFocus, onSave }: ChangeIdentityDialogProps) {
  const { t } = useTranslation('contacts')
  const existingBinding = contact.bindings.find(binding => binding.provider === platform?.provider)
  const original = existingBinding?.identity
  const [identity, setIdentity] = useState(original ?? null)
  const [pending, setPending] = useState<'save' | 'unbind' | null>(null)
  const [error, setError] = useState<'changeIdentity.saveError' | 'changeIdentity.unbindError' | null>(null)
  const busy = pending !== null
  const inUse = Boolean(identity?.bound && identity.id !== original?.id)
  const contactLabel = contact.email && contact.email !== contact.name ? `${contact.name} (${contact.email})` : contact.name

  async function save(next: ImIdentity | null) {
    if (busy || !platform)
      return
    if (next && next.id === original?.id) {
      onClose()
      return
    }
    setPending(next ? 'save' : 'unbind')
    setError(null)
    const errorKey = next ? 'changeIdentity.saveError' : 'changeIdentity.unbindError'
    try {
      const binding = next ? {
        provider: platform.provider,
        identity: next,
      } : null
      if (!await onSave(binding))
        setError(errorKey)
    }
    catch {
      setError(errorKey)
    }
    finally {
      setPending(null)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) onClose() }}>
      <DialogContent showCloseButton={!busy} onCloseAutoFocus={onCloseAutoFocus} className="gap-6 sm:min-h-[238px] sm:max-w-[416px] sm:content-between">
        <DialogHeader className="gap-1.5 text-left">
          <DialogTitle>{t('actions.changeIdentity')}</DialogTitle>
          <DialogDescription className="wrap-anywhere">{t('changeIdentity.description', { contact: contactLabel })}</DialogDescription>
        </DialogHeader>
        {platform
          ? (
            <div className="grid gap-1.5">
              <span className="text-sm font-medium">{t('changeIdentity.contact')}</span>
              <ImIdentityPicker
                platform={platform}
                value={identity}
                onChange={(next) => {
                  setIdentity(next)
                  setError(null)
                }}
                currentIdentityId={original?.id}
                disabled={busy}
                label={t('changeIdentity.contact')}
                displayName
                layout="wide"
              />
            </div>
          )
          : (
            <p className="text-sm text-muted-foreground">
              {t('changeIdentity.connectFirst')}
              {' '}
              <Link href="/dashboard/im-platforms" className="text-primary underline" onClick={onClose}>{t('empty.connectAction')}</Link>
            </p>
          )}
        {error && <p role="alert" className="text-sm text-destructive">{t(error)}</p>}
        <DialogFooter>
          {existingBinding && <Button
            type="button" variant="ghost" className="text-destructive hover:bg-destructive/10 hover:text-destructive sm:me-auto"
            aria-label={t('changeIdentity.unbind')} aria-busy={pending === 'unbind'} disabled={busy}
            loading={pending === 'unbind'} onClick={() => void save(null)}
          >
            {t('changeIdentity.unbind')}
          </Button>}
          <DialogClose asChild><Button type="button" variant="outline" disabled={busy}>{t('cancel', { ns: 'common' })}</Button></DialogClose>
          <Button
            type="button"
            aria-label={t('common:save')}
            aria-busy={pending === 'save'}
            disabled={!platform || !identity || inUse || busy}
            loading={pending === 'save'}
            onClick={() => { if (identity) void save(identity) }}
          >
            {t('save', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
