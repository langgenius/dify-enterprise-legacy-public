import { fireEvent, render, screen } from '@testing-library/react'
import type { ColumnDef } from '@tanstack/react-table'
import { CredentialGroupTable } from '../credential-group-table'
import type { CredentialTableRow } from '../credential-types'

const credentials = Array.from({ length: 6 }, (_, index) => ({
  id: `credential-${index}`,
  displayName: `Credential ${index}`,
  pluginId: 'plugin-id',
  pluginName: 'plugin-name',
  pluginVersion: '1.0.0',
  createdAt: '',
  updatedAt: '',
  allocateWorkspaces: [],
  usedWorkspaces: [],
  customerModelName: '',
  customerModelType: '',
  isAllTenant: false,
}))

const data = [{
  pluginId: 'plugin-id',
  pluginName: 'plugin-name',
  pluginIcon: 'icon',
  pluginIconDark: 'icon-dark',
  credentials,
}]

const columns: ColumnDef<CredentialTableRow>[] = [{
  header: 'displayName',
  accessorFn: row => 'displayName' in row ? row.displayName : row.pluginName,
}]

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string, options?: { pluginName?: string }) => options?.pluginName ? `${key}:${options.pluginName}` : key }),
}))

jest.mock('../../../ui/scroll-area', () => ({
  ScrollArea: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  ScrollBar: ({ orientation }: { orientation: string }) => <div data-testid={`${orientation}-scrollbar`} />,
}))

jest.mock('../../../base/plugin-avatar', () => ({
  __esModule: true,
  default: () => <span data-testid="plugin-avatar" />,
}))

jest.mock('../../../loading', () => ({
  __esModule: true,
  default: () => <span>loading</span>,
}))

jest.mock('../../../ui/select', () => ({
  Select: ({ value, onValueChange, children }: {
    value: string,
    onValueChange: (value: string) => void,
    children: React.ReactNode
  }) => <select value={value} onChange={event => onValueChange(event.target.value)}>{children}</select>,
  SelectContent: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  SelectItem: ({ value, children }: {
    value: string,
    children: React.ReactNode
  }) => <option value={value}>{children}</option>,
  SelectTrigger: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  SelectValue: () => null,
}))

describe('CredentialGroupTable', () => {
  it('supports load more, add callback, pagination and horizontal scrolling', () => {
    const onAddCredential = jest.fn()
    const setPagination = jest.fn()
    render(<CredentialGroupTable
      loading={false}
      pageIndex={0}
      pageSize={10}
      setPagination={setPagination}
      columns={columns}
      data={data}
      totalCount={1}
      pageCount={2}
      renderCountLabel={count => `count:${count}`}
      renderPlugin={() => <><span>plugin-name</span></>}
      onAddCredential={onAddCredential}
      showHorizontalScrollBar
    />)

    expect(screen.getAllByText(/Credential [0-4]/)).toHaveLength(5)
    expect(screen.getByTestId('horizontal-scrollbar')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'table.addCredential:plugin-name' }))
    expect(onAddCredential).toHaveBeenCalledWith(expect.objectContaining({ pluginId: 'plugin-id' }))
    fireEvent.click(screen.getByRole('button', { name: /loadMore/ }))
    expect(screen.getAllByText(/Credential [0-5]/)).toHaveLength(6)

    fireEvent.click(screen.getByRole('button', { name: /Go to next page/ }))
    const nextPageUpdater = setPagination.mock.calls[0]?.[0]
    expect(nextPageUpdater({
      pageIndex: 0,
      pageSize: 10,
    })).toEqual({
      pageIndex: 1,
      pageSize: 10,
    })
    setPagination.mockClear()
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '20' } })
    const pageSizeUpdater = setPagination.mock.calls[0]?.[0]
    expect(pageSizeUpdater({
      pageIndex: 0,
      pageSize: 10,
    })).toEqual({
      pageIndex: 0,
      pageSize: 20,
    })
  })

  it('renders empty and loading states', () => {
    const props = {
      pageIndex: 0,
      pageSize: 10,
      setPagination: jest.fn(),
      columns,
      data: [],
      totalCount: 0,
      pageCount: 0,
      renderCountLabel: (count: number) => `count:${count}`,
      renderPlugin: () => <span>plugin</span>,
      onAddCredential: jest.fn(),
    }
    const { rerender } = render(<CredentialGroupTable loading={false} {...props} />)

    expect(screen.getByText('noResult')).toBeInTheDocument()
    rerender(<CredentialGroupTable loading {...props} />)
    expect(screen.getByText('loading')).toBeInTheDocument()
  })

  it('uses the plugin ID in the add button accessible name when the plugin name is missing', () => {
    render(<CredentialGroupTable
      loading={false}
      pageIndex={0}
      pageSize={10}
      setPagination={jest.fn()}
      columns={columns}
      data={[{
        ...data[0],
        pluginName: undefined,
      }]}
      totalCount={1}
      pageCount={1}
      renderCountLabel={count => `count:${count}`}
      renderPlugin={() => <span>plugin-id</span>}
      onAddCredential={jest.fn()}
    />)

    expect(screen.getByRole('button', { name: 'table.addCredential:plugin-id' })).toBeInTheDocument()
  })

  it('resets expanded groups when query data is replaced', () => {
    const props = {
      loading: false,
      pageIndex: 0,
      pageSize: 10,
      setPagination: jest.fn(),
      columns,
      totalCount: 1,
      pageCount: 1,
      renderCountLabel: (count: number) => `count:${count}`,
      renderPlugin: () => <span>plugin-name</span>,
      onAddCredential: jest.fn(),
    }
    const { rerender } = render(<CredentialGroupTable {...props} data={data} />)

    fireEvent.click(screen.getByRole('button', { name: /loadMore/ }))
    expect(screen.queryByRole('button', { name: /loadMore/ })).not.toBeInTheDocument()

    const refreshedData = data.map(group => ({
      ...group,
      credentials: [...group.credentials],
    }))
    rerender(<CredentialGroupTable {...props} data={refreshedData} />)

    expect(screen.getAllByText(/Credential [0-4]/)).toHaveLength(5)
    expect(screen.getByRole('button', { name: /loadMore/ })).toBeInTheDocument()
  })

  it('resets expanded groups when returning to cached query data', () => {
    const props = {
      loading: false,
      pageIndex: 0,
      pageSize: 10,
      setPagination: jest.fn(),
      columns,
      totalCount: 1,
      pageCount: 1,
      renderCountLabel: (count: number) => `count:${count}`,
      renderPlugin: () => <span>plugin-name</span>,
      onAddCredential: jest.fn(),
    }
    const otherData = [{
      ...data[0],
      credentials: data[0].credentials.slice(0, 1),
    }]
    const { rerender } = render(<CredentialGroupTable {...props} data={data} />)

    fireEvent.click(screen.getByRole('button', { name: /loadMore/ }))
    expect(screen.queryByRole('button', { name: /loadMore/ })).not.toBeInTheDocument()

    rerender(<CredentialGroupTable {...props} data={otherData} />)
    rerender(<CredentialGroupTable {...props} data={data} />)

    expect(screen.getAllByText(/Credential [0-4]/)).toHaveLength(5)
    expect(screen.getByRole('button', { name: /loadMore/ })).toBeInTheDocument()
  })

  it('keeps pagination controls within the server page count', () => {
    const props = {
      loading: false,
      pageSize: 10,
      setPagination: jest.fn(),
      columns,
      data,
      totalCount: 2,
      pageCount: 2,
      pageSizeOptions: [10, 25],
      renderCountLabel: (count: number) => `count:${count}`,
      renderPlugin: () => <span>plugin-name</span>,
      onAddCredential: jest.fn(),
    }
    const { rerender } = render(<CredentialGroupTable {...props} pageIndex={0} />)

    expect(screen.getByRole('button', { name: /Go to first page/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: /Go to previous page/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: /Go to next page/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: /Go to last page/ })).toBeEnabled()
    expect(screen.getByRole('option', { name: '25' })).toBeInTheDocument()

    rerender(<CredentialGroupTable {...props} pageIndex={1} />)

    expect(screen.getByRole('button', { name: /Go to first page/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: /Go to previous page/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: /Go to next page/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: /Go to last page/ })).toBeDisabled()
  })
})
