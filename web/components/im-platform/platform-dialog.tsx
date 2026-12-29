'use client'

import { ExternalLink, Play } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { ImProvider } from '@/components/contacts/types'
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'
import { hasCompletePlatformCredentials } from './im-api-adapter'
import PlatformCallback from './platform-callback'
import { callbackSetups, getPlatformGuideUrl } from './provider-setup'
import type { PlatformCredentials } from './types'

type OptionalSecret = 'appToken' | 'verificationToken' | 'encryptKey'
type CredentialField = 'appId' | 'corpId' | 'tenantId' | 'secret' | 'signingSecret' | 'botToken' | OptionalSecret

export type PlatformSaveValues = Partial<Record<CredentialField, string>> & {
  provider: ImProvider
  channelId?: string
  configVersion?: string
  appId: string
  replace?: boolean
  clearedFields?: OptionalSecret[]
}

export type PlatformSaveResult = {
  channelId: string
  configVersion: string
  webhookUrl?: string
}

export type PlatformSaveOutcome = PlatformSaveResult | 'replacement-required'
export type PlatformTestResult = {
  connected: boolean,
  description?: string
}

type PlatformDialogProps = {
  provider: ImProvider
  channelId?: string
  configVersion?: string
  initialAppId?: string
  initialCorpId?: string
  initialTenantId?: string
  hasAppToken?: boolean
  initialCredentials?: PlatformCredentials
  webhookUrl?: string
  replacing?: boolean
  displayIdentifier?: string
  onClose: () => void
  onSave: (values: PlatformSaveValues) => Promise<PlatformSaveOutcome>
  onTest: (values: PlatformSaveValues) => Promise<PlatformTestResult>
}

const feishuFields: CredentialField[] = ['appId', 'secret', 'verificationToken', 'encryptKey']
const fields: Record<ImProvider, CredentialField[]> = {
  feishu: feishuFields,
  lark: feishuFields,
  slack: ['appId', 'secret', 'signingSecret', 'botToken', 'appToken'],
  dingtalk: ['corpId', 'appId', 'secret'],
  ms_teams: ['tenantId', 'appId', 'secret'],
  we_com: ['corpId', 'appId', 'secret'],
}
const clearLabels = {
  appToken: 'platform.dialog.clearAppToken',
  verificationToken: 'platform.dialog.clearVerificationToken',
  encryptKey: 'platform.dialog.clearEncryptKey',
} as const

function isOptionalSecret(field: CredentialField): field is OptionalSecret {
  return field === 'appToken' || field === 'verificationToken' || field === 'encryptKey'
}

export default function PlatformDialog({ provider, channelId, configVersion, initialAppId, initialCorpId, initialTenantId, hasAppToken, initialCredentials, webhookUrl, replacing = false, displayIdentifier, onClose, onSave, onTest }: PlatformDialogProps) {
  const { t, i18n } = useTranslation('contacts')
  const fieldId = useId()
  const form = useRef<HTMLFormElement>(null)
  const [revision, setRevision] = useState({
    channelId,
    configVersion,
  })
  const [editing, setEditing] = useState(initialAppId !== undefined)
  const [replace, setReplace] = useState(replacing)
  const [confirmTenant, setConfirmTenant] = useState(false)
  const [callback, setCallback] = useState(webhookUrl)
  const [showCallback, setShowCallback] = useState(Boolean(webhookUrl))
  const [draft, setDraft] = useState<Partial<Record<CredentialField, string>>>({
    appId: initialAppId,
    corpId: initialCorpId,
    tenantId: initialTenantId,
  })
  const [stored, setStored] = useState({
    appToken: Boolean(hasAppToken),
    verificationToken: Boolean(initialCredentials?.hasVerificationToken),
    encryptKey: Boolean(initialCredentials?.hasEncryptKey),
  })
  const [cleared, setCleared] = useState<OptionalSecret[]>([])
  const [edited, setEdited] = useState(false)
  const [invalid, setInvalid] = useState<CredentialField | null>(null)
  const [pending, setPending] = useState<'test' | 'save' | null>(null)
  const [error, setError] = useState('')
  const [tested, setTested] = useState(false)
  const name = t(`channel.${provider}`)
  const hasSteps = Boolean(callback || (!editing && callbackSetups[provider]))
  const retain = editing && !replace
  const feishu = provider === 'feishu' || provider === 'lark'
  const labels: Record<CredentialField, string> = {
    appId: feishu ? 'platform.dialog.appId' : provider === 'we_com' ? 'platform.dialog.agentId' : 'platform.dialog.clientId',
    secret: feishu ? 'platform.dialog.appSecret' : provider === 'we_com' ? 'platform.dialog.secret' : 'platform.dialog.clientSecret',
    corpId: 'platform.dialog.corpId',
    tenantId: 'platform.dialog.tenantId',
    signingSecret: 'platform.dialog.signingSecret',
    botToken: 'platform.dialog.botToken',
    appToken: 'platform.dialog.appToken',
    verificationToken: 'platform.feishu.verificationToken',
    encryptKey: 'platform.feishu.encryptKey',
  }

  function changeField(field: CredentialField, value: string) {
    setDraft(previous => ({
      ...previous,
      [field]: value,
    }))
    setEdited(true)
    setTested(false)
    setError('')
    setInvalid(null)
  }

  function valid() {
    const input = form.current?.querySelector<HTMLInputElement>('input:invalid')
    if (!input) return true
    setInvalid(input.name as CredentialField)
    input.focus()
    return false
  }

  function values(replacement: boolean): PlatformSaveValues {
    return {
      ...revision,
      provider,
      appId: draft.appId?.trim() ?? '',
      secret: draft.secret || undefined,
      ...(provider === 'dingtalk' || provider === 'we_com' ? { corpId: draft.corpId?.trim() } : {}),
      ...(provider === 'ms_teams' ? { tenantId: draft.tenantId?.trim() } : {}),
      ...(provider === 'slack' ? {
        signingSecret: draft.signingSecret || undefined,
        botToken: draft.botToken || undefined,
        appToken: draft.appToken || undefined,
      } : {}),
      ...(feishu ? {
        verificationToken: draft.verificationToken || undefined,
        encryptKey: draft.encryptKey || undefined,
      } : {}),
      clearedFields: editing && !replacement && cleared.length ? cleared : undefined,
      replace: replacement || undefined,
    }
  }

  async function save(replacement: boolean) {
    setPending('save')
    setError('')
    setTested(false)
    try {
      const submitted = values(replacement)
      const saved = await onSave(submitted)
      if (saved === 'replacement-required') {
        setConfirmTenant(true)
        return
      }
      const keep = !replacement && saved.channelId === revision.channelId
      const has = (field: OptionalSecret) => Boolean(submitted[field]) || (keep && stored[field] && !cleared.includes(field))
      setStored({
        appToken: has('appToken'),
        verificationToken: has('verificationToken'),
        encryptKey: has('encryptKey'),
      })
      setRevision({
        channelId: saved.channelId,
        configVersion: saved.configVersion,
      })
      setDraft({
        appId: submitted.appId,
        corpId: submitted.corpId,
        tenantId: submitted.tenantId,
      })
      setCleared([])
      setReplace(false)
      setEditing(true)
      setEdited(false)
      setCallback(saved.webhookUrl)
      if (saved.webhookUrl) setShowCallback(true)
      else onClose()
    }
    catch (cause) { setError(cause instanceof Error ? cause.message : t('platform.dialog.saveFailed')) }
    finally { setPending(null) }
  }

  async function test() {
    if (pending || !valid()) return
    setPending('test')
    setTested(false)
    setError('')
    try {
      const result = await onTest(values(replace))
      if (result.connected) setTested(true)
      else setError(result.description || t('platform.feishu.testFailed'))
    }
    catch (cause) { setError(cause instanceof Error ? cause.message : t('platform.feishu.testFailed')) }
    finally { setPending(null) }
  }

  return <>
    <Dialog open onOpenChange={open => !open && !pending && onClose()}>
      <DialogContent showCloseButton={!pending} className="flex max-h-[calc(100dvh-2rem)] flex-col gap-4 overflow-y-auto sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle>{t(editing || hasSteps ? 'platform.feishu.title' : 'platform.dialog.connectTitle', { provider: name })}</DialogTitle>
          <DialogDescription className={hasSteps ? undefined : 'sr-only'}>
            {hasSteps ? t(showCallback ? 'platform.feishu.callbackDescription' : 'platform.feishu.credentialsDescription', { provider: name }) : t(`platform.description.${provider}`)}
          </DialogDescription>
        </DialogHeader>
        {hasSteps && <ol className="flex gap-4 text-xs font-medium">
          {(['platform.feishu.credentialsStep', 'platform.feishu.callbackStep'] as const).map((label, i) => {
            const current = i === Number(showCallback)
            return <li key={label} aria-current={current ? 'step' : undefined} className={cn('flex items-center gap-2', current ? 'text-primary' : 'text-muted-foreground')}>
              <span className={cn('rounded-full border px-2 py-0.5', current && 'border-primary bg-primary text-primary-foreground')}>{current ? t('platform.feishu.step', { step: i + 1 }) : i + 1}</span>{t(label)}
            </li>
          })}
        </ol>}
        {showCallback && callback ? <PlatformCallback provider={provider} callbackUrl={callback} onBack={() => setShowCallback(false)} onFinish={onClose} />
          : <form noValidate ref={form} className="space-y-4" onSubmit={(event) => {
            event.preventDefault()
            if (pending) return
            if (callback && !edited) setShowCallback(true)
            else if (valid()) void save(replace)
          }}>
            {editing && replace && <p role="status" className="text-sm text-muted-foreground">{t('platform.dialog.completeCredentials')}</p>}
            <fieldset disabled={Boolean(pending)} className="grid gap-4">
              {fields[provider].map((field) => {
                const secret = field !== 'appId' && field !== 'tenantId' && field !== 'corpId'
                const optional = isOptionalSecret(field)
                const savedSecret = retain && secret && (!optional || stored[field])
                const hint = field === 'botToken' ? 'platform.dialog.botTokenHint' : field === 'appToken' ? 'platform.dialog.appTokenHint' : undefined
                const inputId = `${fieldId}-${field}`
                return <div key={field} className="grid gap-1.5">
                  <Label htmlFor={inputId}>{t(labels[field])}</Label>
                  <Input id={inputId} name={field} type={secret ? 'password' : 'text'} autoComplete={secret ? 'new-password' : 'off'} spellCheck={false}
                    required={!optional && !savedSecret} disabled={optional && cleared.includes(field)} pattern={field === 'botToken' ? 'xoxb-.*' : field === 'appToken' ? 'xapp-.*' : '.*\\S.*'}
                    className="h-8 bg-muted" value={draft[field] ?? ''} placeholder={savedSecret ? '••••••••' : undefined}
                    aria-invalid={invalid === field || undefined} aria-describedby={invalid === field || hint || savedSecret ? `${inputId}-hint` : undefined}
                    onChange={event => changeField(field, event.target.value)} />
                  {(invalid === field || hint || savedSecret) && <p id={`${inputId}-hint`} role={invalid === field ? 'alert' : undefined} className={cn('text-xs', invalid === field ? 'text-destructive' : 'text-muted-foreground')}>
                    {t(invalid === field ? (draft[field]?.trim() && hint) || 'platform.dialog.required' : hint ?? 'platform.dialog.keepSecret')}
                  </p>}
                  {optional && savedSecret && <Label className="text-xs"><Checkbox checked={cleared.includes(field)} onCheckedChange={(checked) => {
                    setCleared(previous => checked ? [...previous, field] : previous.filter(value => value !== field))
                    changeField(field, '')
                  }} />{t(clearLabels[field])}</Label>}
                </div>
              })}
            </fieldset>
            <Button type="button" size="sm" variant="outline" disabled={Boolean(pending)} loading={pending === 'test'} onClick={() => void test()}><Play />{t(pending === 'test' ? 'platform.dialog.testing' : 'platform.feishu.test')}</Button>
            {tested && <p role="status" className="text-sm">{t('platform.feishu.testSuccess')}</p>}
            {error && <p role="alert" className="text-sm break-words text-destructive">{error}</p>}
            <DialogFooter className="items-center">
              <a href={getPlatformGuideUrl(i18n.language, provider)} target="_blank" rel="noreferrer" className="mr-auto inline-flex items-center gap-1 text-sm text-primary hover:underline">{t('platform.feishu.guide')}<ExternalLink className="size-3" aria-hidden="true" /></a>
              <Button type="button" variant="outline" size="sm" disabled={Boolean(pending)} onClick={onClose}>{t('common:cancel')}</Button>
              <Button type="submit" size="sm" disabled={Boolean(pending)} loading={pending === 'save'}>{t(pending === 'save' ? 'platform.dialog.saving' : hasSteps ? 'platform.feishu.continue' : editing ? 'common:save' : 'platform.connect')}</Button>
            </DialogFooter>
          </form>}
      </DialogContent>
    </Dialog>
    <AlertDialog open={confirmTenant} onOpenChange={setConfirmTenant}>
      <AlertDialogContent>
        <AlertDialogHeader><AlertDialogTitle>{t('platform.dialog.replaceTenant', { identity: displayIdentifier || initialAppId || name })}</AlertDialogTitle>
          <AlertDialogDescription>{t('platform.dialog.replaceDescription')}</AlertDialogDescription></AlertDialogHeader>
        <AlertDialogFooter><AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
          <Button onClick={() => {
            setConfirmTenant(false)
            setCleared([])
            setReplace(true)
            if (hasCompletePlatformCredentials(values(true))) void save(true)
          }}>{t('platform.dialog.replace')}</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </>
}
