import { getHumanInputErrorReason, humanInputApi } from '@/services/human-input-api'
import type { ApiIMSyncResult, IMSyncResultType } from '@/services/human-input-api'
import { mapSyncRecord, mapSyncReport, readAllPages } from './im-api-adapter'
import { type SyncRecord, type SyncReport, type SyncStatus, syncStatuses } from './types'

const resultTypes: Record<SyncStatus, IMSyncResultType> = {
  added: 'IM_SYNC_RESULT_TYPE_ADDED',
  unmatched: 'IM_SYNC_RESULT_TYPE_NOT_MATCHED',
  failed: 'IM_SYNC_RESULT_TYPE_FAILED',
  removed: 'IM_SYNC_RESULT_TYPE_REMOVED',
  skipped: 'IM_SYNC_RESULT_TYPE_SKIPPED',
}

export class SyncReportChangedError extends Error {}

async function verifyLatest(report: SyncReport) {
  try {
    const { run } = await humanInputApi.getLatestSyncRun()
    const latest = mapSyncReport(run)
    if (!latest || latest.runId !== report.runId || latest.channelId !== report.channelId
      || latest.syncedAt !== report.syncedAt || Boolean(latest.failed) !== Boolean(report.failed)
      || syncStatuses.some(status => latest.counts[status] !== report.counts[status]))
      throw new SyncReportChangedError()
  }
  catch (error) {
    const reason = getHumanInputErrorReason(error)
    if (reason === 'HUMAN_INPUT_CHANNEL_NOT_CONFIGURED' || reason === 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND')
      throw new SyncReportChangedError()
    throw error
  }
}

function reportRows(items: ApiIMSyncResult[], report: SyncReport, status: SyncStatus) {
  const rows = items.map(item => mapSyncRecord(item, report.provider))
  if (rows.some(row => row.status !== status))
    throw new Error('The sync results do not match the requested category.')
  return rows
}

async function readVerified<T>(report: SyncReport, read: () => Promise<T>) {
  try {
    return await read()
  }
  finally {
    await verifyLatest(report)
  }
}

export async function loadSyncPage(report: SyncReport, status: SyncStatus, page: number) {
  const result = await readVerified(report, () => humanInputApi.getLatestSyncResults({
    result: resultTypes[status],
    page,
    limit: 20,
  }))
  const remaining = Math.max(0, result.total - (page - 1) * result.limit)
  if (result.page !== page || result.limit <= 0 || result.total !== report.counts[status]
    || result.data.length !== Math.min(result.limit, remaining))
    throw new Error('The paginated sync results are incomplete.')
  return {
    ...result,
    data: reportRows(result.data, report, status),
  }
}

export async function loadSyncReport(report: SyncReport) {
  async function loadCategory(status: SyncStatus) {
    const items = await readAllPages(params => humanInputApi.getLatestSyncResults({
      ...params,
      result: resultTypes[status],
    }))
    if (items.length !== report.counts[status])
      throw new Error('The number of sync results does not match the report.')
    return reportRows(items, report, status)
  }
  await verifyLatest(report)
  const groups = await readVerified(report, () => Promise.all(syncStatuses.map(loadCategory)))
  const records = groups.flat()
  if (new Set(records.map(record => record.id)).size !== records.length)
    throw new Error('The sync results contain duplicate records.')
  return {
    ...report,
    records,
  }
}

const removalReasons = {
  IM_SYNC_REMOVAL_REASON_NOT_PRESENT_IN_DIRECTORY: 'platform.sync.removal.missing',
  IM_SYNC_REMOVAL_REASON_BINDING_INVALIDATED: 'platform.sync.removal.invalidated',
  IM_SYNC_REMOVAL_REASON_BINDING_REPLACED: 'platform.sync.removal.replaced',
  IM_SYNC_REMOVAL_REASON_UNSPECIFIED: 'platform.sync.reasonUnavailable',
} as const

export function syncRecordReason(record: SyncRecord, translate: (key: string) => string) {
  return record.removalReason ? translate(removalReasons[record.removalReason]) : record.reasonText ?? ''
}

function csvCell(value: string) {
  const text = /^[\t\r\n]|^\s*[=+@-]/.test(value) ? `'${value}` : value
  return `"${text.replaceAll('"', '""')}"`
}

export function downloadSyncReport(report: SyncReport, translate: (key: string) => string) {
  const rows = [[
    'run_id', 'result', 'contact_id', 'contact_name', 'contact_email',
    'provider', 'platform_user_id', 'platform_display_name', 'platform_email', 'reason',
  ]]
  for (const record of report.records) {
    const identity = record.tags[0]?.identity
    rows.push([
      report.runId,
      translate(`platform.sync.status.${record.status}`),
      record.contact.id,
      record.contact.id ? record.contact.name : '',
      record.contact.email,
      report.provider,
      identity?.providerUserId ?? '',
      identity?.name ?? '',
      identity?.email ?? '',
      syncRecordReason(record, translate),
    ])
  }
  const csv = rows.map(row => row.map(csvCell).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob(['\uFEFF', csv], { type: 'text/csv;charset=utf-8;' }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = `im-sync-${report.runId}.csv`
  document.body.appendChild(anchor)
  try { anchor.click() }
  finally {
    anchor.remove()
    URL.revokeObjectURL(url)
  }
}
