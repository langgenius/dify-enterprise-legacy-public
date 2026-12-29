'use client'

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { findDirectoryIdentity } from '@/components/contacts/im-identity-directory'
import type { Contact, ImBinding, ImProvider } from '@/components/contacts/types'
import { getHumanInputErrorReason, humanInputApi } from '@/services/human-input-api'
import type { ApiIMChannel, ApiIMCredentials, ApiIMSyncRun, IMSyncRunStatus } from '@/services/human-input-api'
import { membersQueryKey } from '@/services/members'
import { buildFeishuCredentials, hasCompletePlatformCredentials, mapContactDetail, mapPlatforms, mapSyncReport, toUiProvider } from './im-api-adapter'
import type { ImPlatform } from './types'
import type { PlatformSaveOutcome, PlatformSaveResult, PlatformSaveValues, PlatformTestResult } from './platform-dialog'

type ImManagement = {
  queryScope: readonly string[]
  platforms: ImPlatform[]
  channelsLoading: boolean
  channelsError: boolean
  syncing: boolean
  reload: () => Promise<void>
  getContact: (contactId: string) => Promise<Contact>
  setBinding: (contactId: string, provider: ImProvider, binding: ImBinding | null) => Promise<boolean>
  savePlatform: (values: PlatformSaveValues) => Promise<PlatformSaveOutcome>
  testPlatform: (values: PlatformSaveValues) => Promise<PlatformTestResult>
  removePlatform: (provider: ImProvider, configVersion?: string, channelId?: string) => Promise<void>
  syncStatus?: IMSyncRunStatus
  syncRunId?: string
  syncLoading: boolean
  syncLoadError: boolean
  retrySync: () => void
  sync: (provider: ImProvider) => Promise<boolean>
}

const ImContext = createContext<ImManagement | null>(null)
function isSyncPending(run?: ApiIMSyncRun | null) {
  return run?.status === 'IM_SYNC_RUN_STATUS_QUEUED' || run?.status === 'IM_SYNC_RUN_STATUS_RUNNING'
}

function savedChannel(channel: ApiIMChannel): PlatformSaveResult {
  return {
    channelId: channel.id,
    configVersion: channel.configVersion,
    webhookUrl: channel.webhookUrl,
  }
}

export function ImManagementProvider({ userId, children }: {
  userId: string
  userName?: string
  children: ReactNode
}) {
  const client = useQueryClient()
  const { t } = useTranslation('contacts')
  const key = useMemo(() => ['human-input', userId], [userId])
  const channelsKey = useMemo(() => [...key, 'channels'], [key])
  const [startingSync, setStartingSync] = useState(false)
  const requestedRun = useRef<string | null>(null)
  const observedPendingRun = useRef<string | null>(null)
  const channelGeneration = useRef(0)

  const channels = useQuery({
    queryKey: channelsKey,
    queryFn: async () => {
      const [available, configured] = await Promise.all([humanInputApi.listProviders(), humanInputApi.listChannels()])
      const current = configured.channels[0] ? await humanInputApi.getChannel(configured.channels[0].id) : null
      return {
        current,
        platforms: mapPlatforms(available.providers, current),
      }
    },
    retry: false,
  })
  const current = channels.data?.current ?? null
  const channelId = current?.summary.id
  const channelVersion = current?.summary.configVersion
  useEffect(() => {
    channelGeneration.current += 1
    setStartingSync(false)
  }, [channelId, channelVersion])
  const syncKey = useMemo(() => [...key, 'sync', channelId, channelVersion], [key, channelId, channelVersion])
  const latest = useQuery({
    queryKey: syncKey,
    enabled: Boolean(channelId) && channels.isSuccess,
    queryFn: async () => {
      try {
        const { run } = await humanInputApi.getLatestSyncRun()
        // The endpoint is deployment-wide; a replaced channel's run must not
        // leak into the old channel's cache while requests are in flight.
        if (run.channelId !== channelId) {
          void client.invalidateQueries({ queryKey: channelsKey })
          throw new Error(t('platform.changed'))
        }
        return run
      }
      catch (error) {
        const reason = getHumanInputErrorReason(error)
        if (reason === 'HUMAN_INPUT_CHANNEL_NOT_CONFIGURED' || reason === 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND')
          return null
        throw error
      }
    },
    retry: false,
    refetchInterval: query => isSyncPending(query.state.data) ? 2500 : false,
  })

  const invalidateContacts = useCallback(async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: membersQueryKey }),
      client.invalidateQueries({ queryKey: [...key, 'contact'] }),
      client.invalidateQueries({ queryKey: [...key, 'identities'] }),
    ])
  }, [client, key])
  const reload = useCallback(async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: key }),
      client.invalidateQueries({ queryKey: membersQueryKey }),
    ])
  }, [client, key])

  useEffect(() => {
    const run = latest.data
    if (!run)
      return
    if (isSyncPending(run)) {
      observedPendingRun.current = run.id
      return
    }
    if (observedPendingRun.current === run.id || requestedRun.current === run.id) {
      observedPendingRun.current = null
      void invalidateContacts()
    }
    if (requestedRun.current === run.id) {
      requestedRun.current = null
      if (run.status === 'IM_SYNC_RUN_STATUS_SUCCEEDED')
        toast.success(t('platform.synced', { provider: t(`channel.${toUiProvider(run.provider) ?? 'feishu'}`) }))
      else if (run.status === 'IM_SYNC_RUN_STATUS_FAILED')
        toast.error(run.errorMessage || t('platform.sync.failed'))
    }
  }, [latest.data, invalidateContacts, t])

  const getContact = useCallback((contactId: string) => client.fetchQuery({
    queryKey: [...key, 'contact', contactId],
    queryFn: async () => mapContactDetail(await humanInputApi.getContact(contactId)),
    staleTime: 0,
    retry: false,
  }), [client, key])

  async function setBinding(contactId: string, provider: ImProvider, binding: ImBinding | null) {
    if (!current || toUiProvider(current.summary.provider) !== provider || channels.isError)
      return false
    try {
      if (binding) {
        const selected = binding.identity
        if (!selected?.id || !selected.providerUserId)
          return false
        const contact = await getContact(contactId)
        if (contact.bindings.some(item => item.provider === provider && item.identity?.id === selected.id))
          return true
        // Keep the existing no-reassignment UX. The API can reassign, so recheck
        // before writing; an atomic no-reassign guarantee still needs backend support.
        const identity = await findDirectoryIdentity(selected.providerUserId, selected.id)
        if (!identity || identity.bound) {
          toast.warning(t(identity ? 'identity.inUse' : 'identity.unavailable'))
          return false
        }
        await humanInputApi.setBinding(contactId, selected.id)
      }
      else {
        await humanInputApi.deleteBinding(contactId).catch((error) => {
          if (getHumanInputErrorReason(error) !== 'HUMAN_INPUT_IM_BINDING_NOT_FOUND')
            throw error
        })
      }
      await invalidateContacts()
      return true
    }
    catch {
      return false
    }
  }

  async function configurationError(error: unknown, fallback: string) {
    const reason = getHumanInputErrorReason(error)
    if (reason === 'HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED' || reason === 'HUMAN_INPUT_CHANNEL_NOT_FOUND' || reason === 'HUMAN_INPUT_CHANNEL_ALREADY_CONFIGURED') {
      await client.invalidateQueries({ queryKey: channelsKey })
      return new Error(t('platform.changed'))
    }
    const message = error && typeof error === 'object' && 'message' in error && typeof error.message === 'string' ? error.message : ''
    return new Error(message || fallback)
  }

  function configurationGuard(values: PlatformSaveValues): string | undefined {
    if (!channels.isSuccess)
      return t('platform.loadError')
    if (current && values.channelId !== current.summary.id)
      return t('platform.changed')
    if (values.channelId && (!current || values.configVersion !== current.summary.configVersion))
      return t('platform.changed')
    return undefined
  }

  function changesProvider(values: PlatformSaveValues): boolean {
    return current !== null && values.provider !== toUiProvider(current.summary.provider)
  }

  function platformValues(values: PlatformSaveValues, complete = false): {
    credentials: ApiIMCredentials,
    updateMask: string[]
  } {
    if (values.provider === 'ms_teams') {
      const config = complete ? undefined : current?.credentials.msTeams
      const fields: {
        tenantId?: string,
        clientId?: string,
        clientSecret?: string
      } = {}
      const updateMask: string[] = []
      if (values.appId.trim() !== config?.clientId) {
        fields.clientId = values.appId.trim()
        updateMask.push('ms_teams.client_id')
      }
      if (values.tenantId?.trim() !== config?.tenantId) {
        fields.tenantId = values.tenantId?.trim()
        updateMask.push('ms_teams.tenant_id')
      }
      if (values.secret?.trim()) {
        fields.clientSecret = values.secret
        updateMask.push('ms_teams.client_secret')
      }
      return {
        credentials: { msTeams: fields },
        updateMask,
      }
    }
    if (values.provider === 'we_com') {
      const config = complete ? undefined : current?.credentials.weCom
      const fields: {
        corpId?: string,
        agentId?: string,
        secret?: string
      } = {}
      const updateMask: string[] = []
      if (values.appId.trim() !== config?.agentId) {
        fields.agentId = values.appId.trim()
        updateMask.push('we_com.agent_id')
      }
      if (values.corpId?.trim() !== config?.corpId) {
        fields.corpId = values.corpId?.trim()
        updateMask.push('we_com.corp_id')
      }
      if (values.secret?.trim()) {
        fields.secret = values.secret
        updateMask.push('we_com.secret')
      }
      return {
        credentials: { weCom: fields },
        updateMask,
      }
    }
    if (values.provider === 'slack' || values.provider === 'dingtalk') {
      const config = complete ? undefined : values.provider === 'slack' ? current?.credentials.slack : current?.credentials.dingTalk
      const fields: {
        clientId?: string,
        clientSecret?: string,
        signingSecret?: string,
        botToken?: string,
        appToken?: string,
        corpId?: string
      } = {}
      const prefix = values.provider === 'slack' ? 'slack' : 'ding_talk'
      const updateMask: string[] = []
      if (values.appId.trim() !== config?.clientId) {
        fields.clientId = values.appId.trim()
        updateMask.push(`${prefix}.client_id`)
      }
      if (values.secret?.trim()) {
        fields.clientSecret = values.secret
        updateMask.push(`${prefix}.client_secret`)
      }
      if (values.provider === 'slack') {
        for (const [field, mask] of [['signingSecret', 'signing_secret'], ['botToken', 'bot_token'], ['appToken', 'app_token']] as const) {
          const cleared = field === 'appToken' && values.clearedFields?.includes('appToken')
          if (cleared || values[field]?.trim()) {
            fields[field] = cleared ? '' : values[field]
            updateMask.push(`slack.${mask}`)
          }
        }
      }
      else if (values.corpId?.trim() && (complete || values.corpId.trim() !== current?.credentials.dingTalk?.corpId)) {
        fields.corpId = values.corpId.trim()
        updateMask.push('ding_talk.corp_id')
      }
      return {
        credentials: values.provider === 'slack' ? { slack: fields } : { dingTalk: fields },
        updateMask,
      }
    }
    const config = current?.credentials[values.provider]
    return buildFeishuCredentials(values, values.provider, complete ? undefined : config?.appId)
  }

  async function savePlatform(values: PlatformSaveValues): Promise<PlatformSaveOutcome> {
    const guard = configurationGuard(values)
    if (guard)
      throw new Error(guard)
    if (changesProvider(values) && !values.replace)
      return 'replacement-required'
    const replacing = Boolean(current && values.replace)
    if ((!current || replacing) && !hasCompletePlatformCredentials(values))
      throw new Error(t('platform.dialog.completeCredentials'))
    const { credentials, updateMask } = platformValues(values, !current || replacing)
    try {
      let saved: ApiIMChannel
      if (current) {
        if (!values.configVersion)
          throw new Error(t('platform.changed'))
        saved = replacing
          ? await humanInputApi.replaceChannel(current.summary.id, {
            expectedConfigVersion: values.configVersion,
            credentials,
          })
          : updateMask.length
            ? await humanInputApi.updateChannel(current.summary.id, {
              expectedConfigVersion: values.configVersion,
              credentials,
              updateMask,
            })
            : current.summary
      }
      else {
        saved = await humanInputApi.createChannel(credentials)
      }
      // Secrets are passed directly to the request, never retained in query data.
      if (replacing) {
        channelGeneration.current += 1
        setStartingSync(false)
        requestedRun.current = null
        observedPendingRun.current = null
        await client.cancelQueries({ queryKey: key })
        for (const part of ['contact', 'identities', 'sync', 'report'])
          client.removeQueries({ queryKey: [...key, part] })
      }
      await reload()
      return savedChannel(saved)
    }
    catch (error) {
      if (getHumanInputErrorReason(error) === 'HUMAN_INPUT_REPLACEMENT_REQUIRED')
        return 'replacement-required'
      throw await configurationError(error, t('platform.dialog.saveFailed'))
    }
  }

  async function testPlatform(values: PlatformSaveValues): Promise<PlatformTestResult> {
    const guard = configurationGuard(values)
    if (guard) {
      return {
        connected: false,
        description: guard,
      }
    }
    const testingNew = !current || changesProvider(values) || values.replace
    if (testingNew && !hasCompletePlatformCredentials(values)) {
      return {
        connected: false,
        description: t('platform.dialog.completeCredentials'),
      }
    }
    const { credentials, updateMask } = platformValues(values, Boolean(testingNew))
    try {
      const result = !testingNew && current && values.configVersion
        ? await humanInputApi.testSavedChannel(current.summary.id, updateMask.length ? {
          expectedConfigVersion: values.configVersion,
          credentials,
          updateMask,
        } : { expectedConfigVersion: values.configVersion })
        : await humanInputApi.testChannel(credentials)
      return {
        connected: result.status === 'IM_CONNECTION_TEST_STATUS_CONNECTED',
        description: result.statusDescription,
      }
    }
    catch (error) {
      const failure = await configurationError(error, t('platform.feishu.testFailed'))
      return {
        connected: false,
        description: failure.message,
      }
    }
  }

  async function removePlatform(provider: ImProvider, configVersion?: string, id?: string) {
    if (!current || toUiProvider(current.summary.provider) !== provider || id !== current.summary.id || configVersion !== current.summary.configVersion || !configVersion)
      throw new Error(t('platform.changed'))
    try {
      await humanInputApi.deleteChannel(id, configVersion)
      channelGeneration.current += 1
      setStartingSync(false)
      requestedRun.current = null
      observedPendingRun.current = null
      client.removeQueries({ queryKey: [...key, 'sync'] })
      client.removeQueries({ queryKey: [...key, 'report'] })
      await reload()
    }
    catch (error) {
      throw await configurationError(error, t('platform.removeFailed'))
    }
  }

  async function sync(provider: ImProvider) {
    if (!current || current.summary.status !== 'IM_CHANNEL_STATUS_CONNECTED' || !channels.isSuccess || toUiProvider(current.summary.provider) !== provider || startingSync || isSyncPending(latest.data))
      return false
    setStartingSync(true)
    const generation = channelGeneration.current
    try {
      const { run } = await humanInputApi.createSyncRun()
      // A replacement may complete while the old channel's POST is in flight.
      if (generation !== channelGeneration.current)
        return false
      if (run.channelId !== current.summary.id) {
        await reload()
        return false
      }
      requestedRun.current = run.id
      await client.cancelQueries({
        queryKey: syncKey,
        exact: true,
      })
      if (generation !== channelGeneration.current)
        return false
      client.setQueryData(syncKey, run)
      return true
    }
    catch (error) {
      if (generation !== channelGeneration.current)
        return false
      // A dispatch failure may leave a queued run behind. Read its status before
      // allowing another click instead of treating the task as never created.
      if (getHumanInputErrorReason(error) === 'HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE') {
        const refreshed = await latest.refetch()
        return refreshed.isSuccess && isSyncPending(refreshed.data)
      }
      else if (getHumanInputErrorReason(error) === 'HUMAN_INPUT_IM_SYNC_REVISION_CHANGED') { await reload() }
      return false
    }
    finally {
      if (generation === channelGeneration.current)
        setStartingSync(false)
    }
  }

  const report = useMemo(() => latest.data ? mapSyncReport(latest.data) : null, [latest.data])
  const platforms = (channels.data?.platforms ?? []).map(platform => ({
    ...platform,
    lastSync: report?.provider === platform.provider ? report : null,
  }))

  return <ImContext.Provider value={{
    queryScope: key,
    platforms,
    channelsLoading: channels.isPending,
    channelsError: channels.isError,
    syncing: startingSync || isSyncPending(latest.data),
    reload,
    getContact,
    setBinding,
    savePlatform,
    testPlatform,
    removePlatform,
    syncStatus: latest.data?.status,
    syncRunId: latest.data?.id,
    syncLoading: Boolean(channelId) && latest.isPending,
    syncLoadError: latest.isError,
    retrySync: latest.refetch,
    sync,
  }}>{children}</ImContext.Provider>
}

export function useOptionalImManagement() {
  return useContext(ImContext)
}

export function useImManagement() {
  const context = useOptionalImManagement()
  if (!context)
    throw new Error('IM management requires an authenticated dashboard session')
  return context
}
