import { TextDecoder } from 'node:util'
import { humanInputApi } from '@/services/human-input-api'
import type { ApiIMSyncResult, ApiIMSyncRun } from '@/services/human-input-api'
import { mapSyncReport } from '../im-api-adapter'
import { SyncReportChangedError, downloadSyncReport, loadSyncPage, loadSyncReport } from '../sync-report'

const run: ApiIMSyncRun = {
  id: 'report-1',
  channelId: 'channel-1',
  channelConfigVersion: '1',
  provider: 'IM_PROVIDER_SLACK',
  status: 'IM_SYNC_RUN_STATUS_SUCCEEDED',
  finishedAt: '2026-11-06T09:00:00Z',
  resultCounts: {
    added: 101,
    notMatched: 1,
    removed: 1,
  },
}
const report = mapSyncReport(run)!
const added: ApiIMSyncResult[] = Array.from({ length: 101 }, (_, i) => ({
  id: `added-${i}`,
  added: {
    contact: {
      id: `contact-${i}`,
      name: 'Contact "A", B',
      email: 'contact@example.test',
    },
    entry: {
      providerUserId: `platform-${i}`,
      displayName: '=name',
      email: 'platform@example.test',
    },
  },
}))
const unmatched: ApiIMSyncResult = {
  id: 'unmatched',
  notMatched: { entry: { providerUserId: 'external-only' } },
}
const removed: ApiIMSyncResult = {
  id: 'removed',
  removed: {
    contact: {
      id: 'removed-contact',
      name: 'Removed contact',
    },
    lastKnownIdentity: {
      identityId: 'historical',
      providerUserId: 'old-external',
      displayName: 'Historical name',
    },
    reason: 'IM_SYNC_REMOVAL_REASON_BINDING_REPLACED',
  },
}
function mockReportApi() {
  const latest = jest.spyOn(humanInputApi, 'getLatestSyncRun').mockResolvedValue({ run })
  const pages = jest.spyOn(humanInputApi, 'getLatestSyncResults').mockImplementation(async ({ result, page, limit }) => {
    const items = result === 'IM_SYNC_RESULT_TYPE_ADDED' ? added
      : result === 'IM_SYNC_RESULT_TYPE_NOT_MATCHED' ? [unmatched]
        : result === 'IM_SYNC_RESULT_TYPE_REMOVED' ? [removed] : []
    return {
      data: items.slice((page - 1) * limit, page * limit),
      page,
      limit,
      total: items.length,
    }
  })
  return {
    latest,
    pages,
  }
}

afterEach(() => { jest.restoreAllMocks() })

test('a page queries the selected result type only and verifies that its run is still current', async () => {
  const { latest, pages } = mockReportApi()
  const page = await loadSyncPage(report, 'added', 2)
  expect(page.data.map(item => item.id)).toEqual(added.slice(20, 40).map(item => item.id))
  expect(pages.mock.calls).toEqual([[{
    page: 2,
    limit: 20,
    result: 'IM_SYNC_RESULT_TYPE_ADDED',
  }]])
  expect(latest).toHaveBeenCalledTimes(1)
})

test('export reads all pages of all five categories and writes escaped UTF-8 CSV', async () => {
  const { latest, pages } = mockReportApi()
  const full = await loadSyncReport(report)
  expect(full.records).toHaveLength(103)
  expect(latest).toHaveBeenCalledTimes(2)
  expect(pages).toHaveBeenCalledTimes(6)
  expect(pages).toHaveBeenCalledWith({
    page: 2,
    limit: 100,
    result: 'IM_SYNC_RESULT_TYPE_ADDED',
  })
  const create = jest.fn<string, [Blob]>().mockReturnValue('blob:report')
  Object.defineProperties(URL, {
    createObjectURL: {
      configurable: true,
      value: create,
    },
    revokeObjectURL: {
      configurable: true,
      value: jest.fn(),
    },
  })
  let filename = ''
  jest.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { filename = this.download })
  downloadSyncReport(full, key => key)
  expect(filename).toBe('im-sync-report-1.csv')
  const reader = new FileReader()
  const read = new Promise<ArrayBuffer>((resolve) => { reader.onload = () => resolve(reader.result as ArrayBuffer) })
  reader.readAsArrayBuffer(create.mock.calls[0][0])
  const bytes = new Uint8Array(await read)
  expect(Array.from(bytes.slice(0, 3))).toEqual([0xEF, 0xBB, 0xBF])
  const csv = new TextDecoder().decode(bytes)
  expect(csv.split('\r\n')).toHaveLength(104)
  expect(csv).toContain('"contact-100","Contact ""A"", B","contact@example.test","slack","platform-100","\'=name","platform@example.test"')
  expect(csv).toContain('"platform.sync.status.unmatched","","","","slack","external-only","","",""')
  expect(csv).toContain('"old-external","Historical name","","platform.sync.removal.replaced"')
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:report')
})

test('a newer run invalidates a full export even when the category counts are identical', async () => {
  const { latest } = mockReportApi()
  latest.mockResolvedValueOnce({ run }).mockResolvedValueOnce({
    run: {
      ...run,
      id: 'newer-run',
    },
  })
  await expect(loadSyncReport(report)).rejects.toBeInstanceOf(SyncReportChangedError)
})

test('a new run supersedes a page error that happened during the previous run', async () => {
  const { latest, pages } = mockReportApi()
  pages.mockRejectedValueOnce(new Error('Results unavailable'))
  latest.mockRejectedValueOnce({ reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND' })
  await expect(loadSyncPage(report, 'added', 2)).rejects.toBeInstanceOf(SyncReportChangedError)
})

test('a duplicate result ID prevents a partial or mixed export', async () => {
  const { pages } = mockReportApi()
  pages.mockResolvedValueOnce({
    data: Array.from({ length: 100 }, () => added[0]),
    total: 101,
    page: 1,
    limit: 100,
  })
  await expect(loadSyncReport(report)).rejects.toThrow('duplicate')
})
