import { act, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { type PropsWithChildren, useState } from 'react'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import contacts from '@/i18n/en-US/contacts.json'
import SyncDetailsDialog from '../sync-details-dialog'
import { SyncReportChangedError, downloadSyncReport, loadSyncPage, loadSyncReport } from '../sync-report'
import type { SyncReport, SyncStatus } from '../types'

jest.mock('../sync-report', () => ({
  ...jest.requireActual('../sync-report'),
  loadSyncPage: jest.fn(),
  loadSyncReport: jest.fn(),
  downloadSyncReport: jest.fn(),
}))
const mockPage = jest.mocked(loadSyncPage)
const mockRetrySync = jest.fn()
jest.mock('../im-management', () => ({
  useImManagement: () => ({
    queryScope: ['human-input', 'test-admin'],
    retrySync: mockRetrySync,
  }),
}))
beforeEach(() => {
  mockPage.mockReset()
  mockRetrySync.mockClear()
  jest.mocked(loadSyncReport).mockReset()
  jest.mocked(downloadSyncReport).mockClear()
})

function pageOf(report: SyncReport) {
  return {
    data: report.records,
    page: 1,
    total: report.records.length,
    limit: 20,
  }
}

function report(runId: string, name: string): SyncReport {
  return {
    runId,
    channelId: 'channel-1',
    provider: 'feishu',
    syncedAt: '2026-11-06T09:00:00.000Z',
    syncedBy: '',
    counts: {
      added: 1,
      unmatched: 0,
      failed: 0,
      removed: 0,
      skipped: 0,
    },
    records: [{
      id: `${runId}-result`,
      status: 'added',
      contact: {
        id: `${runId}-contact`,
        name,
        email: '',
      },
      tags: [{
        provider: 'feishu',
        state: 'added',
        identity: {
          id: `${runId}-identity`,
          name: `${name} IM`,
          email: '',
        },
      }],
    }],
  }
}

function ReportRoute({ value }: { value: SyncReport }) {
  const [status, setStatus] = useState<SyncStatus>('added')
  return <SyncDetailsDialog key={value.runId} state={{
    ...value,
    records: [],
  }} status={status} onStatusChange={setStatus} onClose={() => {}} />
}

async function createWrapper() {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en-US',
    keySeparator: false,
    resources: {
      'en-US': {
        common,
        contacts,
      },
    },
  })
  const client = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        gcTime: Infinity,
      },
    },
  })
  return function Wrapper({ children }: PropsWithChildren) {
    return <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
    </QueryClientProvider>
  }
}

test('a failed report read displays the error and Retry replaces it with fetched records', async () => {
  const user = userEvent.setup()
  const loaded = report('run-1', 'Alice')
  mockPage
    .mockRejectedValueOnce(new Error('Directory temporarily unavailable'))
    .mockResolvedValueOnce(pageOf(loaded))
  render(<ReportRoute value={loaded} />, { wrapper: await createWrapper() })

  expect(await screen.findByRole('alert')).toHaveTextContent(contacts['platform.sync.loadError'])
  expect(screen.queryByRole('row', { name: /Alice/ })).not.toBeInTheDocument()
  expect(screen.queryByText('No contacts in this category.')).not.toBeInTheDocument()
  expect(mockPage).toHaveBeenCalledWith(expect.objectContaining({ runId: 'run-1' }), 'added', 1)

  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('row', { name: /Alice/ })).toHaveTextContent('Alice IM')
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  expect(screen.queryByText('No contacts in this category.')).not.toBeInTheDocument()
  expect(mockPage).toHaveBeenCalledTimes(2)
  expect(mockPage).toHaveBeenLastCalledWith(expect.objectContaining({ runId: 'run-1' }), 'added', 1)
})

test('switching run IDs reads the new task and never shows the previous task rows while pending or failed', async () => {
  const user = userEvent.setup()
  const first = report('run-first', 'First Contact')
  const second = report('run-second', 'Second Contact')
  let rejectSecond!: (reason: Error) => void
  const secondRead = new Promise<ReturnType<typeof pageOf>>((_resolve, reject) => { rejectSecond = reject })
  mockPage
    .mockResolvedValueOnce(pageOf(first))
    .mockReturnValueOnce(secondRead)
    .mockResolvedValueOnce(pageOf(second))
  const page = render(<ReportRoute value={first} />, { wrapper: await createWrapper() })
  expect(await screen.findByRole('row', { name: /First Contact/ })).toBeVisible()

  page.rerender(<ReportRoute value={second} />)
  await waitFor(() => expect(mockPage).toHaveBeenLastCalledWith(expect.objectContaining({ runId: 'run-second' }), 'added', 1))
  expect(screen.getByText('Loading...')).toBeVisible()
  expect(screen.queryByRole('row', { name: /First Contact/ })).not.toBeInTheDocument()
  expect(screen.queryByRole('row', { name: /Second Contact/ })).not.toBeInTheDocument()
  expect(screen.queryByText('No contacts in this category.')).not.toBeInTheDocument()

  await act(async () => { rejectSecond(new Error('Second report unavailable')) })
  expect(await screen.findByRole('alert')).toHaveTextContent(contacts['platform.sync.loadError'])
  expect(screen.queryByRole('row', { name: /First Contact/ })).not.toBeInTheDocument()
  expect(screen.queryByText('No contacts in this category.')).not.toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('row', { name: /Second Contact/ })).toHaveTextContent('Second Contact IM')
  expect(screen.queryByRole('row', { name: /First Contact/ })).not.toBeInTheDocument()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(mockPage.mock.calls.map(([summary]) => summary.runId)).toEqual(['run-first', 'run-second', 'run-second'])
})

test('report metadata displays the operator and the report contact email', async () => {
  const summary = report('run-metadata', 'Alice')
  const loaded = report('run-metadata', 'Alice')
  summary.syncedBy = 'Evan'
  loaded.records[0].contact.email = 'alice@example.test'
  mockPage.mockResolvedValue(pageOf(loaded))
  render(<ReportRoute value={summary} />, { wrapper: await createWrapper() })

  expect(await screen.findByText(/Last synced .* by Evan/)).toBeVisible()
  expect(await screen.findByRole('row', { name: /Alice/ })).toHaveTextContent('alice@example.test')
})

test('unmatched records explain the missing contact without inventing an email', async () => {
  const loaded = report('run-unmatched', 'Unused')
  loaded.counts.added = 0
  loaded.counts.unmatched = 1
  loaded.records[0].status = 'unmatched'
  loaded.records[0].contact = {
    id: '',
    name: '—',
    email: '',
  }
  loaded.records[0].tags[0].state = 'unbound'
  mockPage.mockResolvedValue(pageOf(loaded))
  render(<ReportRoute value={loaded} />, { wrapper: await createWrapper() })

  await userEvent.click(screen.getByRole('tab', { name: /Not matched/ }))
  expect(await screen.findByRole('row', { name: /No matching contact/ })).toHaveTextContent('—')
  expect(screen.queryByText('Unused', { exact: true })).not.toBeInTheDocument()
})

test('a failed record exposes its reason without hovering and does not mark the whole run failed', async () => {
  const loaded = report('run-binding-failed', 'Alice')
  loaded.counts.added = 0
  loaded.counts.failed = 1
  loaded.records[0].status = 'failed'
  loaded.records[0].reasonText = 'Binding failed: identity already in use'
  loaded.records[0].tags[0].state = 'failed'
  mockPage.mockResolvedValue(pageOf(loaded))
  render(<ReportRoute value={loaded} />, { wrapper: await createWrapper() })

  await userEvent.click(screen.getByRole('tab', { name: /Failed/ }))
  const row = await screen.findByRole('row', { name: /Alice/ })
  expect(within(row).getByText('Binding failed: identity already in use')).toBeVisible()
  expect(within(row).getByRole('button', { name: /Failed/ })).toBeVisible()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

test('opening an already failed run retains its task failure reason', async () => {
  const loaded = report('run-failed', 'Alice')
  loaded.failed = true
  loaded.errorMessage = 'Directory access was revoked'
  mockPage.mockResolvedValue(pageOf(loaded))
  render(<ReportRoute value={loaded} />, { wrapper: await createWrapper() })

  expect(screen.getByRole('alert')).toHaveTextContent('Directory access was revoked')
  await screen.findByRole('row', { name: /Alice/ })
  expect(screen.getByRole('alert')).toHaveTextContent('Directory access was revoked')
})

test('retrying a later page leaves the first page visible and resumes the selected category', async () => {
  const summary = report('paged-run', 'First contact')
  summary.counts.added = 2
  const second = report('second-page', 'Second contact')
  mockPage
    .mockResolvedValueOnce({
      ...pageOf(summary),
      limit: 1,
      total: 2,
    })
    .mockRejectedValueOnce(new Error('temporarily unavailable'))
    .mockResolvedValueOnce({
      ...pageOf(second),
      page: 2,
      limit: 1,
      total: 2,
    })
    .mockResolvedValueOnce({
      data: [],
      page: 1,
      limit: 20,
      total: 0,
    })
  const user = userEvent.setup()
  render(<ReportRoute value={summary} />, { wrapper: await createWrapper() })
  await user.click(await screen.findByRole('button', { name: 'Load more' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(contacts['platform.sync.pageError'])
  expect(screen.getByRole('row', { name: /First contact/ })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('row', { name: /Second contact/ })).toBeVisible()
  expect(screen.getByRole('row', { name: /First contact/ })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: /Not matched/ }))
  expect(await screen.findByText(contacts['platform.sync.empty'])).toBeVisible()
  expect(mockPage.mock.calls.map(([, status, page]) => [status, page])).toEqual([['added', 1], ['added', 2], ['added', 2], ['unmatched', 1]])
})

test('a superseded export prompts the user to reopen the latest run without downloading stale rows', async () => {
  const summary = report('old', 'Alice')
  mockPage.mockResolvedValue(pageOf(summary))
  jest.mocked(loadSyncReport).mockRejectedValue(new SyncReportChangedError())
  render(<ReportRoute value={summary} />, { wrapper: await createWrapper() })
  await screen.findByRole('row', { name: /Alice/ })
  await userEvent.click(screen.getByRole('button', { name: 'Download report' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(contacts['platform.sync.changed'])
  expect(screen.queryByRole('row', { name: /Alice/ })).not.toBeInTheDocument()
  expect(mockRetrySync).toHaveBeenCalledTimes(1)
  expect(downloadSyncReport).not.toHaveBeenCalled()
})
